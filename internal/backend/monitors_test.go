package backend

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/maskrec"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

type localListener struct {
	alert  chan provider.QuotaAlert
	masked chan int64
}

func (l *localListener) QuotaUpdatedInCache()                 {}
func (l *localListener) SignInAlert(provider.SignInAlert)     {}
func (l *localListener) CheckinAlert([]provider.CheckinAlert) {}
func (l *localListener) TurnFinished(gateway.TurnEnd)         {}
func (l *localListener) QuotaAlert(a provider.QuotaAlert)     { l.alert <- a }
func (l *localListener) MaskedValues(key int64, count int)    { l.masked <- key }

func TestMonitorDelivery(t *testing.T) {
	testenv.IsolateMagpie(t)
	root := t.TempDir()
	for _, key := range []string{"USERPROFILE", "APPDATA", "LOCALAPPDATA", "CODEX_HOME", "CLAUDE_CONFIG_DIR"} {
		t.Setenv(key, root)
	}
	t.Setenv("MAGPIE_NO_KEYCHAIN", "1")
	t.Setenv("PATH", filepath.Join(os.Getenv("SystemRoot"), "System32"))
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/balance" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"balance":2.5}`)
	}))
	defer server.Close()
	p := provider.Provider{ID: "relay", Name: "Local", Chat: server.URL + "/v1", Key: "example", BalanceURL: server.URL + "/balance", BalancePath: "$balance"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	listener := &localListener{alert: make(chan provider.QuotaAlert, 4), masked: make(chan int64, 4)}
	ctx, cancel := context.WithCancel(t.Context())
	prevTurn, prevMask := gateway.TurnDone, gateway.OnMasked
	m := StartMonitors(ctx, listener)
	defer func() {
		cancel()
		m.Wait()
		gateway.TurnDone, gateway.OnMasked = prevTurn, prevMask
		provider.ForgetBalances()
	}()
	if err := settings.Edit(func(s *settings.Settings) error {
		s.BalanceAlert, s.MaskAlert = 5, true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	m.SettingsChanged(settings.Ref())
	gateway.OnMasked(maskrec.Record{Key: 42, Values: []maskrec.Value{{Placeholder: "hidden", Kind: "TOKEN"}}})
	select {
	case a := <-listener.alert:
		if a.Provider != p.ID || a.Balance == "" || hits.Load() != 1 {
			t.Fatal("unexpected threshold event", a.Provider, a.Balance, hits.Load())
		}
	case <-time.After(8 * time.Second):
		t.Fatal("no low-balance event from the isolated provider", hits.Load())
	}
	select {
	case key := <-listener.masked:
		if key != 42 {
			t.Fatal("mask event lost its target", key)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no masking event")
	}
}
