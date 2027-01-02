package desktop

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/ledger"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

// Check the translated accessibility labels as well as the actual hit
// boxes. Navigation can move from a horizontal row to a vertical rail.
func shellControls(t *testing.T, tt *ui.Tester, w, h int, names ...string) {
	t.Helper()
	var previous ui.Rect
	for _, key := range names {
		name := i18n.T(key)
		r, ok := tt.Find(name)
		if !ok || r.W < 16 || r.H < 16 || r.X < -1 || r.Y < -1 || r.X+r.W > float32(w)+1 || r.Y+r.H > float32(h)+1 {
			t.Fatalf("%dx%d missing or clipped %q (%q) at %v", w, h, key, name, r)
		}
		if previous.W != 0 && r.X+1 < previous.X+previous.W && r.Y+1 < previous.Y+previous.H {
			t.Fatalf("%q overlaps previous control %v %v", name, previous, r)
		}
		previous = r
	}
}

func TestShellLocales(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	t.Cleanup(func() { i18n.Set("zh") })
	var tabs, periods []string
	for _, tab := range navigation {
		tabs = append(tabs, tab.name)
	}
	for _, period := range widgets.UsagePeriods {
		periods = append(periods, widgets.PeriodName(period))
	}
	periods = append(periods, ledger.CustomPeriod)
	for _, lang := range []string{"zh", "zh-TW", "en", "de", "ja", "ko"} {
		t.Run(lang, func(t *testing.T) {
			i18n.Set(lang)
			d := fixture()
			tt := ui.NewTester(d.view, minWidth, minHeight)
			saveUIPreview(t, tt, "shell-"+lang)
			for _, tab := range navigation {
				if !tt.HasText(i18n.T(tab.label())) {
					t.Errorf("missing visible navigation label %q", i18n.T(tab.label()))
				}
			}
			check := func(w, h int) {
				t.Helper()
				shellControls(t, tt, w, h, "切换侧栏", "刷新本机账本", "快速查找", "最小化", "最大化", "关闭窗口")
				shellControls(t, tt, w, h, tabs...)
				shellControls(t, tt, w, h, periods...)
			}
			check(minWidth, minHeight)
			d.Options.RefreshEvery = "1800"
			tt.SetScale(2)
			tt.Frame()
			shellControls(t, tt, minWidth, minHeight, "快速查找", "刷新当前页", "用量刷新间隔", "最小化", "最大化", "关闭窗口")
			if lang != "zh" {
				shellControls(t, tt, minWidth, minHeight, "概览", "额度", "请求", "会话分析", "上下文")
			}
			tt.SetScale(1)
			d.Options.PinnedRanges = []string{"yesterday", "week", "month", "lastmonth", "90d"}
			tt.Frame()
			saveUIPreview(t, tt, "pins-"+lang)
			check(minWidth, minHeight)
			if err := tt.Click(i18n.T(ledger.CustomPeriod)); err != nil || d.Dialog == nil || d.Dialog.Title != "自定义时间范围" {
				t.Fatal("custom range did not open", err)
			}
			tt.Frame()
			saveUIPreview(t, tt, "range-"+lang)
			shellControls(t, tt, minWidth, minHeight, "取消", "应用日期")
			tt.Key(0, ui.KeyEscape)
			if d.Dialog != nil {
				t.Fatal("Escape did not dismiss range picker")
			}
			d.Options.PinnedRanges = nil
			tt.SetScale(1.5)
			tt.SetSize(defaultWidth, defaultHeight)
			tt.Frame()
			check(defaultWidth, defaultHeight)
			tt.SetScale(1)
			if err := tt.Click(i18n.T("网关")); err != nil || d.Section != "Gateway" {
				t.Fatal("gateway navigation", err, d.Section)
			}
			tt.Frame()
			saveUIPreview(t, tt, "sidebar-"+lang)
			tt.SetSize(minWidth, minHeight)
			tt.Frame()
			saveUIPreview(t, tt, "gateway-shell-"+lang)
			testCommandLocale(t, tt, d)

			d = fixture()
			d.OpenSettings("用量与通知")
			tt = ui.NewTester(d.view, minWidth, minHeight)
			for _, width := range []int{minWidth, 660} {
				tt.SetSize(width, minHeight)
				tt.Frame()
				shellControls(t, tt, width, minHeight, "自动检查本机用量", "本机用量检查间隔")
				if !tt.HasText(d.refreshHint()) || !strings.Contains(d.refreshHint(), "30") {
					t.Fatal("missing usage refresh explanation", tt.Texts())
				}
			}
		})
	}
}

func testCommandLocale(t *testing.T, tt *ui.Tester, d *desktop) {
	t.Helper()
	tt.Key(ui.Cmd, ui.KeyK)
	if !d.commands {
		t.Fatal("Ctrl+K did not open commands")
	}
	saveUIPreview(t, tt, "palette-"+i18n.Lang())
	shellControls(t, tt, minWidth, minHeight, "快速查找输入")
	tt.Type(i18n.T("界面语言"))
	tt.Frame()
	matches := d.matchingCommands()
	if len(matches) == 0 || matches[0].title != i18n.T("界面语言") {
		t.Fatalf("language command missing in %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if d.commands || d.Section != "Gateway" {
		t.Fatal("Escape must leave the current page in place")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type(i18n.T("查看失败请求"))
	tt.Key(0, ui.KeyEnter)
	if d.commands || d.Section != "02-Requests" || d.Query.Outcome != "failed" {
		t.Fatal("translated command failed to navigate")
	}
}

func TestCommandLocaleChange(t *testing.T) {
	t.Cleanup(func() { i18n.Set("zh") })
	d := fixture()
	d.keyNames.Data = &[]widgets.Item{{ID: "sample", Name: "设置"}}
	for _, lang := range []string{"en", "ja", "de", "zh-TW", "ko", "zh"} {
		i18n.Set(lang)
		d.find, d.scope = "", ""
		first := d.matchingCommands()
		if len(first) == 0 || first[0].title != i18n.T(navigation[0].name) || d.source.locale != lang || d.cursor != 0 {
			t.Fatal("stale command list after switch", lang)
		}
		d.scope = "连接"
		raw := d.matchingCommands()
		if !slices.ContainsFunc(raw, func(c command) bool { return c.title == "设置" && c.note == i18n.T("网关密钥") }) {
			t.Fatal("user-defined key name was translated", lang)
		}
		for _, term := range []string{i18n.T("退出"), i18n.T("退出 Relayouter"), "退出"} {
			f := newCommandFinder(term, "")
			d.actionCommands(f)
			quit := func(c command) bool { return c.title == i18n.T("退出 Relayouter") }
			if !slices.ContainsFunc(f.results, quit) {
				t.Fatal("missing quit command", term)
			}
			f = newCommandFinder(string([]rune(term)[:1]), "")
			d.actionCommands(f)
			if slices.ContainsFunc(f.results, quit) {
				t.Fatal("partial match exposed Quit", term)
			}
		}
		d.scope = ""
		d.matchingCommands()
		d.cursor = 2
	}
}

func TestTrayAndStartupLocales(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	t.Cleanup(func() { i18n.Set("zh") })
	for _, lang := range []string{"en", "de", "ja", "ko", "zh-TW", "zh"} {
		t.Run(lang, func(t *testing.T) {
			i18n.Set(lang)
			d := fixture()
			menu := d.trayItems()
			if menu[2].Label != i18n.T("切换模型") || lang == "en" && menu[2].Label != "Switch model" || menu[len(menu)-1].Label != i18n.T("退出 Relayouter") {
				t.Fatal("native menu was not localized", menu[2].Label)
			}
			for _, item := range menu {
				if item.Label == i18n.T("额度") {
					item.Click(item, nil)
					break
				}
			}
			if d.Section != "01-Usage" || d.Tab != "额度" {
				t.Fatal("native menu lost the quota destination", d.Section, d.Tab)
			}
			d.trayToday.Data = d.Page
			tt := ui.NewTester(d.trayView, trayWidth, trayHeight)
			saveUIPreview(t, tt, "tray-"+lang)
			id := d.Agents.Data.Quick[0]
			picker := i18n.T("切换模型") + " " + id
			shellControls(t, tt, trayWidth, trayHeight, picker, i18n.T("推理强度")+" "+id)
			if err := tt.Click(picker); err != nil || !d.trayModels.Open() || !tt.HasText(i18n.T("使用默认设置")) {
				t.Fatal("model picker", err)
			}
			saveUIPreview(t, tt, "tray-models-"+lang)
			tt.Key(0, ui.KeyEscape)
			if d.trayModels.Open() {
				t.Fatal("Escape did not return to tray")
			}
			tt = ui.NewTester(func(c *ui.Context) {
				d.firstStorageView(c, datadir.State{}, func(string) { t.Fatal("chooser committed unexpectedly") })
			}, 500, 450)
			saveUIPreview(t, tt, "startup-"+lang)
			shellControls(t, tt, 500, 450, "取消并退出")
			if err := tt.Click(i18n.T("直接共用")); err != nil || d.Dialog == nil {
				t.Fatal("storage preview", err, tt.Texts())
			}
			tt.Frame()
			saveUIPreview(t, tt, "startup-confirm-"+lang)
			shellControls(t, tt, 500, 450, "取消", "确认共用并启动")
			if err := tt.Click(i18n.T("取消")); err != nil || d.Dialog != nil {
				t.Fatal("safe return from storage preview", err)
			}
			tt = ui.NewTester(func(c *ui.Context) { d.uninstallView(c, "Example") }, minWidth, minHeight)
			saveUIPreview(t, tt, "uninstall-"+lang)
			shellControls(t, tt, minWidth, minHeight, "重新检测", "关闭检查窗口")
			if strings.Contains(strings.Join(tt.Texts(), " "), "%!") {
				t.Fatal("incorrectly formatted translated text")
			}
		})
	}
}
