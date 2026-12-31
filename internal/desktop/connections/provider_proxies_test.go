package connections

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/appupdate"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func proxyFixture(t *testing.T) []proxyRow {
	t.Helper()
	testenv.IsolateAccounts(t)
	if err := settings.Edit(func(s *settings.Settings) error {
		s.Proxies = []settings.NamedProxy{
			{ID: "east", Name: "East", URL: "https://east.invalid:1111", User: "private-login", Pass: "private-password"},
			{ID: "west", Name: "West", URL: "socks5h://west.invalid:2222"},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return proxyRowsForTest(t)
}

func proxyRowsForTest(t *testing.T) []proxyRow {
	t.Helper()
	rows, err := readProxyRows(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestUpdateProxy(t *testing.T) {
	rows := proxyFixture(t)
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	check := func(want, magpie string) {
		t.Helper()
		if got, err := appupdate.LoadProxy(); err != nil || got != want || settings.Load().UpdateProxy != magpie {
			t.Fatal("wrong independent update proxy", err)
		}
	}
	d.EditUpdateProxy()
	form := modelSheetTester(h.sheet)
	editorClick(t, form, "跟随全局设置")
	editorClick(t, form, "选择连接方式 @east")
	applyModelSheet(t, h.sheet)
	check("@east", "")
	if !strings.Contains(proxyRowsForTest(t)[0].uses, "Relayouter 更新") {
		t.Fatal("missing named update proxy reference")
	}
	if err := editProxyDraft(rows[0]).save(t.Context(), rows, true); err == nil || !strings.Contains(err.Error(), "Relayouter 更新") {
		t.Fatal("stale deletion removed the selected proxy", err)
	}
	d.EditUpdateProxy()
	form = modelSheetTester(h.sheet)
	if text := strings.Join(form.Texts(), " "); !strings.Contains(text, "East") || strings.Contains(text, ".invalid") || strings.Contains(text, "private-") {
		t.Fatal("expected just the saved proxy name")
	}
	editorClick(t, form, "East")
	editorClick(t, form, "选择连接方式 direct")
	if err := settings.Edit(func(s *settings.Settings) error {
		s.UpdateProxy = "@west"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	stale := h.sheet
	applyModelSheet(t, h.sheet)
	check("direct", "@west")
	if _, err := stale.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale proxy edit was accepted", err)
	}
	if err := editProxyDraft(rows[0]).save(t.Context(), rows, true); err != nil {
		t.Fatal("former choice still blocked deletion", err)
	}
	if err := editProxyDraft(rows[1]).save(t.Context(), rows, true); err == nil || !strings.Contains(err.Error(), "Magpie") {
		t.Fatal("deleted Magpie's own proxy", err)
	}
}

func TestUpdateProxyCustomAndInherited(t *testing.T) {
	proxyFixture(t)
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.EditUpdateProxy()
	form := modelSheetTester(h.sheet)
	editorClick(t, form, "跟随全局设置")
	editorClick(t, form, "选择连接方式 custom")
	const address = "socks5h://user:private-login@proxy.invalid:1080"
	changeModelField(t, form, "代理地址", address)
	applyModelSheet(t, h.sheet)
	d.EditUpdateProxy()
	form = modelSheetTester(h.sheet)
	if form.HasText("private-") || form.HasText(".invalid") {
		t.Fatal("saved custom proxy exposed in sheet")
	}
	editorClick(t, form, "更换代理地址")
	changeModelField(t, form, "代理地址", "https://user:private-bad@invalid:70000")
	if _, err := h.sheet.Apply(t.Context()); err == nil || strings.Contains(err.Error(), "private-") {
		t.Fatal("invalid custom proxy accepted or disclosed")
	}
	editorClick(t, form, "撤销代理更改")
	applyModelSheet(t, h.sheet)
	if choice, err := appupdate.LoadProxy(); err != nil || choice != address || settings.Ref().UpdateProxyCustom != "" {
		t.Fatal("undo lost the address or copied it to shared settings", err)
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.Proxies = append(s.Proxies, settings.NamedProxy{ID: "pool", Name: "Pool", Members: []string{"east", "west"}})
		s.Proxy = "@pool"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, rotate := range []bool{true, false} {
		d.EditUpdateProxy()
		form = modelSheetTester(h.sheet)
		editorClick(t, form, "自定义地址")
		editorClick(t, form, "跟随全局设置")
		if err := settings.Edit(func(s *settings.Settings) error {
			if rotate {
				s.Proxies[1].Pass = "private-new"
			} else {
				s.Proxy = "@west"
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
			t.Fatal("inherited an unreviewed proxy or group member", err)
		}
	}
}

func TestProviderProxyManagementUI(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	h := &identityTestHost{&modelPriceHost{providerEditorHost: &providerEditorHost{t: t}}}
	d := &Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context(), ContentWidth: 660, Section: "03-Providers"}}
	p := ProviderInfo{ID: "local", Name: "合成供应商", Host: "local.invalid"}
	d.Providers.Data = &ProviderCatalog{Items: []widgets.Item{{ID: p.ID, Name: p.Name}}, Sources: map[string]ProviderInfo{p.ID: p}}
	page := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { d.ProviderView(c, d.Providers.Data) })
	}, 660, 720)
	editorClick(t, page, "代理管理")
	open := func(label string) *ui.Tester {
		t.Helper()
		if h.sheet == nil || h.sheet.Title != "代理管理" {
			t.Fatal("management list was not opened")
		}
		list := modelSheetTester(h.sheet)
		if text := strings.Join(list.Texts(), " "); strings.Contains(text, ".invalid") || strings.Contains(text, "private-") {
			t.Fatal("proxy list leaked credentials or address")
		}
		editorClick(t, list, label)
		return modelSheetTester(h.sheet)
	}
	save := func() {
		t.Helper()
		s := h.sheet
		value, err := s.Apply(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		s.Dismiss()
		s.Success(value)
	}
	for _, name := range []string{"East", "West"} {
		form := open("添加代理")
		changeModelField(t, form, "输入代理名称", name)
		changeModelField(t, form, "输入代理地址", "socks5://"+name+".invalid:8181")
		changeModelField(t, form, "输入代理用户名", "private-user")
		changeModelField(t, form, "输入代理密码", "private-password")
		save()
	}
	rows := proxyRowsForTest(t)
	if len(rows) != 2 || rows[0].id == "" || rows[0].id == rows[1].id {
		t.Fatal("expected two unique saved proxies")
	}
	form := open("编辑代理 East")
	if text := strings.Join(form.Texts(), " "); strings.Contains(text, "private-") || strings.Contains(text, ".invalid") {
		t.Fatal("saved values were bound to the edit form")
	}
	editorClick(t, form, "更换代理密码")
	changeModelField(t, form, "输入代理密码", "discard")
	editorClick(t, form, "撤销代理密码")
	changeModelField(t, form, "输入代理名称", "Renamed")
	save()
	got := settings.Load().Proxies[0]
	if got.ID != rows[0].id || got.Name != "Renamed" || got.Pass != "private-password" || got.User != "private-user" {
		t.Fatal("rename or undo lost proxy identity or credentials")
	}
	form = open("添加代理组")
	changeModelField(t, form, "输入代理组名称", "Pool")
	editorClick(t, form, "选择策略 最低延迟")
	for _, row := range rows {
		editorClick(t, form, "选择命名代理")
		editorClick(t, form, "选择添加组成员 "+row.id)
	}
	editorClick(t, form, "上移 West")
	save()
	all := settings.Load().Proxies
	if len(all) != 3 || all[2].Mode != settings.ProxyLowestLatency || !slices.Equal(all[2].Members, []string{rows[1].id, rows[0].id}) || all[2].URL != all[1].URL {
		t.Fatal("group order, mode or native first member projection missing")
	}
	ref := settings.ProxyRef(all[2].ID)
	prov := &provider.Provider{ID: "example", Name: "Example"}
	opts := newProviderOptions(prov)
	opts.proxyMode = ref
	keyProxy := newKeyProxyDraft(prov, "sample")
	if opts.applyNetwork(prov) != nil || prov.Proxy != ref || keyProxy.label(ref) != "Pool" {
		t.Fatal("provider and per-key selectors did not pick up the new group")
	}
	form = open("编辑代理 Pool")
	editorClick(t, form, "移除 West")
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("saved one member group")
	}
	h.sheet.Dismiss()
	if !settings.Load().Proxies[2].Equal(all[2]) {
		t.Fatal("abandoned changes affected saved group")
	}
	d.ManageProxies()
	open("删除代理 Pool")
	if h.sheet.Submit != "确认删除" || len(settings.Load().Proxies) != 3 {
		t.Fatal("deletion bypassed confirmation")
	}
	save()
	if !slices.EqualFunc(all[:2], settings.Load().Proxies, settings.NamedProxy.Equal) {
		t.Fatal("deleting group changed members")
	}
	open("删除代理 West")
	save()
	if !slices.EqualFunc(all[:1], settings.Load().Proxies, settings.NamedProxy.Equal) {
		t.Fatal("unreferenced proxy was not removed independently")
	}
}

func TestProviderProxyValidationAndCancellation(t *testing.T) {
	rows := proxyFixture(t)
	original := settings.Load().Proxies
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	v := editProxyDraft(rows[0])
	for _, remove := range []bool{true, false} {
		if err := v.save(ctx, rows, remove); !errors.Is(err, context.Canceled) {
			t.Fatal("canceled edit was accepted")
		}
	}
	for _, address := range []string{
		"", "direct", "@east", "https://private-user:private-pass@bad.invalid", "ftp://bad.invalid",
		"host.invalid:0", "http://:80", "http://host.invalid/?", "host.invalid:65536", "host.invalid/path", "ssh://host.invalid:70000",
	} {
		v.address = providerValue{replace: true, text: address}
		if err := v.save(t.Context(), rows, false); err == nil || strings.Contains(err.Error(), "private-") {
			t.Fatal("invalid address was accepted or disclosed")
		}
	}
	v = editProxyDraft(rows[0])
	for _, name := range []string{"   ", " wEst ", "private-password", "login@host.invalid"} {
		v.name = name
		if err := v.save(t.Context(), rows, false); err == nil || strings.Contains(err.Error(), "private-") {
			t.Fatal("invalid name accepted or revealed")
		}
	}
	g := proxyDraft{name: "Pool", group: true}
	for _, ids := range [][]string{nil, {"east"}, {"east", "east"}, {"east", "west", "gone"}} {
		g.members = ids
		if g.save(t.Context(), rows, false) == nil {
			t.Fatal("invalid members were normalized away")
		}
	}
	g.members = []string{"east", "west"}
	g.mode = "unknown"
	if g.save(t.Context(), rows, false) == nil || !slices.EqualFunc(original, settings.Load().Proxies, settings.NamedProxy.Equal) {
		t.Fatal("failed validation changed the list")
	}
	g.mode = settings.ProxyInOrder
	if err := g.save(t.Context(), rows, false); err != nil {
		t.Fatal(err)
	}
	rows = proxyRowsForTest(t)
	group := editProxyDraft(rows[2])
	nested := proxyDraft{group: true, name: "Nested", members: []string{"east", "west", rows[2].id}}
	if nested.save(t.Context(), rows, false) == nil {
		t.Fatal("nested group was accepted")
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.Proxies[1].Pass = "rotated"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, stale := range []proxyDraft{group, editProxyDraft(rows[1]), {name: "New", group: true, members: []string{"east", "west"}}} {
		if err := stale.save(t.Context(), rows, false); !errors.Is(err, core.ErrChanged) {
			t.Fatal("stale proxy or group member accepted", err)
		}
	}
	v = editProxyDraft(rows[0])
	v.pass = providerValue{replace: true, text: " updated "}
	v.user.remove = true
	if err := v.save(t.Context(), rows, false); err != nil {
		t.Fatal(err)
	}
	got := settings.Load().Proxies
	if got[0].User != "" || got[0].Pass != " updated " || got[1].Pass != "rotated" || got[2].Pass != got[0].Pass {
		t.Fatal("member edit lost credentials or changed an unrelated proxy")
	}
}

func TestProviderProxyDeletionChecksLiveReferences(t *testing.T) {
	rows := proxyFixture(t)
	v := editProxyDraft(rows[0])
	check := func(label string) {
		t.Helper()
		err := v.save(t.Context(), rows, true)
		if err == nil || !strings.Contains(err.Error(), label) || strings.Contains(err.Error(), "private-") || len(settings.Load().Proxies) < 2 {
			t.Fatal("failed to protect reference", label, err)
		}
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.Proxy, s.PluginProxy, s.UpdateProxy, s.SyncProxy = "@east", "@east", "@east", "@east"
		s.ModelProxies = map[string]string{"absent/private-model": "@east"}
		s.Proxies = append(s.Proxies, settings.NamedProxy{ID: "pool", Name: "Pool", Members: []string{"west", "east"}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"全局", "插件下载", "应用更新", "同步与备份", "模型", "代理组"} {
		check(label)
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.Proxy, s.PluginProxy, s.UpdateProxy, s.SyncProxy = "", "", "", ""
		s.ModelProxies = nil
		s.Proxies = s.Proxies[:2]
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	p := provider.Provider{ID: "synthetic", Name: "Demo", Chat: "https://example.invalid/v1", Key: "private-key", Proxy: "@east", NoBalanceProbe: true}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	check("供应商")
	p.Proxy = ""
	p.AccountProxies = map[string]string{p.KeyList()[0].ID: "@east"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	check("账号或密钥")
	v.name = "Renamed"
	if err := v.save(t.Context(), rows, false); err != nil {
		t.Fatal(err)
	}
	stored, err := provider.Stored()
	if err != nil || len(stored) != 1 || stored[0].AccountProxies[p.KeyList()[0].ID] != "@east" || settings.ProxyLabel("east") != v.name {
		t.Fatal("rename broke a stored reference")
	}
}

func TestProviderProxyUnreadableReferences(t *testing.T) {
	rows := proxyFixture(t)
	v := editProxyDraft(rows[0])
	if err := os.WriteFile(provider.Path(), []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := v.save(t.Context(), rows, true); !errors.Is(err, errProxyReferences) || len(settings.Load().Proxies) != 2 {
		t.Fatal("unreadable provider list treated as empty")
	}
}

func TestProviderProxySSHOffline(t *testing.T) {
	rows := proxyFixture(t)
	v := proxyDraft{name: "Tunnel", address: providerValue{text: "ssh://host.invalid:22"}}
	if v.save(t.Context(), rows, false) == nil {
		t.Fatal("accepted SSH without login")
	}
	v.user.text = "demo"
	v.key.text = "invalid private-key"
	if err := v.save(t.Context(), rows, false); err == nil || strings.Contains(err.Error(), "private-key") {
		t.Fatal("invalid SSH private key accepted or disclosed")
	}
	v.key.text = ""
	v.pass.text = "sample"
	if err := v.save(t.Context(), rows, false); err != nil {
		t.Fatal(err)
	}
	if err := settings.Edit(func(s *settings.Settings) error {
		s.Proxies[2].HostKey = "pinned"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rows = proxyRowsForTest(t)
	v = editProxyDraft(rows[2])
	v.name = "Renamed"
	if v.save(t.Context(), rows, false) != nil || settings.Load().Proxies[2].HostKey != "pinned" {
		t.Fatal("rename lost SSH host key")
	}
	rows = proxyRowsForTest(t)
	v = editProxyDraft(rows[2])
	v.address = providerValue{replace: true, text: "ssh://other.invalid"}
	if v.save(t.Context(), rows, false) != nil || settings.Load().Proxies[2].HostKey != "" {
		t.Fatal("reused SSH host key at new address")
	}
}
