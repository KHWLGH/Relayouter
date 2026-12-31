//go:build packedassets

package connections

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/backend"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestIndependentGatewayPort(t *testing.T) {
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_ADDR", "")
	appdir.RelayouterConfig = t.TempDir()
	t.Cleanup(func() { appdir.RelayouterConfig = "" })
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/" {
			t.Errorf("unexpected call to another gateway %s %s", r.Method, r.URL.Path)
		}
		w.Write([]byte(`{"name":"magpie","pid":42}`))
	}))
	defer other.Close()
	cfg := settings.Defaults()
	cfg.Port = other.Listener.Addr().(*net.TCPAddr).Port
	if err := settings.Save(cfg); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if external, err := backend.Serve(ctx, true, func(*gateway.Server) { t.Fatal("unexpected listener") }); external || err == nil {
		t.Fatal("attached to external gateway", err)
	}
	view, err := ReadGateway(ctx)
	if err != nil || view.Served.Running {
		t.Fatal("showed another profile as running", err)
	}
	port, err := freePort(0, false)
	if err != nil {
		t.Fatal(err)
	}
	if result, err := movePort(ctx, nil, gateway.Addr(), port); err != nil || len(result.moved) > 0 {
		t.Fatal(result, err)
	}
	if settings.Ref().Port != port {
		t.Fatal("private port did not change")
	}
}
