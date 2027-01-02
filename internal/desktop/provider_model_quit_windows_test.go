package desktop

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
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
		{"conflict-queued", []string{"a"}, []string{"x", "y"}, []string{"keep", "test-b/y"}},
		{"client-failed", []string{"a", "b", "c"}, []string{"x"}, []string{"keep"}},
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
				if strings.HasPrefix(tc.name, "conflict") && id == "test-a" && !slices.Equal(p.Match, []string{"external-*"}) {
					t.Error("overwrote external filter", p.Match)
				}
			}
			if got := settings.Load().PickedModels["linked"]; !slices.Equal(got, tc.linked) {
				t.Errorf("client saved %v, want %v", got, tc.linked)
			}
		})
	}
}

// Schedule a click or a close around the first save's completion.
// The real writer and window queue still handle the entire save.
type modelQuitHost struct {
	*desktop
	first        chan error
	afterFailure func()
}

func (h *modelQuitHost) WriteProviderModels(apply func() error, done func(bool)) {
	h.Manager.Host = h.desktop
	if h.afterFailure != nil {
		h.desktop.WriteProviderModels(apply, func(ok bool) {
			if ok {
				panic("first provider should report a conflict")
			}
			// Post before done starts B, ahead of B's completion callback.
			h.Win.Update(h.afterFailure)
			done(ok)
		})
		return
	}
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
	conflict := strings.HasPrefix(mode, "conflict")
	clientFailed := mode == "client-failed"
	failureLabel := "未保存"
	if clientFailed {
		check(os.Chmod(settings.Path(), 0400))
		defer os.Chmod(settings.Path(), 0600)
		failureLabel = "客户端未同步"
	}
	if conflict {
		p, err := provider.Find("test-a")
		check(err)
		p.Match = []string{"external-*"}
		check(provider.SavePicks(*p))
	}
	held, revealed, confirmed := false, false, false
	mygo.App.SetName("RelayouterModelQuitTest")
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { d.quitting = true })
	mygo.App.OnQuitCanceled(func() { d.quitting = false })
	mygo.App.WhenReady(func() {
		w := mygo.NewWindow(mygo.WindowOptions{Hidden: true, SkipTaskbar: true, Width: 840, Height: 600, Content: ui.View(func(*ui.Context) {})})
		d.Win = w
		w.OnClosed(cancel)
		d.prepareMainView = func() {
			revealed = true
			w.Update(func() {
				if d.Saving || d.quitAfterSave || d.NoticeIcon != "alert" {
					panic("failed save did not cancel quit and report the conflict")
				}
				w.Close() // retry quitting after a failed write
			})
		}
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Children(func() { d.ProviderView(c, d.Providers.Data) })
			d.overlays(c, 600)
		}, 840, 600)
		click := func(label string) {
			check(tt.Click(label))
			tt.Frame()
		}
		w.OnClose(func(e *mygo.CloseEvent) {
			if !d.deferQuit() {
				return
			}
			held = true
			e.PreventDefault()
			if d.discard != leaveApp {
				return
			}
			if !(conflict || clientFailed) || d.Saving || confirmed {
				panic("unexpected discard prompt")
			}
			w.Update(func() {
				tt.Frame()
				click("继续编辑")
				if d.discard != 0 || !tt.HasText(failureLabel) {
					panic("canceling quit dropped the failed provider")
				}
				if !d.deferQuit() || d.discard != leaveApp {
					panic("subsequent quit bypassed unsaved changes")
				}
				tt.Frame()
				confirmed = true
				click("放弃修改")
			})
		})
		if mode == "conflict-queued" {
			d.Manager.Host = &modelQuitHost{desktop: d, afterFailure: func() {
				if !d.Saving {
					panic("second provider should still be saving")
				}
				w.Close()
			}}
		}
		if mode == "undo" {
			first := make(chan error, 1)
			d.Manager.Host = &modelQuitHost{desktop: d, first: first}
			click("提供 b")
			check(<-first)
			click("提供 b")
		} else {
			click("提供 b")
		}
		click("提供 c")
		click("选择 test-b")
		if mode == "conflict-queued" {
			click("提供 y")
			return // the first failure will request quit while B is saving
		}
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
	if !held || revealed != (mode == "conflict" || clientFailed) || confirmed != (conflict || clientFailed) {
		panic(fmt.Sprintf("%s: held=%t revealed=%t confirmed=%t last notice=%q", mode, held, revealed, confirmed, d.Notice))
	}
}
