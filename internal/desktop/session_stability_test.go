package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/history"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func TestSessionSearchTreeAtScale(t *testing.T) {
	widgets.LoadDesign()
	t.Cleanup(func() { widgets.Theme(false) })
	for _, size := range []struct {
		w, h  int
		scale float32
		night bool
		name  string
	}{{560, 420, 1.5, false, "session-search-small"}, {880, 580, 1.25, true, "session-search-dark"}} {
		widgets.Theme(size.night)
		d := sessionTreeDesktop()
		d.Phrase = "用量"
		d.BookHits.Data = &history.SessionHits{Phrase: d.Phrase, Matches: map[string]sessions.Hit{
			"0":       {Role: "user", Match: d.Phrase, After: "页第一次打开时，能不能先看到今天的数字？"},
			"feature": {Role: "assistant", Before: "可以复用已保存的", Match: d.Phrase, After: "概览。"},
		}}
		tt := ui.NewTester(d.view, size.w, size.h)
		tt.SetScale(size.scale)
		tt.SetDark(size.night)
		tt.Frame()
		controls := func(keys ...string) {
			t.Helper()
			for _, key := range keys {
				r, ok := tt.Find(key)
				if !ok || r.W < 20 || r.H < 20 || r.X < 0 || r.Y < 0 || r.X+r.W > float32(size.w)+1 || r.Y+r.H > float32(size.h)+1 {
					t.Errorf("%s %s: %v", size.name, key, r)
				}
			}
		}
		controls("会话全文查找", "清空搜索", "上个匹配会话", "下个匹配会话", "多选会话", "会话关系")
		saveUIPreview(t, tt, size.name)
		clickOn(t, tt, "多选会话")
		controls("全选会话", "清空搜索", "批量标签", "批量删除会话", "结束多选")
		clickOn(t, tt, "全选会话")
		if len(d.BookSelection) != 2 || !d.BookSelection["feature"] {
			t.Fatal("bulk selection included hidden rows or skipped the child")
		}
		saveUIPreview(t, tt, size.name+"-selected")
		clickOn(t, tt, "结束多选")
		for range 4 {
			tt.Key(ui.Cmd, ui.KeyF3)
			if d.SessionMenu.Selected != "feature" {
				t.Fatal("next search hit did not select the matching branch")
			}
			tt.Key(ui.Cmd|ui.Shift, ui.KeyF3)
			if d.SessionMenu.Selected != "0" {
				t.Fatal("previous search hit did not restore the parent")
			}
		}
	}
}
