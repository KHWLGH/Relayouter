package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

func TestAgentEffortViews(t *testing.T) {
	testenv.IsolateAccounts(t)
	defer i18n.Set(i18n.Lang())
	i18n.Set("zh")
	widgets.LoadDesign()
	d := fixture()
	d.Section = "Agents"
	d.OpenAgent("Claude Code")
	for _, size := range []struct {
		width, height int
		name          string
	}{{560, 420, "small"}, {1440, 810, "wide"}} {
		view := ui.NewTester(d.view, size.width, size.height)
		saveUIPreview(t, view, "agent-effort-"+size.name)
		r, ok := view.Find("调整推理强度")
		if !ok || r.W < 80 || r.X+r.W > float32(size.width) || r.Y+r.H > float32(size.height) {
			t.Errorf("%s: effort rail outside agent pane %+v", size.name, r)
		}
	}
	d.trayModels.Select("Codex", "effort")
	tray := ui.NewTester(d.trayView, trayWidth, 210)
	saveUIPreview(t, tray, "tray-effort")
	if r, ok := tray.Find("调整推理强度"); !ok || r.W < trayWidth-60 || !tray.HasText("方向键调整，Esc 返回") {
		t.Fatal("tray lost the slider or its keyboard instructions", r, tray.Texts())
	}
}

func TestAgentSharedSwitchViews(t *testing.T) {
	testenv.IsolateAccounts(t)
	defer i18n.Set(i18n.Lang())
	i18n.Set("zh")
	widgets.LoadDesign()
	d := fixture()
	d.Section = "Agents"
	a := d.Agents.Data.Agents["Claude Code"]
	d.OpenAgent(a.ID)
	d.trayModels.Select(a.ID, "model")
	main := ui.NewTester(d.view, 1440, 810)
	tray := ui.NewTester(d.trayView, trayWidth, 465)
	const model = "GPT-6.3 Astra"
	const ref = "openai/gpt-6.3-astra"
	clickOn(t, main, "收藏模型 "+model)
	main.Frame()
	if !main.HasText("取消收藏 " + model) {
		t.Fatal("favorite was not added", main.Texts())
	}
	clickOn(t, tray, "收藏模型")
	if !tray.HasText("取消收藏 "+model) || tray.HasText("选择主模型 Gemini Neon") {
		t.Fatal("tray favorites differ from the main picker", tray.Texts())
	}
	clickOn(t, tray, "最近使用")
	clickOn(t, main, "最近使用")
	// Stage a pending change without running the worker for this fixture.
	d.PrepareAgentChoice(a, a.Primary(), model)
	d.Saving = true
	main.Frame()
	tray.Frame()
	if !main.HasText("网关  "+ref) || !main.HasText("没有匹配的模型") || !tray.HasText("没有匹配的模型") {
		t.Fatal("new route not previewed or recents changed before save", main.Texts(), tray.Texts())
	}
	d.Saving = false
	widgets.RememberModel(ref)
	main.Frame()
	tray.Frame()
	if !main.HasText("取消收藏 "+model) || !tray.HasText("取消收藏 "+model) {
		t.Fatal("saved recents or favorite was not shared", main.Texts(), tray.Texts())
	}
	clickOn(t, tray, "取消收藏 "+model)
	main.Frame()
	if !main.HasText("收藏模型 " + model) {
		t.Fatal("tray favorite edit was not picked up", main.Texts())
	}
}
