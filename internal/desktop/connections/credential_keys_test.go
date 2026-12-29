package connections

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/stats"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func credentialFixture(t *testing.T, base string) ProviderInfo {
	t.Helper()
	testenv.IsolateAccounts(t)
	p := provider.Provider{
		ID: "credential-fixture", Name: "Fixture", Chat: base + "/v1", NoBalanceProbe: true,
		Key: "synthetic-first-0000", KeyName: "First", KeyProtocol: provider.Chat,
		Keys: []provider.KeyAccount{
			{Name: "Second", Key: "synthetic-second-0000", Protocol: provider.Chat, Weight: 2},
			{Name: "Paused", Key: "synthetic-paused-0000", Off: true},
		}, Models: []string{"sample"},
	}
	if err := provider.Save(p); err != nil {
		t.Fatal("creating isolated provider failed")
	}
	return ProviderInfo{ID: p.ID, Name: p.Name, Host: p.Host(), Keys: p.KeyList(), Models: []widgets.Item{{ID: "sample"}}}
}

func TestUpstreamKeyPinnedAndEvery(t *testing.T) {
	var paused atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Header.Get("Authorization") {
		case "Bearer synthetic-first-0000":
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"message": "invalid synthetic-first-0000"}})
			return
		case "Bearer synthetic-paused-0000":
			paused.Add(1)
		case "Bearer synthetic-second-0000":
		default:
			t.Error("unexpected upstream credential")
			w.WriteHeader(403)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": "ok"}}}})
	}))
	defer up.Close()
	p := credentialFixture(t, up.URL)
	if p.Keys[0].Masked != p.Keys[1].Masked {
		t.Fatal("fixture needs two keys with identical masks")
	}
	key, err := readCredentials(t.Context(), magpieapi.Local, p, p.Keys[1:2])
	if err != nil || key != "synthetic-second-0000" {
		t.Fatal("per-key reveal did not resolve the second key by fingerprint")
	}
	if got, err := readCredentials(t.Context(), magpieapi.Local, p, p.Keys[1:]); err != nil || got != "synthetic-second-0000\nsynthetic-paused-0000" {
		t.Fatal("filtered copy included an unselected credential")
	}
	if got, err := readCredentials(t.Context(), magpieapi.Local, p, p.Keys); err != nil || got != "synthetic-first-0000\nsynthetic-second-0000\nsynthetic-paused-0000" {
		t.Fatal("copy-all did not return every key in display order")
	}
	all := keyCheckTargets(p, "")
	checks, err := checkUpstreamKeys(t.Context(), magpieapi.Local, p, all, "sample")
	if err != nil {
		t.Fatal(err)
	}
	first := checks[p.Keys[0].ID]
	if len(checks) != 2 || paused.Load() != 0 || first.ok || !strings.Contains(first.summary, "401") ||
		strings.Contains(first.summary, "synthetic") || !checks[p.Keys[1].ID].ok {
		t.Fatal("enabled-key test missed an answer, used a paused key, or leaked a credential")
	}
	id := p.Keys[2].ID
	one, err := checkUpstreamKeys(t.Context(), magpieapi.Local, p, keyCheckTargets(p, id), "sample")
	if err != nil || len(one) != 1 || !one[id].ok || paused.Load() != 1 || currentKeyList(p) != nil {
		t.Fatal("testing a disabled key must pin it without enabling it")
	}
	if _, _, err := provider.ReplaceKey(p.ID, p.Keys[1].ID, "synthetic-new-0000"); err != nil {
		t.Fatal("isolated rotation failed")
	}
	if got, err := readCredentials(t.Context(), magpieapi.Local, p, p.Keys[1:2]); got != "" || !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale row revealed a replacement with the same mask")
	}
}

// Use just the key mutations in the disposable profile. The GUI handler
// also rescans installed agents and discovers models after a save.
func TestUpstreamKeyChanges(t *testing.T) {
	p := credentialFixture(t, "http://127.0.0.1:1")
	client := magpieapi.Client{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID, Name, Ref, Key string
			Refs               []string
			Protocol           provider.Protocol
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.ID != p.ID || r.Method != "POST" {
			t.Fatal("invalid key change")
		}
		var out struct{ Added, Had, Removed int }
		var err error
		switch r.URL.Path {
		case "/api/keys/add":
			err = provider.AddKey(in.ID, in.Name, in.Key, in.Protocol)
		case "/api/keys/import":
			out.Added, out.Had, err = provider.AddKeys(in.ID, provider.SplitKeys(in.Key), in.Protocol)
		case "/api/keys/replace":
			_, _, err = provider.ReplaceKey(in.ID, in.Ref, in.Key)
		case "/api/keys/remove-many":
			out.Removed, err = provider.RemoveKeys(in.ID, in.Refs)
		case "/api/keys/remove":
			err = provider.RemoveKey(in.ID, in.Ref)
		default:
			t.Fatal("unexpected route")
		}
		if err != nil {
			http.Error(w, in.Key, 400)
			return
		}
		json.NewEncoder(w).Encode(out)
	})}
	reload := func() {
		t.Helper()
		live, err := currentKeyProvider(p)
		if err != nil {
			t.Fatal(err)
		}
		p.Keys = live.KeyList()
	}
	draft := credentialDraft{value: "synthetic-rotated-0000"}
	stale := p.Keys[1]
	if _, err := draft.save(t.Context(), client, p, &stale); err != nil {
		t.Fatal(err)
	}
	reload()
	if k := p.Keys[1]; k.Name != stale.Name || k.Weight != stale.Weight || k.Protocol != stale.Protocol || k.ID == stale.ID {
		t.Fatal("rotation lost settings or position")
	}
	if _, err := draft.save(t.Context(), client, p, &stale); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale rotation was accepted")
	}
	draft = credentialDraft{name: "Added", value: "synthetic-new-0001", protocol: "chat"}
	if _, err := draft.save(t.Context(), client, p, nil); err != nil {
		t.Fatal(err)
	}
	draft = credentialDraft{mode: "批量粘贴", value: "synthetic-new-0001\nsynthetic-new-0002，synthetic-new-0002; synthetic-new-0003", protocol: "chat"}
	msg, err := draft.save(t.Context(), client, p, nil)
	reload()
	if err != nil || len(p.Keys) != 6 || !strings.Contains(msg, "添加 2") || !strings.Contains(msg, "已有的 1") || strings.Contains(msg, "synthetic") {
		t.Fatal("bulk import should de-duplicate and report safe counts")
	}
	if _, err := draft.save(t.Context(), client, p, nil); err == nil || !strings.Contains(err.Error(), "均已存在") || strings.Contains(err.Error(), "synthetic") {
		t.Fatal("duplicate retry did not report the existing keys safely")
	}
	if err := removeUpstreamKeys(t.Context(), client, p, keyCheckTargets(p, "")); err == nil {
		t.Fatal("removing the last enabled keys was accepted")
	}
	if err := removeUpstreamKeys(t.Context(), client, p, p.Keys[3:]); err != nil {
		t.Fatal(err)
	}
	if err := removeUpstreamKeys(t.Context(), client, p, p.Keys[2:3]); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted a stale selection")
	}
	reload()
	if err := removeUpstreamKeys(t.Context(), client, p, p.Keys[:1]); err != nil {
		t.Fatal(err)
	}
	reload()
	if len(p.Keys) != 2 || !p.Keys[0].Active || p.Keys[0].Name != "Second" || p.Keys[1].On {
		t.Fatal("single removal did not promote the next enabled key")
	}
}

type credentialHost struct {
	Host
	sheet *core.Sheet
}

func (h *credentialHost) Showing(s *core.Sheet) bool { return h.sheet == s }
func (h *credentialHost) PromptSheet(s *core.Sheet)  { h.sheet = s }

func TestUpstreamKeyRemasking(t *testing.T) {
	p := credentialFixture(t, "http://127.0.0.1:1")
	widgets.LoadDesign()
	h := &credentialHost{}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context(), ContentWidth: 500, Section: "03-Providers"}}
	d.Providers.Data = &ProviderCatalog{}
	open := true
	var view *credentialList
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		if open {
			ui.Column(c).Fill().Children(func() {
				for i, k := range p.Keys {
					d.upstreamRow(c.Key(k.ID), p, k, i)
				}
				view = *ui.Local(c.Root(), "upstream-key-rows", func() *credentialList { return nil })
			})
		}
	}, 324, 420)
	tt.SetWindowActive(true)
	if tt.HasText("synthetic-") || !tt.HasText("查看密钥明文") || !tt.HasText("逐把测试") || !tt.HasText("复制密钥") {
		t.Fatal("missing compact credential controls or exposed an unrequested key")
	}
	for _, action := range []string{"hide", "expire", "blur", "refresh", "sheet", "unmount"} {
		ctx, cancel := context.WithCancel(t.Context())
		r := &credentialRead{id: p.Keys[1].ID, value: "synthetic-second-0000", cancel: cancel, until: time.Now().Add(time.Minute)}
		view.read = r
		tt.Frame()
		if !tt.HasText(r.value) {
			t.Fatal("the selected key was not displayed")
		}
		switch action {
		case "hide":
			if err := tt.Click("隐藏密钥"); err != nil {
				t.Fatal(err)
			}
		case "expire":
			r.until = time.Now().Add(-time.Second)
		case "blur":
			tt.SetWindowActive(false)
		case "refresh":
			d.Providers.Data = &ProviderCatalog{}
		case "sheet":
			h.sheet = &core.Sheet{}
		case "unmount":
			open = false
		}
		tt.Frame()
		if ctx.Err() == nil || view.read != nil || r.value != "" || tt.HasText("synthetic-second-0000") {
			t.Fatalf("%s retained a key or allowed a late read to publish", action)
		}
		cancel()
		h.sheet = nil
		tt.SetWindowActive(true)
	}
}

func TestUpstreamKeyFormsHidePrivateHost(t *testing.T) {
	widgets.LoadDesign()
	h := &credentialHost{}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	p := ProviderInfo{ID: "fixture", Name: "Fixture", Host: "synthetic-private-host", privateHost: true,
		Keys: []provider.KeyInfo{{ID: "first", On: true, Masked: "…1234"}}}
	d.addUpstreamKey(p)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).FillWidth().Children(func() { h.sheet.Body(c) })
	}, 458, 450)
	if tt.HasText(p.Host) || !tt.HasText(p.ID) {
		t.Fatal("add form displayed a credential-bearing endpoint")
	}
	d.testUpstreamKeys(p, "first", &credentialList{})
	tt.Frame()
	if tt.HasText(p.Host) || !tt.HasText(p.ID) {
		t.Fatal("test form displayed a credential-bearing endpoint")
	}
}

func TestUpstreamKeyLastErrorScope(t *testing.T) {
	k := provider.KeyInfo{ID: "key", Name: "Backup"}
	id := stats.SessionID("provider", k.ID)
	now := time.Now()
	page := &stats.Page{Rows: []stats.Request{
		{Provider: "other", UpstreamKey: id, Code: 404, At: now},
		{Provider: "one", UpstreamKey: id, Code: 500, At: now, Remote: true},
		{Provider: "one", UpstreamKey: id, Code: 401, At: now.Add(-time.Minute)},
		{Provider: "one", UpstreamKey: id, Code: 403, At: now.Add(-time.Hour)},
	}}
	v := credentialList{failures: recentKeyFailures(page, "one")}
	note := v.keyStatus(ProviderInfo{ID: "one"}, k)
	if !keyMatches("Backup 停用 401", k, note) || keyMatches("404", k, note) || keyMatches("403", k, note) {
		t.Fatal("last failure did not match the key and provider")
	}
	page.Through = &stats.Page{Rows: []stats.Request{{Provider: "one", UpstreamKey: id, At: now, FailedTry: true, Reason: "proxy"}}}
	v.failures = recentKeyFailures(page, "one")
	if !strings.Contains(v.keyStatus(ProviderInfo{ID: "one"}, k), "代理") {
		t.Fatal("gateway handoff did not supersede the older failure")
	}
	q := failedKeyQuery("one", k.ID)
	if q.Provider != "one" || q.UpstreamKey != id || q.Source != usage.SourceGateway || q.Computer != usage.ThisComputer || q.Outcome != "failed" || q.Period != usage.All {
		t.Fatal("history lookup could show an unrelated request")
	}
}

func TestUpstreamKeyBatchSelection(t *testing.T) {
	p := credentialFixture(t, "http://127.0.0.1:1")
	widgets.LoadDesign()
	d := &Manager{Host: &credentialHost{}, Runtime: &core.Runtime{Ctx: t.Context(), ContentWidth: 475}}
	d.Providers.Data = &ProviderCatalog{}
	var view *credentialList
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() {
			for i, k := range p.Keys {
				d.upstreamRow(c.Key(k.ID), p, k, i)
			}
			view = *ui.Local(c.Root(), "upstream-key-rows", func() *credentialList { return nil })
		})
	}, 299, 420)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("批量管理")
	click("全选匹配")
	if len(view.selected) != 3 || !tt.HasText("移除 3 把") {
		t.Fatal("selection does not include the visible list")
	}
	click("筛选密钥")
	tt.Type("Second")
	click("全选匹配")
	if len(view.selected) != 1 || !view.selected[p.Keys[1].ID] {
		t.Fatal("filter retained a hidden selection")
	}
	click("筛选密钥")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	click("按状态选择")
	click("选已停用")
	if len(view.selected) != 1 || !view.selected[p.Keys[2].ID] {
		t.Fatal("paused selection did not isolate the disabled key")
	}
	view.checks = map[string]keyCheck{p.Keys[1].ID: {summary: "最后错误 · HTTP 401"}}
	tt.Frame()
	click("按状态选择")
	click("选有错误")
	if len(view.selected) != 1 || !view.selected[p.Keys[1].ID] {
		t.Fatal("error selection did not isolate the failed test")
	}
	click("退出批量")
	if view.selected != nil || !tt.HasText("查看密钥明文") {
		t.Fatal("leaving batch management did not restore row actions")
	}
}
