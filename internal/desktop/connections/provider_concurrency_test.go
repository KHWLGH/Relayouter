package connections

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func trafficTester(s *core.Sheet, width int) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Children(func() { s.Body(c) })
	}, width, 1240)
}

func TestProviderTraffic(t *testing.T) {
	read := keySettingsFixture(t)
	widgets.LoadDesign()
	p := read()
	target := fixtureKeyTarget(p, 1)
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.editTraffic(target.info)
	s := h.sheet
	tt := trafficTester(s, 312)
	checkFormDirty(t, s, false)
	editorClick(t, tt, "每把密钥的并发请求 指定数量")
	changeCredentialField(t, tt, "每把密钥的并发请求数量", "1001")
	if s.Problem() == "" {
		t.Fatal("accepted invalid concurrency")
	}
	changeCredentialField(t, tt, "每把密钥的并发请求数量", "3")
	editorClick(t, tt, "同时使用的密钥 指定数量")
	changeCredentialField(t, tt, "同时使用的密钥数量", "1")
	changeCredentialField(t, tt, "输入最多排队（个）", "10001")
	if s.Problem() == "" {
		t.Fatal("accepted invalid queue")
	}
	changeCredentialField(t, tt, "输入最多排队（个）", "4")
	changeCredentialField(t, tt, "输入最长等待（秒）", "3601")
	if _, err := s.Apply(t.Context()); err == nil || s.Problem() == "" || read().MaxConcurrency != nil {
		t.Fatal("invalid wait committed partial changes")
	}
	changeCredentialField(t, tt, "输入最长等待（秒）", "20")
	editorClick(t, tt, "速率、会话与首字等待")
	changeCredentialField(t, tt, "输入每分钟请求数", "10001")
	if s.Problem() == "" {
		t.Fatal("invalid request rate accepted")
	}
	changeCredentialField(t, tt, "输入每分钟请求数", "20")
	changeCredentialField(t, tt, "输入窗口请求上限", "100")
	if s.Problem() == "" {
		t.Fatal("accepted a window without a duration")
	}
	changeCredentialField(t, tt, "输入滑动窗口（分钟）", "10081")
	if s.Problem() == "" {
		t.Fatal("accepted a window longer than seven days")
	}
	changeCredentialField(t, tt, "输入滑动窗口（分钟）", "300")
	changeCredentialField(t, tt, "输入活跃会话数", "6")
	changeCredentialField(t, tt, "输入等待首字（秒）", "601")
	if s.Problem() == "" {
		t.Fatal("invalid first token wait accepted")
	}
	changeCredentialField(t, tt, "输入等待首字（秒）", "8")
	checkFormDirty(t, s, true)
	if issue := s.Problem(); issue != "" {
		t.Fatal(issue)
	}
	applyModelSheet(t, s)
	q := read()
	if q.WindowMinutes != 300 || q.WindowRequests != 100 || q.MaxRPM != 20 || q.MaxSessions != 6 || q.FirstToken != 8 {
		t.Fatal("advanced limits lost")
	}
	if q.Concurrency() != 3 || q.AtOnce() != 1 || q.QueueLimit != 4 || q.QueueWait != 20 || q.NoQueue || q.Key != p.Key || !maps.Equal(q.AccountProxies, p.AccountProxies) {
		t.Fatal("traffic settings changed unrelated provider fields or did not persist")
	}
	if _, err := s.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale edit accepted")
	}
	d.editTraffic(target.info)
	tt = trafficTester(h.sheet, 458)
	editorClick(t, tt, "并发已满时排队")
	applyModelSheet(t, h.sheet)
	if q = read(); !q.NoQueue || q.QueueLimit != 4 || q.QueueWait != 20 {
		t.Fatal("disabling queue lost custom settings")
	}
	d.editTraffic(target.info)
	tt = trafficTester(h.sheet, 312)
	editorClick(t, tt, "恢复供应商默认值")
	applyModelSheet(t, h.sheet)
	if q = read(); q.NoQueue || q.QueueLimit != 0 || q.QueueWait != 0 || q.MaxAccounts != nil || q.MaxConcurrency != nil {
		t.Fatal("did not clear provider limits")
	}
	if q.WindowMinutes != 0 || q.WindowRequests != 0 || q.MaxRPM != 0 || q.MaxSessions != 0 || q.FirstToken != 0 {
		t.Fatal("advanced limits not cleared")
	}
}

func TestLaneConcurrency(t *testing.T) {
	read := keySettingsFixture(t)
	widgets.LoadDesign()
	p := read()
	target := fixtureKeyTarget(p, 1)
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	limit := 2
	p.MaxConcurrency = &limit
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	open := func() *ui.Tester {
		t.Helper()
		editorClick(t, trafficTester(d.keyDetailsSheet(target.info, target.key, read()), 458), "并发上限")
		return trafficTester(h.sheet, 312)
	}
	tt := open()
	editorClick(t, tt, "并发请求 指定数量")
	changeCredentialField(t, tt, "并发请求数量", "4")
	editorClick(t, tt, "并发请求 跟随供应商")
	checkFormDirty(t, h.sheet, false)
	editorClick(t, tt, "并发请求 指定数量")
	applyModelSheet(t, h.sheet)
	if n, ok := read().AccountConcurrencyOf(target.ref); !ok || n != 4 || read().LaneLimit() != 2 {
		t.Fatal("per-key override applied to wrong key")
	}
	tt = open()
	editorClick(t, tt, "并发请求 不限")
	applyModelSheet(t, h.sheet)
	if n, ok := read().AccountConcurrencyOf(target.ref); !ok || n != 0 {
		t.Fatal("unlimited treated as inherit")
	}
	tt = open()
	editorClick(t, tt, "并发请求 跟随供应商")
	applyModelSheet(t, h.sheet)
	if _, ok := read().AccountConcurrencyOf(target.ref); ok {
		t.Fatal("explicit override not removed")
	}
	tt = open()
	editorClick(t, tt, "并发请求 不限")
	p = read()
	p.MaxConcurrency = nil
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale inherited limit accepted")
	}
}

func TestLaneConcurrencySubscription(t *testing.T) {
	p, info := subscriptionSettingsFixture(t)
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	d.accountDetails(info, info.accounts[1])
	editorClick(t, trafficTester(h.sheet, 458), "并发上限")
	tt := trafficTester(h.sheet, 312)
	if strings.Contains(strings.Join(tt.Texts(), " "), "@test.invalid") {
		t.Fatal("revealed private account")
	}
	editorClick(t, tt, "并发请求 指定数量")
	changeCredentialField(t, tt, "并发请求数量", "5")
	applyModelSheet(t, h.sheet)
	saved := savedProviderOptions(t, p.ID)
	if n, ok := saved.AccountConcurrencyOf("two@test.invalid"); !ok || n != 5 || len(saved.AccountConcurrency) != 1 {
		t.Fatal("normalized subscription did not receive override")
	}
}
