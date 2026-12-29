package connections

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

// Only the owner's health check uses a real socket, always on loopback.
// LAN changes below affect an isolated settings file and a string stand-in.
func gatewayLoopback(t *testing.T, pid int) gatewayLANState {
	t.Helper()
	testenv.IsolateAccounts(t)
	for _, key := range []string{"MAGPIE_ADDR", "MAGPIE_PUBLIC_URL", "MAGPIE_ALLOW_IPS", "MAGPIE_TLS_CERT", "MAGPIE_TLS_KEY"} {
		t.Setenv(key, "")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected method %s", r.Method)
			return
		}
		switch r.URL.Path {
		case "/":
			fmt.Fprintf(w, `{"name":"magpie","pid":%d}`, pid)
		case "/v1/magpie/concurrency":
			fmt.Fprint(w, `{"object":"concurrency","requests":1,"tools":0}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)
	s := settings.Defaults()
	s.Port = server.Listener.Addr().(*net.TCPAddr).Port
	s.AllowIPs = []string{"127.0.0.1"}
	s.Theme = "dark"
	if server.Listener.Addr().String() != settings.SavedAddrOf(s) {
		t.Fatal("expected the isolated loopback listener")
	}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	state, err := readGatewayLAN()
	if err != nil {
		t.Fatal(err)
	}
	return state
}

type simulatedGateway struct {
	address string
	bind    func() error
}

func (s *simulatedGateway) Addr() string    { return s.address }
func (s *simulatedGateway) Relisten() error { return s.bind() }

func TestGatewayLANOwnership(t *testing.T) {
	before := gatewayLoopback(t, os.Getpid()+1)
	server := &simulatedGateway{address: before.savedAddr()}
	op := gatewayLANOps{server: server, connected: func() []*agent.Agent { return nil }}
	if _, err := op.apply(t.Context(), before); err == nil {
		t.Fatal("changed the gateway of another process")
	}
	server.address = ""
	if _, err := op.apply(t.Context(), before); !errors.Is(err, core.ErrChanged) {
		t.Fatal("changed a stopped listener", err)
	}
	d := &Manager{Runtime: &core.Runtime{Ctx: t.Context()}}
	d.EditGatewayLAN()
	if !strings.Contains(d.Notice, "内置网关") {
		t.Fatal("a window without its own listener could edit sharing")
	}
	d.Running = &core.LocalGateway{Server: &gateway.Server{}}
	sheet := d.gatewayLANSheet(d.Running, before, op)
	d.Running = &core.LocalGateway{Server: &gateway.Server{}}
	if _, err := sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("applied an old confirmation to a restarted gateway", err)
	}
	port := d.gatewayPortSheet(d.Running, false, before.savedAddr(), 0)
	d.GatewayBusy = true
	if _, err := port.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("applied port change while the gateway was stopping", err)
	}
	d.GatewayBusy = false
	t.Setenv("MAGPIE_ADDR", before.savedAddr())
	d.EditGatewayLAN()
	if !strings.Contains(d.Notice, "MAGPIE_ADDR") {
		t.Fatal("allowed editing an explicitly pinned address")
	}
}

func TestGatewayLANChanges(t *testing.T) {
	for _, tc := range []struct {
		name, failure string
		off           bool
		want          []string
	}{
		{"enable", "", false, []string{"capture", "on", "bind", "sync"}},
		{"settings failure", "write", false, []string{"capture", "on"}},
		{"bind failure", "bind", false, []string{"capture", "on", "bind", "off", "bind"}},
		{"wrong socket", "wrong", false, []string{"capture", "on", "bind", "off", "bind"}},
		{"partial agent update", "sync", false, []string{"capture", "on", "bind", "sync", "off", "bind", "sync"}},
		{"disable", "", true, []string{"capture", "off", "bind", "sync"}},
		{"loopback unavailable", "bind", true, []string{"capture", "off", "bind", "sync"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := gatewayLoopback(t, os.Getpid())
			if tc.off {
				if err := settings.Edit(func(s *settings.Settings) error { s.LAN = true; return nil }); err != nil {
					t.Fatal(err)
				}
				before.shared = true
			}
			var calls []string
			failed := errors.New("simulated failure")
			server := &simulatedGateway{address: before.listenAddr()}
			server.bind = func() error {
				calls = append(calls, "bind")
				state, err := readGatewayLAN()
				if err != nil {
					return err
				}
				if tc.failure == "bind" && state.shared != before.shared {
					server.address = ""
					return failed
				}
				if tc.failure != "wrong" {
					server.address = state.listenAddr()
					if state.shared {
						server.address = strings.Replace(server.address, "0.0.0.0", "[::]", 1)
					}
				}
				return nil
			}
			wired := &agent.Agent{ID: "synthetic"}
			op := gatewayLANOps{
				server: server,
				configure: func(on, rotate bool) error {
					if rotate {
						t.Fatal("unexpected key rotation")
					}
					if on {
						calls = append(calls, "on")
					} else {
						calls = append(calls, "off")
					}
					if tc.failure == "write" {
						return failed
					}
					return settings.Edit(func(s *settings.Settings) error {
						s.LAN = on
						return nil
					})
				},
				connected: func() []*agent.Agent {
					calls = append(calls, "capture")
					return []*agent.Agent{wired}
				},
				rekey: func(agents []*agent.Agent) ([]string, error) {
					calls = append(calls, "sync")
					if len(agents) != 1 || agents[0] != wired {
						t.Fatal("changed the set of connected agents")
					}
					if tc.failure == "sync" && settings.Load().LAN {
						return nil, failed
					}
					return nil, nil
				},
			}
			d := &Manager{Runtime: &core.Runtime{Ctx: t.Context(), Running: &core.LocalGateway{}}}
			sheet := d.gatewayLANSheet(d.Running, before, op)
			widgets.LoadDesign()
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(widgets.WindowTheme)
				ui.Column(c).FillWidth().Children(func() { sheet.Body(c) })
			}, 458, 420)
			if !tt.HasText("当前监听") || !tt.HasText("切换后监听") || len(calls) != 0 {
				t.Fatal("confirmation changed settings or omitted addresses")
			}
			warning, err := sheet.Apply(t.Context())
			if (err != nil) != (tc.failure != "" && !tc.off) || (warning != "") != (tc.failure != "" && tc.off) {
				t.Fatal(warning, err)
			}
			if !slices.Equal(calls, tc.want) {
				t.Fatalf("operation order %v, want %v", calls, tc.want)
			}
			after, err := settings.LoadChecked()
			if err != nil || after.LAN != (!tc.off && tc.failure == "") || after.Port != before.port ||
				after.Theme != "dark" || !slices.Equal(after.AllowIPs, []string{"127.0.0.1"}) {
				t.Fatal("unexpected persisted configuration", err)
			}
			if !after.LAN && server.address != "" && server.address != before.savedAddr() {
				t.Fatal("shared listener left active")
			}
		})
	}
}

func TestGatewayLANStaleConfirmation(t *testing.T) {
	before := gatewayLoopback(t, os.Getpid())
	op := gatewayLANOps{
		server:    &simulatedGateway{address: before.savedAddr()},
		connected: func() []*agent.Agent { return nil },
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := op.apply(ctx, before); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation ignored", err)
	}
	t.Setenv("MAGPIE_ADDR", before.savedAddr())
	if _, err := op.apply(t.Context(), before); err == nil {
		t.Fatal("address environment change was ignored")
	}
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_ALLOW_IPS", "127.0.0.1/32")
	if _, err := op.apply(t.Context(), before); !errors.Is(err, core.ErrChanged) {
		t.Fatal("allowed sources changed after confirmation", err)
	}
	t.Setenv("MAGPIE_ALLOW_IPS", "")
	if err := settings.Edit(func(s *settings.Settings) error { s.Port = 0; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := op.apply(t.Context(), before); !errors.Is(err, core.ErrChanged) {
		t.Fatal("concurrent port edit overwritten", err)
	}
}
