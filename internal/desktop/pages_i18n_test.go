package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func TestPageLanguages(t *testing.T) {
	widgets.LoadDesign()
	defer i18n.Set(i18n.Lang())
	d := fixture()
	d.OpenAgent("Claude Code")
	d.Trash.Data = &[]sessions.Trashed{
		{Key: "one", ID: "1", Title: "删除", Agent: "Codex", Gateway: true},
		{Key: "two", ID: "2", Title: "模型", Agent: "Claude Code", Cwd: "Relayouter"},
	}
	d.Previous = []core.Location{{Section: "01-Usage", Tab: "概览"}}
	tt := ui.NewTester(d.view, minWidth, minHeight)
	for _, lang := range []string{"zh", "en", "zh-TW", "ja", "de", "ko"} {
		i18n.Set(lang)
		for _, p := range []struct {
			name, section, sub string
			targets            []string
		}{
			{"agents", "Agents", "", []string{"快捷切换", "模型列表", "上下文与压缩", "高级设置", "配置预览"}},
			{"providers", "03-Providers", "", []string{"可用模型", "测试模型"}},
			{"groups", "03-Providers", "路由组", []string{"从模板新建", "智能新建", "智能编辑"}},
			{"gateway", "Gateway", "", []string{"接入示例"}},
			{"keys", "Gateway", "网关密钥", nil},
			{"mcp", "Library", "MCP 服务", []string{"MCP 管理", "添加服务"}},
			{"instructions", "Library", "指令集", []string{"新建指令集", "编辑共享指令"}},
			{"plugins", "Library", "Claude 插件", []string{"检查托管更新", "官方市场"}},
			{"library", "Library", "技能", []string{"检查更新", "安装技能"}},
			{"trash", "Sessions", "回收站", []string{"全选回收记录"}},
			{"sessions", "Sessions", "", []string{"返回用量", "网关记录", "回收站", "读取权限", "会话用量"}},
			{"works", "Artifacts", "", []string{"新建作品", "作品选项"}},
		} {
			d.Section, d.Sub = p.section, p.sub
			if p.section == "Library" {
				d.OpenResourceKind(p.sub)
			}
			if p.name == "trash" {
				d.ResetSessionTrash()
				tt.Frame()
				if err := tt.Click(i18n.T("全选回收记录")); err != nil {
					t.Fatal(lang, err, tt.Texts())
				}
			}
			tt.Frame()
			if p.name == "trash" && (!tt.HasText("删除") || !tt.HasText(i18n.T("恢复所选"))) {
				t.Errorf("%s: deleted session names or multi-select changed: %q", lang, tt.Texts())
			}
			saveUIPreview(t, tt, "front-"+lang+"-"+p.name)
			var prev ui.Rect
			for _, key := range p.targets {
				label := i18n.T(key)
				r, ok := tt.Find(label)
				// A section and one of its controls can share a translated name.
				for _, node := range tt.AccessAll() {
					if node.Name == label && node.Bounds.X >= prev.X+prev.W && node.Bounds.W > 0 {
						r, ok = node.Bounds, true
						break
					}
				}
				if !ok || r.W < 12 || r.X < 0 || r.X+r.W > minWidth+1 || r.Y+r.H > minHeight+1 || (prev.W != 0 && prev.X+prev.W > r.X+1 && r.Y < prev.Y+prev.H) {
					t.Errorf("%s/%s: %q absent, clipped, or overlapping %v after %v", lang, p.name, label, r, prev)
				}
				prev = r
			}
		}
	}
}

func TestPageActivityFilters(t *testing.T) {
	widgets.LoadDesign()
	defer i18n.Set(i18n.Lang())
	d := fixture()
	d.Section, d.Tab, d.Sub = "01-Usage", "会话", ""
	tt := ui.NewTester(d.view, minWidth, minHeight)
	for _, lang := range []string{"zh", "en", "zh-TW", "ja", "de", "ko"} {
		i18n.Set(lang)
		tt.Frame()
		saveUIPreview(t, tt, "front-"+lang+"-stats")
		for _, key := range []string{"全部 Agent", "全部模型", "全部项目", "全部标签", "搜索会话用量"} {
			r, ok := tt.Find(i18n.T(key))
			if !ok || r.W < 76 || r.X < 0 || r.X+r.W > minWidth+1 {
				t.Errorf("%s: %q absent or too narrow: %v", lang, key, r)
			}
		}
	}
}

func TestPageContentKeepsOriginalLanguage(t *testing.T) {
	widgets.LoadDesign()
	defer i18n.Set(i18n.Lang())
	i18n.Set("en")
	d := fixture()
	d.Section, d.Sub = "Sessions", ""
	d.Books.Data.Items[0].Name = "设置"
	s := d.Books.Data.ByID["0"]
	s.Title = "项目"
	d.Books.Data.ByID["0"] = s
	d.Reader.Data.Parts[0].Text = "删除"
	tt := ui.NewTester(d.view, minWidth, minHeight)
	tt.Frame()
	for _, original := range []string{"设置", "项目", "删除"} {
		if i18n.T(original) == original || !tt.HasText(original) {
			t.Errorf("session text %q changed with the interface language: %q", original, tt.Texts())
		}
	}
}
