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
	tt := ui.NewTester(d.view, 840, 600)
	clickOn(t, tt, "提供 gpt-6.3-astra")
	clickOn(t, tt, "提供 gpt-6.2-sol")
	tt.Move(0, 0)
	for _, size := range [][2]int{{840, 600}, {560, 420}, {660, 460}, {1280, 760}, {1440, 810}} {
		tt.SetSize(size[0], size[1])
		tt.Frame()
		name := fmt.Sprintf("provider-models-%dx%d", size[0], size[1])
		saveUIPreview(t, tt, name)
		for _, label := range []string{"提供 gpt-6.3-astra", "提供 gpt-6-luna", "保存模型修改", "取消模型修改", "在客户端列表中"} {
			r, ok := tt.Find(label)
			if !ok || r.Y+r.H > float32(size[1]) || r.X+r.W > float32(size[0]) {
				t.Errorf("%s: %s out of view %+v", name, label, r)
			}
		}
	}
	clickOn(t, tt, "展开模型列表")
	saveUIPreview(t, tt, "provider-models-expanded")
	if tt.HasText("添加密钥") || !tt.HasText("保存模型修改") {
		t.Fatal("expanded view lost the draft or left the key pane open")
	}
	clickOn(t, tt, "恢复双栏")
	if !tt.HasText("添加密钥") || !tt.HasText("保存模型修改") {
		t.Fatal("restoring split view lost the draft")
	}
	clickOn(t, tt, "取消模型修改")
	cat := d.Providers.Data
	p := cat.Sources["openai"]
	p.Name = "模型服务"
	p.Host = "gateway.example.com"
	p.Models = nil
	for _, src := range previewProviders {
		for _, m := range src.models {
			p.Models = append(p.Models, widgets.Item{ID: m.ID, Name: m.Name, Note: widgets.ShortNum(m.Context) + " 上下文"})
			p.Allowed[m.ID] = true
		}
	}
	p.AllModels = p.Models
	cat.Sources["openai"] = p
	cat.Items[0].Name = p.Name
	tt.SetSize(940, 650)
	tt.Frame()
	clickOn(t, tt, "提供 gpt-6.3-astra")
	clickOn(t, tt, "提供 claude-sonnet-5-6")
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
