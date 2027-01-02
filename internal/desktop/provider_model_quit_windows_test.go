package desktop

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

const modelQuitProbe = "--relayouter-model-quit-test"

// MyGo requires the process's main thread and can only run once per process.
func init() {
	if len(os.Args) == 3 && os.Args[1] == modelQuitProbe {
		if root := os.Getenv("XDG_CONFIG_HOME"); root == "" || settings.Dir() != filepath.Join(root, "magpie") || os.Getenv("MAGPIE_NO_KEYCHAIN") != "1" {
			panic("expected isolated model test profile")
		}
		runModelQuitProbe(os.Args[2])
		os.Exit(0)
	}
}

func TestProviderModelQuitWindow(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name         string
		a, b, linked []string
	}{
		{"switch", []string{"a", "b", "c"}, []string{"x"}, []string{"keep", "test-a/b", "test-a/c"}},
		{"return", []string{"a", "b", "c", "d"}, []string{"x", "y"}, []string{"keep", "test-a/b", "test-a/c", "test-a/d", "test-b/y"}},
		{"undo", []string{"a", "c"}, []string{"x"}, []string{"keep", "test-a/c"}},
		{"conflict", []string{"a"}, []string{"x"}, []string{"keep"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(testenv.IsolateAccounts(t))
			t.Setenv("MYGO_AUTOMATION", "")
			t.Setenv("MYGO_GENERATE", "")
			seed := func(id, endpoint string, ids ...string) {
				t.Helper()
				p := provider.Provider{ID: id, Name: id, Chat: endpoint, Key: "synthetic-" + id, NoBalanceProbe: true, Models: ids[:1]}
				if err := provider.Save(p); err != nil {
					t.Fatal(err)
				}
				var models []catalog.Model
				for _, name := range ids {
					models = append(models, catalog.Model{ID: name})
				}
				if err := catalog.SaveLive(id, endpoint, models); err != nil {
					t.Fatal(err)
				}
			}
			seed("test-a", "http://127.0.0.1:1/v1", "a", "b", "c", "d")
			seed("test-b", "http://127.0.0.1:2/v1", "x", "y")
			if err := settings.Edit(func(s *settings.Settings) error {
				s.PicksJoin = []string{"linked"}
				s.PickedModels = map[string][]string{"linked": {"keep"}}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			if out, err := exec.CommandContext(ctx, exe, modelQuitProbe, tc.name).CombinedOutput(); err != nil {
				t.Fatalf("hidden window: %v\n%s", err, out)
			}
			// Read the files after the window process has gone away.
			filememo.Forget()
			for id, want := range map[string][]string{"test-a": tc.a, "test-b": tc.b} {
				p, err := provider.Find(id)
				if err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(p.Models, want) {
					t.Errorf("%s saved %v, want %v", id, p.Models, want)
				}
				if tc.name == "conflict" && id == "test-a" && !slices.Equal(p.Match, []string{"external-*"}) {
					t.Error("overwrote external filter", p.Match)
				}
			}
			if got := settings.Load().PickedModels["linked"]; !slices.Equal(got, tc.linked) {
				t.Errorf("client saved %v, want %v", got, tc.linked)
			}
		})
	}
}

// Let the UI click again after the first write but before its completion
// callback. The real writer and window queue still handle the entire save.
type modelQuitHost struct {
	*desktop
	first chan error
}

func (h *modelQuitHost) WriteProviderModels(apply func() error, done func(bool)) {
	h.Manager.Host = h.desktop
	h.desktop.WriteProviderModels(func() error {
		err := apply()
		h.first <- err
		return err
	}, done)
}

func runModelQuitProbe(mode string) {
	check := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	backgroundAutomation = true
	widgets.LoadDesign()
	d := newDesktop()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cat, err := connections.ReadProviders(ctx)
	check(err)
	d.Ctx, d.Providers.Data, d.ContentWidth = ctx, cat, 840
	d.Section, d.ProviderTab, d.ProviderMenu.Selected = "03-Providers", "可用模型", "test-a"
	if mode == "conflict" {
		p, err := provider.Find("test-a")
		check(err)
		p.Match = []string{"external-*"}
		check(provider.SavePicks(*p))
	}
	held, revealed := false, false
	mygo.App.SetName("RelayouterModelQuitTest")
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { d.quitting = true })
	mygo.App.OnQuitCanceled(func() { d.quitting = false })
	mygo.App.WhenReady(func() {
		w := mygo.NewWindow(mygo.WindowOptions{Hidden: true, SkipTaskbar: true, Width: 840, Height: 600, Content: ui.View(func(*ui.Context) {})})
		d.Win = w
		w.OnClose(func(e *mygo.CloseEvent) {
			if d.deferQuit() {
				held = true
				e.PreventDefault()
			}
		})
		w.OnClosed(cancel)
		d.prepareMainView = func() {
			revealed = true
			w.Update(func() {
				if d.Saving || d.quitAfterSave || d.NoticeIcon != "alert" {
					panic("failed save did not cancel quit and report the conflict")
				}
				w.Destroy()
			})
		}
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Children(func() { d.ProviderView(c, d.Providers.Data) })
		}, 840, 600)
		click := func(label string) {
			check(tt.Click(label))
			tt.Frame()
		}
		if mode == "undo" {
			first := make(chan error, 1)
			d.Manager.Host = &modelQuitHost{d, first}
			click("提供 b")
			check(<-first)
			click("提供 b")
		} else {
			click("提供 b")
		}
		click("提供 c")
		click("选择 test-b")
		if mode == "return" {
			click("提供 y")
			click("选择 test-a")
			click("提供 d")
		}
		if mode == "undo" {
			mygo.App.Quit()
		} else {
			w.Close()
		}
	})
	check(mygo.App.Run())
	if !held || revealed != (mode == "conflict") {
		panic("window did not wait for the save or recover from the conflict")
	}
}
