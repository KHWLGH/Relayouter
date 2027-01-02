package desktop

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestProviderModelWorkspace(t *testing.T) {
	testenv.IsolateAccounts(t)
	defer i18n.Set(i18n.Lang())
	i18n.Set("zh")
	widgets.LoadDesign()
	d := fixtureAt(time.Date(2026, time.December, 31, 17, 42, 0, 0, time.Local))
	d.Section = "03-Providers"
	d.ProviderTab = "可用模型"
	cat := d.Providers.Data
	p := cat.Sources["openai"]
	p.Mode, p.Models = "selected", p.Models[:2]
	p.Allowed = map[string]bool{p.Models[0].ID: true, p.Models[1].ID: true}
	cat.Sources["openai"] = p
	tt := ui.NewTester(d.view, 840, 600)
	tt.Move(0, 0)
	for _, size := range [][2]int{{840, 600}, {560, 420}, {660, 460}, {1280, 760}, {1440, 810}} {
		tt.SetSize(size[0], size[1])
		tt.Frame()
		name := fmt.Sprintf("provider-models-%dx%d", size[0], size[1])
		saveUIPreview(t, tt, name)
		for _, label := range []string{"提供 gpt-6.3-astra", "提供 gpt-6-luna", "分类", "模型 ID", "模型批量操作"} {
			r, ok := tt.Find(label)
			if !ok || r.Y+r.H > float32(size[1]) || r.X+r.W > float32(size[0]) {
				t.Errorf("%s: %s out of view %+v", name, label, r)
			}
		}
		search, ok := tt.Access("模型查找")
		filter, hasFilter := tt.Find("分类")
		if !ok || search.Placeholder != "搜索模型" || !hasFilter || filter.W > 30 ||
			filter.X < search.Bounds.X || filter.X+filter.W > search.Bounds.X+search.Bounds.W {
			t.Errorf("%s: expected a filter icon inside the search field, got %q %+v %+v", name, search.Placeholder, search.Bounds, filter)
		}
		for _, label := range []string{"2 / 4", "0 / 2", "展开或折叠 OpenAI", "全选 OpenAI", "取消本组 OpenAI", "添加模型", "临时停用供应商", "供应商请求记录"} {
			if _, found := tt.Find(label); found {
				t.Errorf("%s: unexpected single-maker control %q", name, label)
			}
		}
		r, found := tt.Find("可用模型")
		if !found {
			t.Fatal("missing model title")
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.Advance(widgets.TipDelay + time.Millisecond)
		if !tt.HasText("已启用 2 / 4") {
			t.Errorf("%s: the model count was unavailable on hover", name)
		}
		tt.Move(0, 0)
	}
	clickOn(t, tt, "展开模型列表")
	saveUIPreview(t, tt, "provider-models-expanded")
	if tt.HasText("添加密钥") || tt.HasText("保存模型修改") || !tt.HasText("模型设置") {
		t.Fatal("expanded view lost model controls or left the key pane open")
	}
	clickOn(t, tt, "恢复双栏")
	if !tt.HasText("添加密钥") || tt.HasText("保存模型修改") || !tt.HasText("模型设置") {
		t.Fatal("restoring split view lost model controls")
	}
	p.Name = "模型服务"
	p.Host = "gateway.example.com"
	p.Models = nil
	for _, src := range previewProviders {
		for _, m := range src.models {
			p.Models = append(p.Models, widgets.Item{ID: m.ID, Name: m.Name, Note: widgets.ShortNum(m.Context) + " 上下文"})
		}
	}
	p.AllModels = p.Models
	p.Allowed = map[string]bool{}
	p.Models = nil
	for _, m := range p.AllModels {
		if m.ID == "gpt-6.3-astra" || m.ID == "claude-sonnet-5-6" {
			p.Models = append(p.Models, m)
			p.Allowed[m.ID] = true
		}
	}
	cat.Sources["openai"] = p
	cat.Items[0].Name = p.Name
	tt.SetSize(940, 650)
	tt.Frame()
	tt.Move(0, 0)
	tt.Frame()
	saveUIPreview(t, tt, "provider-models-many")
	tt.SetSize(560, 420)
	tt.Frame()
	saveUIPreview(t, tt, "provider-models-many-small")
	i18n.Set("de")
	tt.Frame()
	saveUIPreview(t, tt, "provider-models-de-small")
}

func TestModelSwitchWorkspace(t *testing.T) {
	testenv.IsolateAccounts(t)
	defer i18n.Set(i18n.Lang())
	i18n.Set("zh")
	widgets.LoadDesign()
	d := fixtureAt(time.Date(2026, time.December, 31, 17, 42, 0, 0, time.Local))
	d.Section = "Agents"
	d.OpenAgent("Claude Code")
	tt := ui.NewTester(d.view, 660, 600)
	saveUIPreview(t, tt, "agents")
	tt.SetSize(1440, 810)
	tt.Frame()
	if !tt.HasText("全部模型") || !tt.HasText("直连") || !tt.HasText("收藏模型") {
		t.Fatal("wide workspace lost its inline picker")
	}
	saveUIPreview(t, tt, "agents-wide")
	d.trayModels.Select("OpenCode", "model")
	tray := ui.NewTester(d.trayView, trayWidth, 465)
	clickOn(t, tray, "查找 Agent 模型")
	tray.Type("DeepSeek")
	tray.Move(0, 0)
	tray.Frame()
	if !tray.HasText("直连") || !tray.HasText("网关") || tray.HasText("Claude Sonnet 5.6") {
		t.Fatal("tray search should keep both sources of DeepSeek Flash", tray.Texts())
	}
	saveUIPreview(t, tray, "tray-models")
}
