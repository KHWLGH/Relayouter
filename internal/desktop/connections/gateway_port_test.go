package connections

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestGatewayPortGuards(t *testing.T) {
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_ADDR", "")
	for _, raw := range []string{"", "0", "80", "-1", "65536", "127.0.0.1:8000"} {
		if _, err := portNumber(raw); err == nil {
			t.Fatalf("invalid port %q accepted", raw)
		}
	}
	if n, err := portNumber(" 1024 "); err != nil || n != 1024 {
		t.Fatal(n, err)
	}
	reserved, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer reserved.Close()
	busy := reserved.Addr().(*net.TCPAddr).Port
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" || r.Method != "GET" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		w.Write([]byte("{\"name\":\"magpie\",\"pid\":42}"))
	}))
	defer other.Close()
	port := other.Listener.Addr().(*net.TCPAddr).Port
	prev, err := freePort(0, false)
	if err != nil {
		t.Fatal(err)
	}
	s := settings.Defaults()
	s.Port = prev
	s.Theme = "dark"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	original := gateway.Addr()
	if _, err := movePort(t.Context(), nil, original, busy); err == nil {
		t.Fatal("occupied port accepted")
	}
	if _, err := movePort(t.Context(), nil, "127.0.0.1:1", busy); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale port accepted", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := movePort(ctx, nil, original, busy); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation was ignored", err)
	}
	t.Setenv("MAGPIE_ADDR", original)
	if _, err := movePort(t.Context(), nil, original, busy); err == nil {
		t.Fatal("overrode MAGPIE_ADDR")
	}
	t.Setenv("MAGPIE_ADDR", "")
	if got, err := settings.LoadChecked(); err != nil || got.Port != prev || got.Theme != "dark" {
		t.Fatal("failed move persisted a change", err)
	}

	if err := savePort(prev, port, false); err != nil {
		t.Fatal(err)
	}
	if _, err := movePort(t.Context(), nil, gateway.Addr(), prev); err == nil || gateway.Addr() != other.Listener.Addr().String() {
		t.Fatal("moved an external gateway", err)
	}
	if err := savePort(prev, busy, false); !errors.Is(err, core.ErrChanged) {
		t.Fatal("lost a concurrent port change", err)
	}
}
