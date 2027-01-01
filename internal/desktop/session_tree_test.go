package desktop

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func sessionTreeDesktop() *desktop {
	d := fixture()
	d.Section = "Sessions"
	d.Options.GroupByFolder = true
	d.SessionMenu.Selected = "0"
	b := d.Books.Data
	b.Items = nil
	base := time.Now().Add(-24 * time.Hour)
	add := func(id, agent, folder, title, parent, role string) {
		row := sessions.Session{ID: id, Agent: agent, Title: title, Cwd: folder, ParentSession: parent, Role: role, Last: base, Start: base.Add(-time.Hour)}
		base = base.Add(-time.Hour)
		if id == "0" {
			row.Subagents = []sessions.Subagent{{ID: "author", Kind: "Builder", Title: "整理组件目录", Last: base}, {ID: "verify", Kind: "Explore", Title: "核对依赖边界", Parent: "author", Last: base}}
			row.Models = []sessions.Model{{Model: "sonnet"}}
		}
		b.ByID[id] = row
		b.Items = append(b.Items, widgets.Item{ID: id, Name: title, Note: widgets.ContextAgentName(agent) + "  " + widgets.SessionLast(base)})
	}
	add("0", "claude", "C:/work/Relayouter/desktop", "用量页首次打开优化", "", "")
	add("feature", "claude", "C:/work/Relayouter/desktop", "图表缓存方案", "0", "branch")
	add("index", "claude", "C:/work/Relayouter/desktop", "检查索引状态", "feature", "subagent")
	add("tray", "codex", "C:/work/Relayouter/tray", "托盘额度卡片", "", "")
	add("root", "codex", "C:/work/Relayouter", "整理版本说明", "", "")
	add("other", "codex", "C:/work/Tools", "改进导出脚本", "", "")
	return d
}

func TestSessionFamilyDesktop(t *testing.T) {
	widgets.LoadDesign()
	t.Cleanup(func() { widgets.Theme(false) })
	d := sessionTreeDesktop()
	tt := ui.NewTester(d.view, 1100, 820)
	clickOn(t, tt, "展开关联会话 0")
	clickOn(t, tt, "展开关联会话 feature")
	if !tt.HasText("检查索引状态") {
		t.Fatal("missing nested child", tt.Texts())
	}
	saveUIPreview(t, tt, "session-tree")
	clickOn(t, tt, "会话关系")
	if d.Dialog == nil || d.Dialog.Title != "会话关系" {
		t.Fatal("relationship panel did not open")
	}
	saveUIPreview(t, tt, "session-relationships")
	clickOn(t, tt, "打开 核对依赖边界")
	if d.SessionSub != "verify" || d.ReadingID != "0" || d.Reader.Data != nil || d.Dialog != nil {
		t.Fatal("embedded selection retained the parent transcript")
	}
	clickOn(t, tt, "返回上级会话")
	if d.SessionSub != "author" {
		t.Fatal("missing intermediate agent")
	}
	clickOn(t, tt, "返回上级会话")
	if d.SessionSub != "" {
		t.Fatal("could not return to parent")
	}
	clickOn(t, tt, "选择 index")
	if d.ReadingID != "index" {
		t.Fatal("not reading independent child")
	}
	clickOn(t, tt, "折叠所有项目")
	if tt.HasText("托盘额度卡片") || d.SessionMenu.Selected != "index" {
		t.Fatal("collapse-all did not preserve the active session")
	}
	clickOn(t, tt, "定位当前会话")
	if _, ok := tt.Find("选择 index"); !ok {
		t.Fatal("active row was not revealed")
	}
	clickOn(t, tt, "折叠所有项目")
	clickOn(t, tt, "展开所有项目")
	if !tt.HasText("托盘额度卡片") {
		t.Fatal("expand-all did not restore sessions")
	}
	clickOn(t, tt, "折叠项目 C:/work/Relayouter")
	if d.SessionMenu.Selected != "index" || d.ReadingID != "index" {
		t.Fatal("folding closed active thread")
	}
	clickOn(t, tt, "返回上级会话")
	if d.SessionMenu.Selected != "feature" || !tt.HasText("图表缓存方案") {
		t.Fatal("jump did not reveal project")
	}
	clickOn(t, tt, "打开子 Agent embedded/0/verify")
	if d.ReadingID != "0" || d.SessionSub != "verify" {
		t.Fatal("failed to open inline target")
	}
	clickOn(t, tt, "多选会话")
	clickOn(t, tt, "全选会话")
	if len(d.BookSelection) != 6 || d.BookSelection["embedded/0/verify"] {
		t.Fatal("selection included inline transcript", d.BookSelection)
	}
}

func TestSessionTreeSizes(t *testing.T) {
	widgets.LoadDesign()
	t.Cleanup(func() { widgets.Theme(false) })
	for _, size := range []struct {
		w, h  int
		scale float32
		night bool
		name  string
	}{{560, 420, 1, false, "session-narrow"}, {660, 600, 1.5, true, "session-dark"}, {1280, 840, 2, true, "session-large"}} {
		widgets.Theme(size.night)
		d := sessionTreeDesktop()
		tt := ui.NewTester(d.view, size.w, size.h)
		tt.SetDark(size.night)
		tt.SetScale(size.scale)
		tt.Frame()
		for _, key := range []string{"会话关系", "会话分支", "会话全文查找", "多选会话"} {
			r, ok := tt.Find(key)
			if !ok || r.W < 20 || r.H < 20 || r.X < 0 || r.Y < 0 || r.X+r.W > float32(size.w)+1 || r.Y+r.H > float32(size.h)+1 {
				t.Errorf("%s %s: %v", size.name, key, r)
			}
		}
		saveUIPreview(t, tt, size.name)
		clickOn(t, tt, "会话关系")
		clickOn(t, tt, "打开 图表缓存方案")
		if d.ReadingID != "feature" || d.SessionSub != "" {
			t.Fatal("wrong branch")
		}
	}
}
