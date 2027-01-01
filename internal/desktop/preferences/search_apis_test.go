package preferences

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func searchFixture(t *testing.T, saved ...provider.SearchAPI) (*Editor, *pluginProbeHost) {
	t.Helper()
	d, h := isolatedPluginEditor(t)
	t.Cleanup(func() { widgets.Theme(false) })
	for _, a := range saved {
		if err := provider.SetSearchAPI(a); err != nil {
			t.Fatal(err)
		}
	}
	d.ManageSearchAPIs()
	return d, h
}

func searchApply(t *testing.T, s *core.Sheet) {
	t.Helper()
	if !s.Back || !s.Resume || s.Apply == nil || s.Success == nil || s.Problem() != "" {
		t.Fatalf("incomplete search action %s %q", s.Title, s.Problem())
	}
	note, err := s.Apply(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.Success(note)
}

func searchClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
}

func TestSearchAPIEntryAndAdd(t *testing.T) {
	d, h := searchFixture(t)
	config := &Configuration{Fields: SettingsFields(settings.Load())}
	query := "Tavily"
	tt := pluginTester(func(c *ui.Context) { d.groupSettings(c, config, "模型与路由", query, 366) }, 366, 360, false, 1)
	searchClick(t, tt, "搜索 API")
	if h.sheet.Title != searchAPITitle {
		t.Fatal("missing settings destination")
	}
	config.localOnly = true
	tt.Frame()
	if _, ok := tt.Find("搜索 API"); ok {
		t.Fatal("search destination shown for local-only settings")
	}
	list := pluginTester(h.sheet.Body, 320, 350, false, 1.5)
	if !list.HasText("尚未添加服务") {
		t.Fatal(list.Texts())
	}
	pluginScreenshot(t, list, "search-api-empty")
	searchClick(t, list, "添加服务")
	s := h.sheet
	if s.Problem() == "" {
		t.Fatal("missing required key accepted")
	}
	form := pluginTester(s.Body, 320, 550, false, 1.5)
	searchClick(t, form, "输入 API 密钥")
	const first = "tvly-test-secret-1234"
	form.Type(first + ",second-secret," + first)
	if strings.Contains(strings.Join(form.Texts(), " "), first) {
		t.Fatal("plaintext key rendered")
	}
	pluginScreenshot(t, form, "search-api-add")
	searchApply(t, s)
	list.Frame()
	if _, ok := list.Find("管理 tavily"); !ok {
		t.Fatal("saved service not shown", list.Texts())
	}
	a := provider.StoredSearchAPIs()[0]
	if a.Key != first+",second-secret" || a.Off || a.Vendor != "tavily" {
		t.Fatal("key deduplication or default failed")
	}
	searchClick(t, list, "启用 tavily")
	if !provider.StoredSearchAPIs()[0].Off {
		t.Fatal("switch did not save")
	}
	searchClick(t, list, "移除 tavily")
	if h.sheet.Submit != "移除" || len(provider.StoredSearchAPIs()) != 1 {
		t.Fatal("missing confirmation")
	}
	searchApply(t, h.sheet)
	if len(provider.StoredSearchAPIs()) != 0 {
		t.Fatal("service persisted after removal")
	}
}

func TestSearchAPIServiceOrderAndMix(t *testing.T) {
	_, h := searchFixture(t, provider.SearchAPI{Vendor: "tavily", Key: "tvly-fake-secret-1234,other-test-secret"}, provider.SearchAPI{Vendor: "contextdev"}, provider.SearchAPI{Vendor: "searxng", URL: "https://example.invalid/search"})
	list := pluginTester(h.sheet.Body, 316, 495, false, 1.5)
	searchClick(t, list, "排序")
	sort := pluginTester(h.sheet.Body, 316, 365, false, 1)
	searchClick(t, sort, "上移第 2 项")
	if !h.sheet.Dirty() || provider.StoredSearchAPIs()[0].Vendor != "tavily" {
		t.Fatal("saved draft too early")
	}
	searchApply(t, h.sheet)
	if provider.StoredSearchAPIs()[0].Vendor != "contextdev" {
		t.Fatal("order not saved")
	}
	list.Frame()
	searchClick(t, list, "并行搜索")
	mix := pluginTester(h.sheet.Body, 316, 450, true, 1)
	searchClick(t, mix, "开关 Tavily")
	if h.sheet.Problem() == "" {
		t.Fatal("one parallel source accepted")
	}
	searchClick(t, mix, "开关 Context.dev")
	searchApply(t, h.sheet)
	as := provider.StoredSearchAPIs()
	if !as[0].Mix || !as[1].Mix || as[2].Mix {
		t.Fatal("parallel selection lost")
	}
	list.Frame()
	pluginScreenshot(t, list, "search-api-list")
	searchClick(t, list, "并行搜索")
	mix = pluginTester(h.sheet.Body, 316, 450, true, 1)
	searchClick(t, mix, "开关 Tavily")
	searchClick(t, mix, "开关 Context.dev")
	searchApply(t, h.sheet)
	if slices.ContainsFunc(provider.StoredSearchAPIs(), func(a provider.SearchAPI) bool { return a.Mix }) {
		t.Fatal("failed to reset to sequential")
	}
}

func TestSearchAPIKeysAndSettings(t *testing.T) {
	const k1, k2 = "tvly-test-secret-1234", "tvly-second-secret-5678"
	d, h := searchFixture(t, provider.SearchAPI{Vendor: "tavily", Key: k1 + "," + k2, URL: "https://example.invalid/private-path/search", Pick: provider.SearchPickOrder, Depth: provider.SearchDepthFast})
	d.Running = &core.LocalGateway{Server: &gateway.Server{}}
	list := pluginTester(h.sheet.Body, 320, 500, true, 1)
	searchClick(t, list, "管理 tavily")
	detail := pluginTester(h.sheet.Body, 310, 590, true, 1.5)
	searchClick(t, detail, "启用密钥 1")
	stored := func() provider.SearchAPI { return provider.StoredSearchAPIs()[0] }
	if stored().Key != k2 || !stored().SearchKeys()[0].Off {
		t.Fatal("disabled key state lost")
	}
	searchClick(t, detail, "启用密钥 2")
	if stored().Key != k2 {
		t.Fatal("last required key was disabled")
	}
	detail.Advance(250 * time.Millisecond)
	pluginScreenshot(t, detail, "search-api-detail")
	searchClick(t, detail, "服务设置")
	form := pluginTester(h.sheet.Body, 310, 520, false, 1)
	if strings.Contains(strings.Join(form.Texts(), " "), "private-path") {
		t.Fatal("saved address path exposed")
	}
	searchClick(t, form, "密钥调用方式 轮流使用")
	searchApply(t, h.sheet)
	if a := stored(); a.Pick != "" || a.URL != "https://example.invalid/private-path" || a.Depth != provider.SearchDepthFast || a.Key != k2 || !a.KeyList[0].Off {
		t.Fatal("settings update changed credentials, endpoint, pick or depth")
	}
	searchClick(t, detail, "添加密钥")
	add := pluginTester(h.sheet.Body, 310, 350, false, 1)
	searchClick(t, add, "输入 API 密钥")
	add.Type(k1)
	if h.sheet.Problem() == "" {
		t.Fatal("disabled duplicate accepted")
	}
	add.Type(",test-third")
	if h.sheet.Problem() != "请确认信任目标服务" {
		t.Fatal("custom destination needs confirmation")
	}
	searchClick(t, add, "我信任目标服务")
	searchApply(t, h.sheet)
	if stored().Key != k2+",test-third" || !stored().KeyList[0].Off {
		t.Fatal("append should preserve disabled keys")
	}
	detail.Frame()
	searchClick(t, detail, "排序")
	sort := pluginTester(h.sheet.Body, 310, 380, false, 1)
	searchClick(t, sort, "下移第 2 项")
	searchApply(t, h.sheet)
	if stored().Key != "test-third,"+k2 {
		t.Fatal("incorrect key order")
	}
	detail.Frame()
	searchClick(t, detail, "移除密钥 1")
	if h.sheet.Submit != "移除" || len(stored().KeyList) != 3 {
		t.Fatal("key removed without confirmation")
	}
	searchApply(t, h.sheet)
	if len(stored().SearchKeys()) != 2 || stored().KeyList != nil {
		t.Fatal("failed to remove disabled key")
	}
	detail.Frame()
	for _, action := range []string{"测试搜索", "查询额度"} {
		searchClick(t, detail, action)
		if !h.sheet.Transient || h.sheet.Submit != action || h.sheet.Apply == nil {
			t.Fatal("network check missing confirmation")
		}
		preview := pluginTester(h.sheet.Body, 310, 350, false, 1)
		if !preview.HasText("https://example.invalid") {
			t.Fatal("network target missing", preview.Texts())
		}
	}
	for _, tt := range []*ui.Tester{list, detail, form, sort} {
		for _, secret := range []string{k1, k2, "private-path", provider.SearchKeyRef(k1)} {
			if strings.Contains(strings.Join(tt.Texts(), " "), secret) {
				t.Fatal("sensitive text exposed")
			}
		}
	}
}

func TestSearchAPILocalProbe(t *testing.T) {
	const key = "tvly-relayouter-synthetic-1234"
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("expected the configured key")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /fixture/search":
			var body struct{ Query string }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Query != "magpie" {
				t.Error("unexpected query")
			}
			if n > 2 {
				http.Error(w, "private-response "+key, http.StatusUnauthorized)
				return
			}
			fmt.Fprint(w, `{"results":[{"title":"Example","url":"https://example.invalid/","content":"local response"}]}`)
		case "GET /fixture/usage":
			fmt.Fprint(w, `{"key":{"usage":13,"limit":200}}`)
		default:
			t.Error("unexpected request path or method")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	d, h := searchFixture(t, provider.SearchAPI{Vendor: "tavily", Key: key, URL: srv.URL + "/fixture", Off: true})
	d.Running = &core.LocalGateway{Server: gateway.New()}
	searchClick(t, pluginTester(h.sheet.Body, 360, 600, false, 1), "管理 tavily")
	detail := pluginTester(h.sheet.Body, 360, 740, false, 1)
	for i, tc := range []struct{ action, want string }{
		{"测试搜索", "搜索成功"}, {"查询额度", "已用 13 / 200"}, {"测试搜索", "认证被拒"},
	} {
		searchClick(t, detail, tc.action)
		if int(calls.Load()) != i || h.sheet.Submit != tc.action {
			t.Fatal("probe ran before confirmation")
		}
		searchApply(t, h.sheet)
		detail.Frame()
		rendered := fmt.Sprint(detail.Texts())
		if int(calls.Load()) != i+1 || !strings.Contains(rendered, tc.want) || strings.Contains(rendered, key) || strings.Contains(rendered, "private-response") {
			t.Errorf("probe %d: %d calls, expected %q with no raw credentials or server errors", i, calls.Load(), tc.want)
		}
	}
	if !provider.StoredSearchAPIs()[0].Off {
		t.Fatal("testing enabled the service")
	}
}

func TestSearchAPIStaleAndFailurePrivacy(t *testing.T) {
	d, h := searchFixture(t, provider.SearchAPI{Vendor: "tavily", Key: "tvly-old-secret-1234"})
	book, err := readSearchCatalog()
	if err != nil {
		t.Fatal(err)
	}
	p := &searchPanel{Editor: d, searchCatalog: book}
	p.configure(book.items[0], false)
	stale := h.sheet
	p.probe(book.items[0], new(searchReport), false)
	if err := provider.SetSearchAPI(provider.SearchAPI{Vendor: "tavily", Key: "tvly-new-secret-1234"}); err != nil {
		t.Fatal(err)
	}
	for _, s := range []*core.Sheet{stale, h.sheet} {
		if _, err := s.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
			t.Fatal("stale action not rejected", err)
		}
	}
	if provider.StoredSearchAPIs()[0].Key != "tvly-new-secret-1234" {
		t.Fatal("stale write changed credentials")
	}
	const secret = "private-path"
	for _, addr := range []string{"https://user:private-path@example.invalid", "http://example.invalid/?token=private-path", "https://example.invalid/#private-path", "file:///private-path"} {
		if searchHost(addr) != "" {
			t.Fatal("unsafe endpoint accepted")
		}
	}
	updated, err := readSearchCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := updated.change(func() error { return errors.New(secret) }); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatal("mutation error leaked raw data")
	}
	for _, result := range []string{searchCheckText(gateway.PipelineCheck{Error: "401 " + secret}), searchQuotaText(updated.items[0], []gateway.SearchKeyQuota{{Ref: updated.items[0].keys[0].ref, Err: secret}}), searchRest(secret, time.Now()), fmt.Sprint(updated)} {
		if result == "" || strings.Contains(result, secret) || strings.Contains(result, "tvly-new-secret-1234") {
			t.Fatal("raw diagnostic or key exposed")
		}
	}
	if !strings.Contains(searchRest("rate limited", time.Now()), "限流") {
		t.Fatal("missing key rest hint")
	}
}

func TestSearchAPIUnreadable(t *testing.T) {
	isolatedPluginEditor(t)
	writePluginFixture(t, provider.Path(), "{")
	if _, err := readSearchCatalog(); err == nil {
		t.Fatal("unreadable file treated as empty")
	}
}

func TestSearchAPIRepairAndOptionalKeys(t *testing.T) {
	d, h := searchFixture(t)
	writePluginFixture(t, provider.Path(), `{"searches":[{"vendor":"tavily","url":"https://user:secret@example.invalid","off":true},{"vendor":"you","key":"fake-you-key"}]}`)
	d.ManageSearchAPIs()
	list := pluginTester(h.sheet.Body, 320, 420, false, 1)
	searchClick(t, list, "管理 tavily")
	detail := pluginTester(h.sheet.Body, 320, 450, false, 1)
	if strings.Contains(strings.Join(detail.Texts(), " "), "secret") {
		t.Fatal("URL credentials exposed")
	}
	searchClick(t, detail, "服务设置")
	form := pluginTester(h.sheet.Body, 320, 560, false, 1)
	searchClick(t, form, "输入 API 密钥")
	form.Type("tvly-repaired-fake")
	if h.sheet.Problem() == "" {
		t.Fatal("malformed URL retained")
	}
	searchClick(t, form, "更改已保存的地址")
	searchClick(t, form, "我信任目标服务")
	searchApply(t, h.sheet)
	if a := provider.StoredSearchAPIs()[0]; !a.Off || a.URL != "" || a.Key != "tvly-repaired-fake" {
		t.Fatal("repair lost state")
	}
	list.Frame()
	searchClick(t, list, "管理 you")
	detail = pluginTester(h.sheet.Body, 320, 450, false, 1)
	searchClick(t, detail, "移除密钥 1")
	searchApply(t, h.sheet)
	detail.Frame()
	if !detail.HasText(searchHost(provider.YouFreeSearch)) || provider.StoredSearchAPIs()[1].HasKeys() {
		t.Fatal("optional final key or free endpoint mismatch", detail.Texts())
	}
}

func TestSearchAPISwitchTarget(t *testing.T) {
	_, h := searchFixture(t)
	list := pluginTester(h.sheet.Body, 310, 410, true, 1)
	searchClick(t, list, "添加服务")
	s := h.sheet
	form := pluginTester(s.Body, 310, 620, false, 1)
	searchClick(t, form, "输入 API 密钥")
	form.Type("key-for-tavily")
	searchClick(t, form, "搜索服务")
	searchClick(t, form, "选择搜索服务 brave")
	if s.Problem() != "请填写 API 密钥" {
		t.Fatal("key migrated to different vendor", s.Problem())
	}
	searchClick(t, form, "输入 API 密钥")
	form.Type("fake-brave-key")
	searchClick(t, form, "输入服务地址")
	form.Type("https://example.invalid")
	if s.Problem() != "请确认信任目标服务" {
		t.Fatal("custom target should require confirmation", s.Problem())
	}
	searchClick(t, form, "我信任目标服务")
	if s.Problem() != "" {
		t.Fatal("confirmed endpoint still blocked", s.Problem())
	}
	searchClick(t, form, "输入服务地址")
	form.Key(0, ui.KeyEnd)
	form.Type("/custom")
	if s.Problem() == "" {
		t.Fatal("edited target kept earlier confirmation")
	}
	searchClick(t, form, "我信任目标服务")
	searchApply(t, s)
	if x := provider.StoredSearchAPIs()[0]; x.Vendor != "brave" || x.Key != "fake-brave-key" || x.URL != "https://example.invalid/custom" {
		t.Fatal("new endpoint or key incorrect")
	}
}

func TestSearchAPIPluginAvailability(t *testing.T) {
	d, h := searchFixture(t)
	const spec = "example-search"
	writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: []plugin.Entry{{Spec: spec}}})
	writePluginJSON(t, plugin.SearchesPath(), map[string][]plugin.SearchDef{spec: {{ID: "web", Name: "示例插件搜索", NoKey: true, NeedURL: true}}})
	vendor := plugin.SearchShort(spec) + ":web"
	if err := provider.SetSearchAPI(provider.SearchAPI{Vendor: vendor, URL: "https://example.invalid"}); err != nil {
		t.Fatal(err)
	}
	d.ManageSearchAPIs()
	list := pluginTester(h.sheet.Body, 312, 380, true, 1)
	searchClick(t, list, "管理 "+vendor)
	detail := pluginTester(h.sheet.Body, 312, 380, true, 1)
	if _, ok := detail.Find("添加密钥"); ok || !detail.HasText("示例插件搜索") {
		t.Fatal("plugin ignored noKey", detail.Texts())
	}
	searchClick(t, detail, "服务设置")
	s := h.sheet
	writePluginJSON(t, plugin.ListPath(), plugin.List{Plugins: []plugin.Entry{{Spec: spec, Off: true}}})
	if _, err := s.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale plugin accepted", err)
	}
	d.ManageSearchAPIs()
	list = pluginTester(h.sheet.Body, 312, 380, true, 1)
	searchClick(t, list, "管理 "+vendor)
	detail = pluginTester(h.sheet.Body, 312, 380, true, 1)
	if _, ok := detail.Find("服务设置"); ok || !detail.HasText("服务不可用，请检查插件是否已安装并启用") {
		t.Fatal("unavailable plugin not flagged", detail.Texts())
	}
	if len(provider.StoredSearchAPIs()) != 1 {
		t.Fatal("lost unavailable plugin")
	}
}
