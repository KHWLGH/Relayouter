package connections

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func groupIdentityPage(d *Manager, width, height int) *ui.Tester {
	left, top := float32(0), float32(117)
	if width >= 698 {
		left, top = 138, 81
	}
	available := float32(width) - left
	padding := min(widgets.Tokens.Sizes.PagePadding, max(12, (available-380)*.06))
	d.ContentWidth = available - 2*padding
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().PaddingLeft(left + padding).PaddingRight(padding).PaddingTop(top).
			Background(widgets.Paper).Font(widgets.Tokens.Font.En).Children(func() {
			d.ProviderView(c, d.Providers.Data)
		})
	}, width, height)
}

func TestGroupIdentityLayout(t *testing.T) {
	d := groupIdentityFixture(t)
	t.Cleanup(func() { widgets.Theme(false) })
	g := provider.Group{
		ID: "weekly-routing-pool", Name: "常用模型", Members: []string{"first/first-model"},
		Routing: provider.Rotate, Redact: provider.RedactOff,
	}
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	g.Members = append(g.Members, "second/second-model")
	g.Redact, g.Routing = provider.RedactOn, provider.Ordered
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	if err := provider.PinGroup(g.ID, true); err != nil {
		t.Fatal(err)
	}
	cat, err := ReadProviders(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	d.Providers.Data = cat
	d.Agents.Data = &AgentCatalog{
		Agents:  map[string]AgentInfo{"one": {Name: "First"}, "two": {Name: "Second"}},
		targets: map[string][]modelTarget{g.Ref(): {{agentID: "one", value: "a"}, {agentID: "two", value: "b"}}},
	}
	d.GroupMenu.Selected = g.ID
	for _, size := range []struct {
		w, h  int
		scale float32
	}{{560, 420, 1}, {660, 600, 1.5}, {1180, 780, 2}} {
		for _, night := range []bool{false, true} {
			widgets.Theme(night)
			display := func(tt *ui.Tester) {
				tt.SetScale(size.scale)
				tt.SetDark(night)
				tt.Frame()
			}
			check := func(tt *ui.Tester, labels ...string) {
				t.Helper()
				for _, label := range labels {
					r, ok := tt.Find(label)
					if !ok || r.W < 20 || r.X < 0 || r.X+r.W > float32(size.w) || r.Y < 0 || r.Y+r.H > float32(size.h) {
						t.Fatalf("%dx%d dark %t scale %v clipped %s %v", size.w, size.h, night, size.scale, label, r)
					}
				}
			}
			page := groupIdentityPage(d, size.w, size.h)
			display(page)
			check(page, "编辑路由组", "路由组更多操作", "启用路由组", "设为主模型 "+g.Ref(), "取消置顶")
			if err := page.Click("路由组更多操作"); err != nil {
				t.Fatal(err)
			}
			check(page, "复制路由组", "修改路由组 ID", "版本历史")
			if err := page.Click("版本历史"); err != nil {
				t.Fatal(err)
			}
			h := d.Host.(*providerEditorHost)
			history := groupEditorTester(h.sheet, size.w, size.h)
			display(history)
			check(history, "还原 v1")
			if err := history.Click("还原 v1"); err != nil || h.sheet.Submit != "还原 v1" {
				t.Fatal("could not reach restore", err)
			}
			for _, op := range []struct{ title, field string }{
				{"复制路由组", "输入副本名称"},
				{"修改路由组 ID", "输入新路由组 ID"},
			} {
				if err := page.Click("路由组更多操作"); err != nil {
					t.Fatal(err)
				}
				if err := page.Click(op.title); err != nil {
					t.Fatal(err)
				}
				form := groupEditorTester(h.sheet, size.w, size.h)
				display(form)
				field, ok := form.AccessByRole(ui.RoleTextField, op.field)
				if !ok || field.ReadOnly || field.Offscreen || field.Bounds.Y+field.Bounds.H > float32(size.h)-66 {
					t.Fatalf("inaccessible field %s at %dx%d", op.field, size.w, size.h)
				}
			}
		}
	}
}
