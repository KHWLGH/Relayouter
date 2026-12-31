package connections

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestProviderOptionsQuickFillOrigin(t *testing.T) {
	testenv.IsolateAccounts(t)
	const base = "https://first.test"
	const key = "synthetic-key"
	first := "OPENAI_BASE_URL=" + base + "/v1\nOPENAI_API_KEY=" + key
	for _, text := range []string{
		"ANTHROPIC_BASE_URL=https://second.test\nANTHROPIC_API_KEY=synthetic-new",
		"OPENAI_BASE_URL=https://second.test/v1",
		"curl http://first.test/v1/responses -H 'Authorization: Bearer synthetic-new'",
		"https://first.test:444/v1 synthetic-new",
		"API_KEY=synthetic-new\nOTHER_URL=https://second.test",
	} {
		v := newProviderEditor(&provider.Provider{})
		v.adding = true
		if v.fillSetup(first) != nil {
			t.Fatal("initial fill failed")
		}
		before := v.draftURLs()
		if err := v.fillSetup(text); err == nil || strings.Contains(err.Error(), "synthetic") ||
			v.key != key || v.name != "first.test" || v.baseAPI != "chat" || v.draftURLs() != before {
			t.Fatal("cross-site fill changed the draft or exposed the input")
		}
		v.fill.undo()
		if v.key != "" || v.name != "" || v.draftURLs() != (endpoints{}) {
			t.Fatal("rejected fill destroyed the previous undo")
		}
	}
	v := newProviderEditor(&provider.Provider{})
	v.adding = true
	v.field("chat").text = base + "/v1"
	if v.fillSetup("ANTHROPIC_BASE_URL=https://FIRST.test:443\nANTHROPIC_API_KEY="+key) != nil || v.key != key {
		t.Fatal("same-origin protocols with a default port should coexist")
	}
	for _, api := range []string{"models", "media", "decisions", "decide", "gemini"} {
		v.field(api).text = "https://second.test"
		if v.fillSetup("API_KEY=synthetic-new") == nil || v.key != key {
			t.Fatal("a key was applied to mixed origins")
		}
		v.field(api).text = ""
	}
	v.alternates = []*providerAlternate{{providerValue: providerValue{text: "second.test"}}}
	if v.fillSetup(first) == nil {
		t.Fatal("a foreign alternate received an inferred key")
	}
	v.alternates = nil
	v.field("media").text = base + "/synthetic%2Dnew"
	if v.fillSetup("API_KEY=synthetic-new") == nil || v.key != key {
		t.Fatal("a decoded URL exposed the pasted key")
	}
}

func TestProviderOptionsLocalServer(t *testing.T) {
	testenv.IsolateAccounts(t)
	for _, id := range []string{"ollama", provider.OMLXPreset, provider.MagnitudePreset} {
		p, err := provider.FromPreset(id)
		if err != nil {
			t.Fatal("local preset missing")
		}
		original := addresses(&p)
		v := newProviderEditor(&p)
		v.adding, v.server = true, "127.0.0.1:4321/v1"
		out, want := p, p
		if want.AtAddress(v.server) != nil || v.apply(&out) != nil || addresses(&out) != addresses(&want) || addresses(&p) != original {
			t.Fatalf("%s: server did not move the whole draft with its paths", id)
		}
		v = newProviderEditor(&out)
		if v.server != "http://127.0.0.1:4321" {
			t.Fatal("reopening the preset lost the server origin")
		}
		v.field(v.baseAPI).text = "127.0.0.1:4322"
		edit := out
		if want.AtAddress("127.0.0.1:4322") != nil || v.apply(&edit) != nil || addresses(&edit) != addresses(&want) {
			t.Fatal("typing a host directly into a local protocol lost an API path")
		}
	}
	p, _ := provider.FromPreset(provider.OMLXPreset)
	p.Anthropic = "http://127.0.0.1:4320/independent"
	v := newProviderEditor(&p)
	original := v.server
	v.server = "127.0.0.1:4321"
	v.field("decide").text = "http://127.0.0.1:4323/custom"
	out := p
	if v.apply(&out) != nil || out.Anthropic != "http://127.0.0.1:4321/independent" || out.Decide != v.field("decide").text {
		t.Fatal("the local server lost a path or an explicit decision override")
	}
	v.server = original
	if v.apply(&out) != nil || out.Anthropic != p.Anthropic || out.Chat != p.Chat || out.Responses != p.Responses {
		t.Fatal("restoring the original host changed mixed legacy origins")
	}
	for _, bad := range []string{"127.0.0.1:65536", "file:///example", "http://user:synthetic@127.0.0.1", "http://127.0.0.1/?key=synthetic"} {
		v.server = bad
		old := addresses(&out)
		if err := v.apply(&out); err == nil || strings.Contains(err.Error(), "synthetic") || addresses(&out) != old {
			t.Fatal("unsafe local server was accepted, disclosed or partly saved")
		}
	}
	p.Anthropic = "http://user:synthetic@127.0.0.1:4320/private"
	v = newProviderEditor(&p)
	v.server = "127.0.0.1:4321"
	if v.apply(&out) == nil || v.field("anthropic").text != "" {
		t.Fatal("local server moved a protected endpoint")
	}
}

func TestProviderOptionsLocalSheet(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	h.sheet = d.providerSheet([]provider.PresetDef{*provider.Preset(provider.OMLXPreset)})
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { h.sheet.Body(c) })
	}, 508, 720)
	click := func(label string) { editorClick(t, tt, label) }
	click("搜索供应商预设")
	click("选择供应商预设 " + provider.OMLXPreset)
	typeServer := func(addr string) {
		t.Helper()
		click("输入服务器地址")
		if !tt.Focused("输入服务器地址") {
			t.Fatal("could not edit the local server")
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(addr)
		tt.Frame()
	}
	typeServer("127.0.0.1:4330")
	click("更多地址")
	if !tt.HasText("输入OpenAI Chat") || !tt.HasText("输入Anthropic Messages") || h.sheet.Issue != "" {
		t.Fatal("the advanced form did not offer the per-protocol URLs")
	}
	click("基础设置")
	click("还原服务器地址")
	typeServer("127.0.0.1:4331")
	id, err := h.sheet.Apply(t.Context())
	if err != nil {
		t.Fatal("local add failed")
	}
	if p := savedProviderOptions(t, id); p.Chat != "http://127.0.0.1:4331/v1" || p.Responses != p.Chat || p.Decide != p.Chat {
		t.Fatal("the local server address was not saved on add")
	}
	d.editAddresses(id)
	tt.Frame()
	typeServer("127.0.0.1:4332")
	if _, err := h.sheet.Apply(t.Context()); err != nil {
		t.Fatal("local edit failed")
	}
	q := savedProviderOptions(t, id)
	if q.Chat != "http://127.0.0.1:4332/v1" || q.Responses != q.Chat || q.Decide != q.Chat || q.Anthropic != "http://127.0.0.1:4332" {
		t.Fatal("normal save missed one of the local APIs")
	}
	d.editAddresses(id)
	tt.Frame()
	click("更多地址")
	changeModelField(t, tt, "输入OpenAI Chat", "127.0.0.1:4333/tenant/v1")
	changeModelField(t, tt, "输入OpenAI Responses", "file:///invalid")
	if _, err := h.sheet.Apply(t.Context()); err == nil || savedProviderOptions(t, id).Chat != q.Chat {
		t.Fatal("an invalid secondary URL allowed a partial server move")
	}
	changeModelField(t, tt, "输入OpenAI Responses", "http://127.0.0.1:4333/v1")
	click("基础设置")
	typeServer("127.0.0.1:4334")
	if _, err := h.sheet.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	q = savedProviderOptions(t, id)
	if q.Chat != "http://127.0.0.1:4334/tenant/v1" || q.Responses != "http://127.0.0.1:4333/v1" || q.Anthropic != "http://127.0.0.1:4334" {
		t.Fatal("editing the local host and primary path together lost a protocol path")
	}
}

func TestProviderOptionsWorkspaceRegions(t *testing.T) {
	testenv.IsolateAccounts(t)
	p, err := provider.FromPreset("bailian-decision")
	if err != nil {
		t.Fatal("decision preset missing")
	}
	pr := provider.Preset(p.Preset)
	for _, r := range pr.Regions {
		p.Decide = strings.ReplaceAll(r.Decide, provider.WorkspaceID, "ws-sample")
		v := newProviderEditor(&p)
		if got := v.region(); got == nil || got.ID != r.ID || v.keysURL() != widgets.Fallback(r.KeysURL, pr.KeysURL) {
			t.Fatalf("could not recover %s with its own keys link", r.ID)
		}
		want := "ws-sample"
		if r.ID == "token-plan" {
			want = ""
		}
		out := p
		if v.workspace != want || v.field("decide").text != r.Decide || v.apply(&out) != nil || out.Decide != p.Decide {
			t.Fatalf("reopening %s changed the endpoint or workspace", r.ID)
		}
	}
	p.Decide = strings.ReplaceAll(pr.Regions[1].Decide, provider.WorkspaceID, "ws-sample") + "/systemone/"
	v := newProviderEditor(&p)
	if v.region() == nil || v.region().ID != pr.Regions[1].ID || v.workspace != "ws-sample" {
		t.Fatal("full System One endpoint was not recognized")
	}
	if v.replaceEndpoints(endpoints{decide: pr.Decide}) != nil || !strings.Contains(v.draftURLs().decide, "ws-sample.cn-beijing.") {
		t.Fatal("switching regions lost the workspace ID")
	}
	v.fill.undo()
	if v.region().ID != pr.Regions[1].ID || v.workspace != "ws-sample" {
		t.Fatal("undoing the region did not restore the workspace")
	}
	p.Decide = strings.ReplaceAll(pr.Decide, provider.WorkspaceID, "not.a.workspace")
	if v := newProviderEditor(&p); v.workspace != "" || v.region() != nil || v.field("decide").text != p.Decide {
		t.Fatal("a custom endpoint became a workspace")
	}
}

func TestProviderOptionsAlternateAddresses(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	const private = "http://user:synthetic-pass@127.0.0.1:4324/v1"
	p := provider.Provider{
		ID: "alternate", Name: "Local", Key: "synthetic-first", Keys: []provider.KeyAccount{{Key: "synthetic-second", Name: "other"}},
		Responses: "http://127.0.0.1:4325/v1", Anthropic: "http://127.0.0.1:4325",
		Addresses: []string{private, "https://other.test/v1"}, NoBalanceProbe: true,
	}
	if provider.Save(p) != nil {
		t.Fatal("isolated alternate fixture failed")
	}
	get := func() *provider.Provider { return savedProviderOptions(t, p.ID) }
	before := get()
	v := newProviderEditor(before)
	v.field("models").text = "http://127.0.0.1:4325/v1/models"
	if v.baseAPI != "responses" || v.save() != nil || get().BaseAPI != "" || !slices.Equal(get().Addresses, p.Addresses) {
		t.Fatal("an unrelated endpoint edit changed the implicit API or alternates")
	}
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.editAddresses(p.ID)
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { h.sheet.Body(c) })
	}, 508, 860)
	click := func(label string) { editorClick(t, tt, label) }
	click("更多地址")
	if tt.HasText("synthetic-") || !tt.HasText("专用地址") || !tt.HasText("other.test") {
		t.Fatal("saved alternate addresses were not protected independently")
	}
	click("更换备用地址 1")
	click("输入备用地址 1")
	tt.Type("uncommitted.test")
	click("撤销备用地址 1")
	click("移除备用地址 2")
	click("添加备用地址")
	click("输入备用地址 3")
	tt.Type("next.test/v1/responses")
	tt.Frame()
	if _, err := h.sheet.Apply(t.Context()); err != nil {
		t.Fatal("the alternate address form could not be saved")
	}
	got := get()
	if !slices.Equal(got.Addresses, []string{private, "https://next.test/v1"}) || got.BaseAPI != "" ||
		!slices.Equal(got.Keys, before.Keys) || got.Key != p.Key || !got.NoBalanceProbe {
		t.Fatal("alternate address update affected other settings")
	}
	v = newProviderEditor(got)
	v.chooseAPI("anthropic")
	if v.save() != nil || get().BaseAPI != "anthropic" {
		t.Fatal("an explicit primary protocol choice was lost")
	}
	got = get()
	stale := newProviderEditor(got)
	live := get()
	slices.Reverse(live.Addresses)
	if addresses(got).digest() == addresses(live).digest() || provider.Save(*live) != nil ||
		!errors.Is(stale.save(), core.ErrChanged) || !slices.Equal(get().Addresses, live.Addresses) {
		t.Fatal("concurrent alternate reordering was overwritten")
	}
}

func TestProviderOptionsAlternateValidation(t *testing.T) {
	testenv.IsolateAccounts(t)
	p := provider.Provider{Name: "Relay", Chat: "http://127.0.0.1:4326/v1", Key: "synthetic-secret"}
	v := newProviderEditor(&p)
	v.adding, v.key = true, p.Key
	row := &providerAlternate{}
	v.alternates = []*providerAlternate{row}
	for _, raw := range []string{"file:///example", "https://user:synthetic@host.test", "https://host.test/?key=synthetic", "https://host.test/synthetic%2Dsecret"} {
		row.text = raw
		out := p
		if err := v.apply(&out); err == nil || strings.Contains(err.Error(), "synthetic") || len(out.Addresses) > 0 {
			t.Fatal("invalid alternate was applied or disclosed")
		}
	}
	row.text = "backup.test"
	for i := 0; i < maxProviderAlternates; i++ {
		v.alternates = append(v.alternates, row)
	}
	out := p
	if v.apply(&out) == nil || len(out.Addresses) > 0 {
		t.Fatal("too many alternate addresses were accepted")
	}
	remote, _ := provider.FromPreset(provider.RemoteMagpiePreset)
	v = newProviderEditor(&remote)
	v.adding, v.key = true, p.Key
	v.field("remote").text = "127.0.0.1:4327"
	for _, raw := range []string{"127.0.0.1:4327/v1", "127.0.0.1:4328/v1", "127.0.0.1:4328", "127.0.0.1:4329"} {
		v.alternates = append(v.alternates, &providerAlternate{providerValue: providerValue{text: raw}})
	}
	id, _, err := v.addProvider(t.Context())
	if err != nil {
		t.Fatal("remote provider addition failed")
	}
	want := []string{"http://127.0.0.1:4328", "http://127.0.0.1:4329"}
	if !slices.Equal(savedProviderOptions(t, id).Addresses, want) {
		t.Fatal("remote roots were not normalized by Magpie")
	}
}
