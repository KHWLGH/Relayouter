package preferences

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func advancedFixture(t *testing.T) *Editor {
	t.Helper()
	testenv.IsolateAccounts(t)
	t.Setenv("MAGPIE_NO_ACCOUNTS", "1")
	t.Setenv(settings.NameEnv, "Test desktop")
	widgets.LoadDesign()
	return &Editor{Runtime: &core.Runtime{Ctx: t.Context()}, Host: &backupTestHost{t: t}}
}

func advancedForm(t *testing.T, d *Editor, key string) (*core.Sheet, *ui.Tester) {
	t.Helper()
	f := modelField(t, key)
	if f.local || f.Inline != nil || f.Value == "" || f.blocked != "" || f.SearchTerms() == "" {
		t.Fatal("missing detail", key)
	}
	d.editPreference(f)
	form := d.Host.(*backupTestHost).sheet
	if form == nil || form.Title != f.Title || form.Validate == nil || form.Apply == nil || form.Saved == "" || form.Dirty() || form.Validate() != "" {
		t.Fatal("bad form", key)
	}
	tt := backupViewport(form.Body, 326, 540, false, 1)
	return form, tt
}

func advancedClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
}

func advancedInput(t *testing.T, tt *ui.Tester, label, text string) {
	t.Helper()
	field, ok := tt.AccessByRole(ui.RoleTextField, label)
	if !ok || field.ReadOnly || field.Offscreen {
		t.Fatal("missing input", label)
	}
	r := field.Bounds
	if r.X < 0 || r.X+r.W > 350 || r.W < 100 {
		t.Fatal("input out of bounds", label, r)
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Type(text)
	tt.Frame()
}

func TestAdvancedAllowedAddresses(t *testing.T) {
	d := advancedFixture(t)
	t.Setenv("MAGPIE_ALLOW_IPS", "")
	d.editAllowed(nil)
	form := d.Host.(*backupTestHost).sheet
	tt := backupViewport(form.Body, 326, 560, false, 1)
	advancedClick(t, tt, "限制远程来源")
	if form.Problem() == "" || !form.Dirty() {
		t.Fatal("empty allow list would silently allow everyone")
	}
	advancedInput(t, tt, "允许的来源", "192.0.2.10, INVALID")
	if !strings.Contains(form.Problem(), "第 2 项") {
		t.Fatal(form.Problem())
	}
	advancedInput(t, tt, "允许的来源", "192.0.2.10/24 192.0.2.11/24，2001:db8::1")
	if form.Problem() != "" || !tt.HasText("192.0.2.0/24") {
		t.Fatal("missing normalized preview", tt.Texts())
	}
	if _, err := form.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	allowed := settings.Load().AllowIPs
	if !slices.Equal(allowed, []string{"192.0.2.0/24", "2001:db8::1"}) {
		t.Fatal(allowed)
	}
	d.editAllowed(allowed)
	form = d.Host.(*backupTestHost).sheet
	tt = backupViewport(form.Body, 326, 560, false, 1)
	advancedClick(t, tt, "限制远程来源")
	if !tt.HasText("清除已有") {
		t.Fatal("missing removal warning")
	}
	t.Setenv("MAGPIE_ALLOW_IPS", "192.0.2.20")
	if _, err := form.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("environment override ignored", err)
	}
	t.Setenv("MAGPIE_ALLOW_IPS", "")
	if _, err := form.Apply(t.Context()); err != nil || len(settings.Load().AllowIPs) > 0 {
		t.Fatal("allow list not cleared", err)
	}
}

func TestAdvancedSettingEditors(t *testing.T) {
	d := advancedFixture(t)
	for _, f := range SettingsFields(settings.Defaults()) {
		if f.blocked == "暂不支持" {
			t.Fatalf("%s needs a dedicated editor", f.Key)
		}
	}
	for key, control := range map[string]string{
		"name": "Magpie 实例名称", "checkinAt": "指定每日签到时间", "timeZone": "统计时区",
		"proxy": "代理连接方式", "pluginProxy": "代理连接方式", "syncProxy": "代理连接方式",
		"claudeWaysOut": "允许的地区代码", "retryCodes": "触发重试规则 429, 500-599", "passCodes": "直接返回规则 400-499",
	} {
		s, tt := advancedForm(t, d, key)
		if tt.HasText("设置值") || tt.HasText("JSON") {
			t.Fatal("generic form", key)
		}
		for _, width := range []int{306, 458} {
			tt = backupViewport(s.Body, width, 418, width == 458, 1.25)
			if r, ok := tt.Find(control); !ok || r.X < 0 || r.X+r.W > float32(width+24) || r.W < 20 {
				t.Fatalf("%s out of bounds at %d: %v %v", key, width, r, tt.Texts())
			}
		}
	}
	widgets.Theme(false)
}

func TestAdvancedNameAndClock(t *testing.T) {
	d := advancedFixture(t)
	form, tt := advancedForm(t, d, "name")
	if !tt.HasText("Test desktop · magpie") {
		t.Fatal(tt.Texts())
	}
	advancedInput(t, tt, "Magpie 实例名称", strings.Repeat("a", settings.NameMost+1))
	if _, err := form.Apply(t.Context()); err == nil || form.Validate() == "" || settings.Load().Name != "" {
		t.Fatal("overlong name")
	}
	advancedInput(t, tt, "Magpie 实例名称", " Studio   2 ")
	if !form.Dirty() || !tt.HasText("Studio 2 · magpie") {
		t.Fatal(tt.Texts())
	}
	if _, err := form.Apply(t.Context()); err != nil || settings.Load().Name != "Studio 2" {
		t.Fatal("name", err)
	}
	if _, err := form.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale name", err)
	}
	form, tt = advancedForm(t, d, "checkinAt")
	advancedClick(t, tt, "指定每日签到时间")
	advancedInput(t, tt, "签到时间（24 小时制）", "25:61")
	if _, err := form.Apply(t.Context()); err == nil || form.Validate() == "" {
		t.Fatal("bad clock accepted")
	}
	advancedInput(t, tt, "签到时间（24 小时制）", "8:45")
	if _, err := form.Apply(t.Context()); err != nil || settings.Load().CheckinAt != "08:45" {
		t.Fatal("checkin clock", err)
	}
	form, tt = advancedForm(t, d, "checkinAt")
	advancedClick(t, tt, "指定每日签到时间")
	if _, err := form.Apply(t.Context()); err != nil || settings.Load().CheckinAt != "" {
		t.Fatal("clear time", err)
	}
}

func TestAdvancedTimeZone(t *testing.T) {
	d := advancedFixture(t)
	form, tt := advancedForm(t, d, "timeZone")
	r, _ := tt.Find("统计时区")
	tt.ClickAt(r.X+10, r.Y+r.H+19)
	tt.Frame()
	advancedClick(t, tt, "选择统计时区 Asia/Shanghai")
	if !tt.HasText("UTC+08:00") {
		t.Fatal(tt.Texts())
	}
	if _, err := form.Apply(t.Context()); err != nil || settings.Load().TimeZone != "Asia/Shanghai" {
		t.Fatal("zone", err)
	}
	form.Success("")
	if !d.Host.(*backupTestHost).invalidated {
		t.Fatal("usage retained after time zone change")
	}
	if err := settings.Edit(func(s *settings.Settings) error { s.TimeZone = "Europe/Paris"; return nil }); err != nil {
		t.Fatal(err)
	}
	form, tt = advancedForm(t, d, "timeZone")
	advancedInput(t, tt, "IANA 时区名", "Missing/Zone")
	if _, err := form.Apply(t.Context()); err == nil || settings.Load().TimeZone != "Europe/Paris" {
		t.Fatal("unknown zone accepted")
	}
	advancedInput(t, tt, "IANA 时区名", "America/Toronto")
	if _, err := form.Apply(t.Context()); err != nil || settings.Load().TimeZone != "America/Toronto" {
		t.Fatal("custom zone", err)
	}
}

func TestAdvancedStatusCodes(t *testing.T) {
	d := advancedFixture(t)
	form, tt := advancedForm(t, d, "passCodes")
	advancedInput(t, tt, "直接返回的状态码", "600")
	if _, err := form.Apply(t.Context()); err == nil || form.Validate() == "" {
		t.Fatal("invalid status accepted")
	}
	advancedClick(t, tt, "直接返回规则 400-499")
	advancedClick(t, tt, "触发重试规则 429, 500-599")
	if !tt.HasText("1 个重叠项") || !tt.HasText("可重试 100 个状态码") {
		t.Fatal(tt.Texts())
	}
	if _, err := form.Apply(t.Context()); err != nil || settings.Load().PassCodes != "400-499" || settings.Load().RetryCodes != "429, 500-599" {
		t.Fatal("paired rules", err)
	}
	form, tt = advancedForm(t, d, "retryCodes")
	advancedClick(t, tt, "触发重试规则 默认")
	if err := settings.Edit(func(s *settings.Settings) error { s.PassCodes = "403"; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := form.Apply(t.Context()); !errors.Is(err, core.ErrChanged) || settings.Load().PassCodes != "403" {
		t.Fatal("overwrote sibling", err)
	}
}

func TestAdvancedClaudeWaysOut(t *testing.T) {
	d := advancedFixture(t)
	form, tt := advancedForm(t, d, "claudeWaysOut")
	advancedInput(t, tt, "允许的地区代码", "us，JP, US")
	advancedInput(t, tt, "允许的 IP 或网段（每行一项）", "192.0.2.0/38")
	if _, err := form.Apply(t.Context()); err == nil || form.Validate() == "" {
		t.Fatal("bad CIDR accepted")
	}
	advancedInput(t, tt, "允许的 IP 或网段（每行一项）", "192.0.2.0/24, 2001:db8::1")
	if !tt.HasText("2 个地区 · 2 项地址") {
		t.Fatal(tt.Texts())
	}
	if _, err := form.Apply(t.Context()); err != nil || !slices.Equal(settings.Load().ClaudeWaysOut, []string{"US", "JP", "192.0.2.0/24", "2001:db8::1"}) {
		t.Fatal("bad ways out", err)
	}
	form, tt = advancedForm(t, d, "claudeWaysOut")
	advancedClick(t, tt, "恢复默认")
	if _, err := form.Apply(t.Context()); err != nil || len(settings.Load().ClaudeWaysOut) != 0 {
		t.Fatal("reset", err)
	}
}

func TestAdvancedProxyForms(t *testing.T) {
	d := advancedFixture(t)
	for _, key := range []string{"proxy", "pluginProxy", "syncProxy"} {
		form, tt := advancedForm(t, d, key)
		choose := func(id string) {
			advancedClick(t, tt, "代理连接方式")
			advancedClick(t, tt, "选择代理连接方式 "+id)
		}
		choose("custom")
		if _, err := form.Apply(t.Context()); err == nil || form.Validate() == "" {
			t.Fatal("accepted blank address")
		}
		advancedInput(t, tt, "代理地址", "socks5h://local.invalid:9876")
		advancedInput(t, tt, "用户名", "synthetic@user")
		advancedInput(t, tt, "密码", "synthetic/credential%")
		if !form.Dirty() || form.Validate() != "" || tt.HasText("synthetic") || tt.HasText("local.invalid") {
			t.Fatal("credential display or validation")
		}
		if _, err := form.Apply(t.Context()); err != nil {
			t.Fatal("custom address", err)
		}
		s := settings.Load()
		active, remembered := proxySlots(key, &s)
		u, err := url.Parse(*active)
		if err != nil || u.User == nil || u.User.Username() != "synthetic@user" || *active != *remembered {
			t.Fatal("custom address not retained")
		}
		if pass, _ := u.User.Password(); pass != "synthetic/credential%" {
			t.Fatal("wrong password")
		}
		form, tt = advancedForm(t, d, key)
		if !tt.HasText("更换代理地址") || tt.HasText("synthetic") || modelField(t, key).Value != "自定义地址" {
			t.Fatal("address not protected")
		}
		choose("direct")
		if _, err := form.Apply(t.Context()); err != nil {
			t.Fatal(err)
		}
		form, tt = advancedForm(t, d, key)
		choose("custom")
		if _, err := form.Apply(t.Context()); err != nil {
			t.Fatal(err)
		}
		reloaded := settings.Load()
		selected, _ := proxySlots(key, &reloaded)
		if *selected != *active {
			t.Fatal("saved credentials changed on restore")
		}
		form, tt = advancedForm(t, d, key)
		choose("direct")
		advancedClick(t, tt, "同时清除上次的自定义地址和登录信息")
		if _, err := form.Apply(t.Context()); err != nil {
			t.Fatal(err)
		}
		s = settings.Load()
		if *active != "direct" || *remembered != "" {
			t.Fatal("forgotten login restored")
		}
	}
}

func TestAdvancedScheduleValidation(t *testing.T) {
	d := advancedFixture(t)
	form, tt := advancedForm(t, d, settings.ClockCodexWarm)
	advancedInput(t, tt, "每日时间", "18:30, 09:00, 09:00")
	if !tt.HasText("每天 2 次") || form.Problem() != "" {
		t.Fatal(tt.Texts())
	}
	advancedInput(t, tt, "每日时间", "18:30, 25:00")
	if _, err := form.Apply(t.Context()); err == nil || form.Problem() == "" {
		t.Fatal("invalid clock")
	}
	form, tt = advancedForm(t, d, settings.ClockClaudeQuiet)
	advancedClick(t, tt, "启用静默时段")
	advancedInput(t, tt, "开始时间", "06:00")
	if form.Problem() == "" {
		t.Fatal("empty quiet hours")
	}
	advancedInput(t, tt, "开始时间", "23:00")
	if form.Problem() != "" || !tt.HasText("次日结束") {
		t.Fatal(tt.Texts())
	}
	form, tt = advancedForm(t, d, "imageTimeout")
	advancedInput(t, tt, "自定义（分钟）", "-10")
	if form.Problem() == "" {
		t.Fatal("invalid timeout")
	}
	advancedClick(t, tt, "常用值 默认")
	if form.Problem() != "" {
		t.Fatal("default timeout")
	}
}

func TestAdvancedProxyReferences(t *testing.T) {
	d := advancedFixture(t)
	if err := settings.Edit(func(s *settings.Settings) error {
		s.Proxies = []settings.NamedProxy{
			{ID: "east", Name: "East", URL: "http://synthetic.invalid:4567", Pass: "test-pass", User: "test-user"},
			{ID: "west", Name: "West", URL: "http://other.invalid:4567"},
			{ID: "group", Name: "Both", Members: []string{"east", "west"}},
		}
		s.Proxy = "@group"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	form, tt := advancedForm(t, d, "syncProxy")
	if !tt.HasText("Both · 代理组") || tt.HasText("test-pass") || tt.HasText("synthetic.invalid") {
		t.Fatal("unsafe label")
	}
	if err := settings.Edit(func(s *settings.Settings) error { s.Proxies[1].URL = "https://moved.invalid"; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := form.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("inherited group changed", err)
	}
	form, tt = advancedForm(t, d, "pluginProxy")
	advancedClick(t, tt, "代理连接方式")
	advancedClick(t, tt, "选择代理连接方式 @east")
	if _, err := form.Apply(t.Context()); err != nil || settings.Load().PluginProxy != "@east" {
		t.Fatal("saved proxy", err)
	}
	for _, raw := range []string{"direct", "ssh://test.invalid:22", "@east", "http://host:65536", "https://host/path", "http://name:pass@host?test=1"} {
		if _, issue := (proxyLogin{address: raw}).value(); issue == "" || strings.Contains(issue, "pass") {
			t.Fatal("unsafe validation")
		}
	}
}
