package desktop

import (
	"context"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/relayouter/changelog"
	"github.com/yetone/magpie/relayouter/internal/appupdate"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestAboutDocuments(t *testing.T) {
	widgets.LoadDesign()
	history := changelog.History()
	if len(history) == 0 {
		t.Fatal("missing embedded release notes")
	}
	first := history[0]
	for _, width := range []int{560, 660} {
		d := fixture()
		d.OpenSettings("关于与更新")
		tt := ui.NewTester(d.view, width, 600)
		expect := func(text string) {
			t.Helper()
			if text == "" || !strings.Contains(strings.Join(tt.Texts(), "\n"), text) {
				t.Fatalf("missing %q in %v", text, tt.Texts())
			}
		}
		clickOn(t, tt, "版本历史")
		expect(first.Title)
		expect(strings.Split(first.Chinese, "\n")[0])
		saveUIPreview(t, tt, "history-zh-"+strconv.Itoa(width))
		clickOn(t, tt, "语言 English")
		expect(strings.Split(first.English, "\n")[0])
		saveUIPreview(t, tt, "history-en-"+strconv.Itoa(width))
		tt.Key(0, ui.KeyEscape)
		clickOn(t, tt, "开源许可")
		expect("Relayouter contributors")
		expect("Permission is hereby granted")
		saveUIPreview(t, tt, "licenses-"+strconv.Itoa(width))
		tt.SetSize(width, 420)
		for _, name := range []string{"modernc.org/sqlite", "DM Mono", "MyGo", "Magpie"} {
			clickOn(t, tt, "许可组件")
			tt.Type(name)
			if name == "MyGo" {
				saveUIPreview(t, tt, "license-search-"+strconv.Itoa(width))
			}
			tt.Key(0, ui.KeyEnter)
			expect(name)
			if name == "modernc.org/sqlite" {
				expect("The Sqlite Authors")
				// The last license in this module follows over 70 KB of notices.
				tt.Scroll(310, 320, 0, 100_000)
				expect("OUT OF OR IN CONNECTION WITH THE SOFTWARE")
			}
		}
		expect("2026 yetone")
	}
}

func TestSettingsUpdates(t *testing.T) {
	widgets.LoadDesign()
	feed, repo, version := appupdate.Feed, appupdate.Repository, mygo.App.Version()
	t.Cleanup(func() {
		appupdate.Feed, appupdate.Repository = feed, repo
		mygo.App.SetVersion(version)
	})
	const repository = "KHWLGH/Relayouter"
	const project = "https://github.com/" + repository
	const starLabel = "去 GitHub 给个 Star"
	checkActions := func(tt *ui.Tester) {
		t.Helper()
		title, hasTitle := tt.Find("Relayouter")
		star, hasStar := tt.Find(starLabel)
		history, hasHistory := tt.Find("版本历史")
		if !hasTitle || !hasStar || !hasHistory {
			t.Fatal("missing About controls", tt.Texts())
		}
		centerY := title.Y + title.H/2
		right := history.X + history.W - widgets.SettingInset
		if title.X+title.W > star.X || math.Abs(float64(star.Y+star.H/2-centerY)) > 1 ||
			math.Abs(float64(star.X+star.W-right)) > 1 {
			t.Fatalf("misplaced Star button: title %v, star %v, history %v", title, star, history)
		}
		update, enabled := tt.Find("检查更新")
		if enabled != (appupdate.Feed != "") || enabled && (update.Y < star.Y+star.H || update.Y+update.H > history.Y) {
			t.Fatalf("misplaced update action: %v, feed %q", update, appupdate.Feed)
		}
		clickOn(t, tt, starLabel)
		if urls := tt.OpenedURLs(); len(urls) != 1 || urls[0] != project {
			t.Fatalf("Star opened %v for feed %q", urls, appupdate.Feed)
		}
		if enabled {
			clickOn(t, tt, "检查更新")
		}
	}
	var stable string
	for _, release := range changelog.History() {
		if !strings.Contains(release.Version, "-") {
			stable = release.Version
			break
		}
	}
	if stable == "" {
		t.Fatal("missing stable release notes")
	}
	mygo.App.SetVersion(stable)
	for _, size := range [][2]int{{560, 420}, {660, 600}, {1140, 720}} {
		appupdate.Feed, appupdate.Repository = "", ""
		d := fixture()
		d.OpenSettings("关于与更新")
		tt := ui.NewTester(d.view, size[0], size[1])
		tt.Frame()
		if !tt.HasText("Relayouter") || tt.HasText("Magpie 客户端专用设置") || !tt.HasText("开源许可") {
			t.Fatal("offline about page", tt.Texts())
		}
		saveUIPreview(t, tt, "about-"+strconv.Itoa(size[0]))
		checkActions(tt)

		appupdate.Repository = repository
		appupdate.Feed = project + "/releases/latest/download/update-windows-amd64.json"
		d = fixture()
		d.OpenSettings("关于与更新")
		tt = ui.NewTester(d.view, size[0], size[1])
		tt.Frame()
		if _, ok := tt.Find(stable); !ok || !tt.HasText(repository) {
			t.Fatal("release about page", tt.Texts())
		}
		saveUIPreview(t, tt, "about-release-"+strconv.Itoa(size[0]))
		if size[0] == 660 {
			// End the guide image after the two switches, before the channel selector.
			tt.SetSize(660, 580)
			saveUIPreview(t, tt, "about-release")
			tt.SetSize(size[0], size[1])
		}
		checkActions(tt)
		clickOn(t, tt, "版本历史")
		tt.Key(0, ui.KeyEscape)
		clickOn(t, tt, "开源许可")
	}
	appupdate.Repository = ""
	appupdate.Feed = "http://localhost/update-windows-amd64.json"
	d := fixture()
	dir := t.TempDir()
	t.Setenv("AppData", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	d.prefFile = filepath.Join(dir, "Relayouter", "window.json")
	d.Updates.Options.LastCheck = time.Date(2026, 12, 31, 12, 0, 0, 0, time.Local).Unix()
	d.OpenSettings("关于与更新")
	tt := ui.NewTester(d.view, 560, 550)
	tt.Frame()
	saveUIPreview(t, tt, "about-updates")
	checkActions(tt)
	tt.FailOpenURL(context.Canceled)
	clickOn(t, tt, starLabel)
	if d.Notice != "无法打开浏览器" {
		t.Fatal("missing browser failure message", d.Notice)
	}
	tt.Scroll(320, 350, 0, 1000)
	clickOn(t, tt, "自动下载并安装")
	clickOn(t, tt, "更新通道 预览版")
	if !d.Updates.Options.AutoInstall || d.Updates.Options.Channel != "preview" {
		t.Fatal("update preferences", d.Updates.Options, tt.Texts())
	}
	reopened := newDesktop()
	reopened.loadPreferences()
	if reopened.Updates.Options != d.Updates.Options {
		t.Fatal("update preferences were not persisted")
	}
	clickOn(t, tt, "自动检查更新")
	if !d.Updates.Options.Manual || d.Updates.Options.AutoInstall {
		t.Fatal("turning off automatic checks must also turn off automatic installation")
	}
	clickOn(t, tt, "自动检查更新")
	if d.Updates.Options.Manual || d.Updates.Options.AutoInstall {
		t.Fatal("re-enabling checks also enabled automatic installation")
	}
	d.OpenSettings("通用")
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("关于")
	tt.Key(0, ui.KeyEnter)
	if group, _ := d.SettingsSelection(); group != "关于与更新" {
		t.Fatal("wrong update destination", group)
	}
}

func TestSettingsNavigation(t *testing.T) {
	widgets.LoadDesign()
	for _, size := range [][2]int{{560, 420}, {660, 600}, {1280, 720}} {
		d := fixture()
		tt := ui.NewTester(d.view, size[0], size[1])
		clickOn(t, tt, "设置")
		for _, label := range []string{"本机偏好", "备份恢复", "诊断", "关闭窗口后驻留托盘", "自动检查本机用量"} {
			if _, ok := tt.Find(label); ok {
				t.Fatalf("unexpected control on General: %s", label)
			}
		}
		header, _ := tt.Find("查找设置")
		for _, name := range []string{"通用", "托盘", "用量与通知", "网络与共享", "模型与路由", "隐私与安全", "备份与恢复", "运行诊断", "关于与更新"} {
			row, ok := tt.Find(name)
			if !ok || row.Y < header.Y+header.H || row.Y+row.H > float32(size[1])+1 || row.X+row.W > header.X {
				t.Fatalf("%v category %q misplaced: %+v", size, name, row)
			}
		}
		for _, title := range []string{"界面缩放", "登录系统时启动 Relayouter", "关闭窗口后驻留托盘", "自动检查本机用量", "允许内置网关重启 Codex 后台服务"} {
			tt.Key(ui.Cmd, ui.KeyF)
			tt.Type(title)
			if r, ok := tt.Find(title); !ok || r.W < 10 || r.X+r.W > float32(size[0]) || tt.HasText("暂无匹配的设置") {
				t.Fatalf("%v missing search result %q, %+v %v", size, title, r, tt.Texts())
			}
			tt.Key(0, ui.KeyEscape)
			if _, query := d.SettingsSelection(); query != "" {
				t.Fatalf("escape did not clear settings search: %q", query)
			}
		}
		clickOn(t, tt, "托盘")
		clickOn(t, tt, "备份与恢复")
		if _, ok := tt.Find("备份设置"); !ok {
			t.Fatal("backup category unavailable")
		}
		clickOn(t, tt, "运行诊断")
		if !tt.HasText("同步状态") {
			t.Fatal("diagnostics category unavailable")
		}
		d.Back(false)
		if group, _ := d.SettingsSelection(); group != "备份与恢复" {
			t.Fatal("back lost backup page", group)
		}
		d.Back(false)
		if group, _ := d.SettingsSelection(); group != "托盘" {
			t.Fatal("back lost tray settings", group)
		}
		d.FindSetting("隐私与安全", "请求正文")
		d.Visit("Advanced", "会话权限")
		d.Back(false)
		if group, query := d.SettingsSelection(); group != "隐私与安全" || query != "请求正文" {
			t.Fatalf("lost settings history: %q %q", group, query)
		}
		for sub, group := range map[string]string{"本机偏好": "通用", "备份": "备份与恢复", "诊断": "运行诊断"} {
			d.Visit("Advanced", sub)
			if selected, term := d.SettingsSelection(); selected != group || term != "" || d.Sub != "Magpie 设置" {
				t.Fatalf("legacy link %q opened %s, %s", sub, selected, term)
			}
		}
	}
}

func TestSettingsControlColumn(t *testing.T) {
	widgets.LoadDesign()
	for _, width := range []int{560, 660, 1104} {
		d := fixture()
		d.OpenSettings("通用")
		tt := ui.NewTester(d.view, width, 700)
		tt.Frame()
		zoom, ok := tt.Find("−")
		if !ok {
			t.Fatal("missing zoom control")
		}
		for _, pair := range [][2]string{
			{"主题 跟随系统", "主题 深色"}, {"对比度 跟随系统", "对比度 标准"},
			{"选择界面字体", "选择界面字体"}, {"选择等宽字体", "选择等宽字体"},
			{"电脑休眠与屏幕常亮 关闭", "电脑休眠与屏幕常亮 屏幕常亮"},
		} {
			left, found := tt.Find(pair[0])
			right, ok := tt.Find(pair[1])
			if !found || !ok || left.X != zoom.X || math.Abs(float64(right.X+right.W-zoom.X-widgets.SettingControlWidth)) > 0.01 {
				t.Errorf("%d %s: %v - %v, want x=%v width=%v", width, pair[0], left, right, zoom.X, widgets.SettingControlWidth)
			}
		}
	}
}

type settingsSheetHost struct {
	*desktop
	t *testing.T
}

func (h settingsSheetHost) Prepare(_ string, read func(context.Context) (*core.Sheet, error)) {
	s, err := read(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	h.PromptSheet(s)
}

func TestBackupSheetColumns(t *testing.T) {
	testenv.IsolateAccounts(t)
	if err := backup.SaveAuto(backup.AutoConfig{Dir: filepath.Join("C:/Demo", "Relayouter", "auto-backups")}); err != nil {
		t.Fatal(err)
	}
	widgets.LoadDesign()
	defer widgets.Theme(false)
	d := fixture()
	d.Editor.Host = settingsSheetHost{d, t}
	d.OpenSettings("备份与恢复")
	if err := ui.NewTester(d.view, 660, 660).Click("备份设置"); err != nil {
		t.Fatal(err)
	}
	for _, scale := range []float32{1, 1.5, 2} {
		widgets.Theme(scale == 1.5)
		tt := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			d.renderDialog(c, 683)
		}, 510, 683)
		tt.SetDark(scale == 1.5)
		tt.SetScale(scale)
		tt.Frame()
		find := func(key string) ui.Rect {
			t.Helper()
			r, ok := tt.Find(key)
			if !ok {
				t.Fatal(key, tt.Texts())
			}
			return r
		}
		name := "backup-settings-" + strconv.Itoa(int(scale*100))
		saveUIPreview(t, tt, name)
		for _, key := range []string{"备份间隔", "每类保留", "备份目录", "随资源库备份"} {
			if r := find(key); r.X != 26 {
				t.Errorf("%s left edge %v", key, r)
			}
		}
		for _, key := range []string{"开关 自动备份", "开关 备份登录状态", "选择目录", "备份间隔 每周", "每类保留 30 份", "MCP 服务"} {
			if r := find(key); math.Abs(float64(r.X+r.W-484)) > .1 {
				t.Errorf("%s right edge %v", key, r)
			}
		}
		for i, key := range []string{"每小时", "每 6 小时", "每天", "每周"} {
			a := find("备份间隔 " + key)
			b := find("每类保留 " + []string{"3 份", "7 份", "14 份", "30 份"}[i])
			if a.X != b.X || a.W != b.W || a.W < 70 {
				t.Errorf("unaligned segments at scale %v: %v %v", scale, a, b)
			}
		}
		y := find("开关 自动备份").Y + 10
		left, right, middle := int(21*scale), int(489*scale), int(y*scale)
		base := tt.Image().At(left, middle)
		tt.Move(34, y)
		tt.Frame()
		image := tt.Image()
		if fill := image.At(left, middle); fill == base || fill != image.At(right, middle) {
			t.Errorf("clipped switch highlight at scale %v", scale)
		}
		saveUIPreview(t, tt, name+"-hover")
	}
}

func TestSettingsSwitchHoverPadding(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.OpenSettings("通用")
	tt := ui.NewTester(d.view, 560, 420)
	tt.Frame()
	// The zoom label marks the left edge shared by the settings text.
	label, hasLabel := tt.Find("界面缩放")
	sw, hasSwitch := tt.Find("开关 减少动态效果")
	if !hasLabel || !hasSwitch {
		t.Fatal("missing zoom label or motion switch")
	}
	left := int(label.X) - 5
	right := int(sw.X+sw.W) + 5
	y := int(sw.Y + sw.H/2)
	background := tt.Image().At(left, y)
	for _, x := range []float32{label.X + 8, sw.X + sw.W/2} {
		tt.Move(x, float32(y))
		tt.Frame()
		frame := tt.Image()
		if fill := frame.At(left, y); fill == background || fill != frame.At(right, y) {
			t.Fatalf("hover at x=%v should extend beyond both the text and switch", x)
		}
	}
}

func TestMaskTargetNavigation(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Visit("02-Requests", "脱敏记录")
	v := d.Masks.Data
	d.OpenMaskedRecord(1)
	if d.Masks.Data != nil || d.here().MaskTarget.Key != 1 {
		t.Fatal("stale general list on a notification jump")
	}
	d.Masks.Data = v
	tt := ui.NewTester(d.view, minWidth, minHeight)
	if !tt.HasText("来自脱敏提醒") || !tt.HasText("处理明细") {
		t.Fatal("notice did not open the detail page", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if d.Sub != "脱敏记录" || d.MaskTarget != (core.MaskTarget{}) || d.Masks.Data != nil {
		t.Fatal("escape failed to return to the list")
	}
	d.Back(true)
	if d.MaskTarget.Key != 1 {
		t.Fatal("lost record on forward navigation")
	}
	d.Navigate(core.Location{Section: "02-Requests", Sub: "脱敏记录", MaskTarget: core.MaskTarget{Key: 1, Route: 801}, Query: d.Base()})
	d.Masks.Data = v
	tt.Frame()
	if !tt.HasText("请求路由 #801") {
		t.Fatal("no trace context in linked record", tt.Texts())
	}
	clickOn(t, tt, "全部记录")
	if d.MaskTarget != (core.MaskTarget{}) {
		t.Fatal("link back to all records kept the single record target")
	}
}

func TestSettingsReadFailure(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.Settings.Data, d.Settings.Issue = nil, "无法读取设置"
	d.OpenSettings("通用")
	tt := ui.NewTester(d.view, minWidth, minHeight)
	for _, label := range []string{"界面缩放", "登录系统时启动 Relayouter", "资源库后台同步", "重试读取设置"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatal("missing local control", label)
		}
	}
	if _, ok := tt.Find("主题"); ok {
		t.Fatal("editable Magpie defaults shown for unreadable preferences")
	}
	clickOn(t, tt, "备份与恢复")
	if _, ok := tt.Find("备份设置"); !ok {
		t.Fatal("cannot reach backup controls")
	}
	clickOn(t, tt, "运行诊断")
	if tt.HasText("读取正常") || !tt.HasText("配置检查") {
		t.Fatal("inaccurate state for unreadable config", tt.Texts())
	}
	clickOn(t, tt, "插件")
	for _, label := range []string{"搜索插件", "安装插件", "插件市场"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatal("plugin page blocked by settings failure", label)
		}
	}
}

func TestMaskingNavigation(t *testing.T) {
	widgets.LoadDesign()
	d := fixture()
	d.OpenSettings("隐私与安全")
	tt := ui.NewTester(d.view, minWidth, minHeight)
	for _, name := range []string{"密钥脱敏", "关闭全部脱敏", "测试脱敏", "自定义敏感词"} {
		if _, ok := tt.Find(name); ok {
			t.Fatal("duplicate privacy control", name)
		}
	}
	clickOn(t, tt, "请求脱敏")
	if !d.maskingPage() || d.Sub != "脱敏规则" || d.primarySection() != "Gateway" {
		t.Fatal("settings link did not open gateway masking")
	}
	clickOn(t, tt, "查看测试脱敏")
	if _, ok := tt.Find("待检查文本"); !ok {
		t.Fatal("mask test view missing")
	}
	clickOn(t, tt, "查看脱敏记录")
	if !tt.HasText("处理明细") {
		t.Fatal("records not shown", tt.Texts())
	}
	d.Back(false)
	if d.Sub != "测试脱敏" {
		t.Fatal("back did not retain mask tab")
	}
	d.Visit("Advanced", "脱敏")
	if !d.maskingPage() || d.Sub != "测试脱敏" {
		t.Fatal("legacy mask shortcut")
	}
	for _, key := range []string{"脱敏提醒", "自定义敏感词", "脱敏类别", "redactShape", "maskingOff"} {
		d.FindSetting("隐私与安全", key)
		tt.Frame()
		clickOn(t, tt, "请求脱敏")
		if d.Sub != "脱敏规则" {
			t.Fatal("wrong destination for", key)
		}
		d.Back(false)
		if _, query := d.SettingsSelection(); query != key {
			t.Fatal("mask return lost query", key)
		}
	}
}
