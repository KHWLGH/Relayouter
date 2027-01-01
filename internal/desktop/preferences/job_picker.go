package preferences

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var modelTasks = map[string]struct{ hint, mcp string }{
	"vision":       {"主模型不能看图时，由视觉模型读取图片并提供描述。自定义模型可在供应商的「图片输入」中标明能力。", "magpie-vision"},
	"imageGen":     {"Magpie Image 和未指定模型的生图请求使用此模型。关闭图像生成会一并关闭默认视频生成。", "magpie-image"},
	"videoGen":     {"Magpie Image 和未指定模型的视频请求使用此模型。关闭图像生成后会暂停使用，保留这里的选择。", "magpie-image"},
	"speechToText": {"未指定模型时，用此模型将录音转成文字。音频会发送到所选供应商。", ""},
	"textToSpeech": {"未指定模型时，用此模型朗读文字。待朗读的内容会发送到所选供应商。", ""},
	"searcher":     {"选择替模型联网搜索的服务或供应商。关闭此项不影响单独配置的搜索 API。", "magpie-web-search"},
	"groupDraft":   {"智能创建或编辑路由组时使用。自动选择优先使用记忆整理模型，其次使用视觉模型。", ""},
	"translate":    {"指定模型即允许将市场简介发送给模型翻译，可能产生费用。已安装技能的简介另行授权。", ""},
}

type jobPicker struct {
	field Preference
	jobCatalog
	original, initial, choice string
	hint, mcp, query          string
	assign                    func()
	visible                   []widgets.NamedValue
	list                      ui.ListState
	cursor                    int
}

func newJobPicker(f Preference, j jobCatalog, old string) *jobPicker {
	task := modelTasks[f.Key]
	p := &jobPicker{field: f, jobCatalog: j, original: old, initial: old, hint: task.hint, mcp: task.mcp}
	if f.Key == "imageGen" && old != "" && old != "off" {
		p.initial = gateway.ListedDrawer(old)
	}
	p.choice = p.initial
	p.list.Key = func(i int) any { return p.visible[i].Value }
	p.filter()
	return p
}

func (p *jobPicker) dirty() bool { return p.choice != p.initial }

func (p *jobPicker) filter() {
	p.cursor = 0
	p.visible = p.visible[:0]
	for _, v := range p.options {
		if widgets.Matches(p.query, v.Value, v.Name) {
			if v.Value == p.choice {
				p.cursor = len(p.visible)
			}
			p.visible = append(p.visible, v)
		}
	}
	p.list.ScrollTo(p.cursor, ui.Start)
}

func (p *jobPicker) status() string {
	switch {
	case p.choice == "off":
		if p.field.Key == "vision" {
			return "关闭后，无法看图的主模型会拒绝带新图片的请求。"
		}
		return "已选择关闭"
	case p.choice == "":
		return "自动选择（" + cmp.Or(p.automatic, "暂无可用模型") + "）"
	case p.missing != "" && !p.dirty():
		return p.original + " 已不可用。" + cmp.Or(fallbackNote(p.automatic), "目前没有可替代的模型。")
	case p.dirty():
		return "已选择 " + p.choice
	case !p.offers(p.choice):
		return "当前设置为 " + p.original + "（未在候选列表中列出）"
	default:
		return "当前设置为 " + p.original
	}
}

func fallbackNote(model string) string {
	if model == "" {
		return ""
	}
	return "当前自动改用 " + model + "。"
}

func modelHint(c *ui.Context, note string) {
	ui.Text(c, i18n.T(note)).FillWidth().Font(c.Theme().Font).FontSize(13).LineHeight(1.5).TextColor(widgets.Body).Shrink(0)
}

func (p *jobPicker) view(c *ui.Context) {
	modelHint(c, p.hint)
	widgets.Row(c, 46).Gap(6).Children(func() {
		widgets.Button(c, "自动", p.choice == "", func() { p.choice = "" })
		if p.field.Key != "groupDraft" {
			widgets.Button(c, settingDisplayValue("关闭"), p.choice == "off", func() { p.choice = "off" })
		}
		if p.assign != nil {
			ui.Spacer(c)
			tip := "在资源库中为客户端分配 " + p.mcp
			if p.dirty() {
				tip = "请先保存或还原当前选择"
			} else if p.choice == "off" {
				tip = "请先启用并保存模型"
			}
			widgets.Tip(c, widgets.Button(c, "分配 MCP 服务", false, p.assign).Disabled(p.dirty() || p.choice == "off"), tip)
		}
	})
	ui.Text(c, i18n.T(p.status())).FillWidth().Font(c.Theme().Font).FontSize(14).LineHeight(1.45).TextColor(widgets.Ink).Shrink(0)
	if !p.dirty() && p.note != "" {
		modelHint(c, p.note)
	}
	if len(p.options) == 0 {
		widgets.Rule(c)
		modelHint(c, "暂无可选模型。请在「供应商」中启用对应的模型，或检查已有模型的能力设置。")
		return
	}
	p.search(c)
	if len(p.visible) == 0 {
		modelHint(c, "没有匹配的模型，可改用供应商名称或模型 ID 搜索。")
		return
	}
	const rowHeight = 49
	_, h := c.Size()
	ui.List(c.Key("模型候选"), &p.list, len(p.visible), func(i int) {
		v := p.visible[i]
		selected := p.choice == v.Value
		row := widgets.Action(c, "选择模型 "+v.Value, func() {
			p.choice, p.cursor = v.Value, i
		}).KeepFocus().FillWidth().Height(rowHeight).Gap(10).PaddingX(9)
		if selected {
			row.Background(widgets.Shade)
		} else if i == p.cursor {
			row.Background(widgets.Soft)
		}
		row.Children(func() {
			if provider.IsGroupRef(v.Value) {
				widgets.Icon(c, "路由组", 20, widgets.Ink)
			} else {
				id, _, _ := strings.Cut(v.Value, "/")
				widgets.Brand(c, id, p.icons[id], 21)
			}
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				widgets.Tip(c, widgets.Label(c, v.Name, 14, widgets.Ink), v.Name)
				widgets.Tip(c, widgets.Label(c, v.Value, 12, widgets.Body).TruncateMiddle(), v.Value)
			})
			if selected {
				widgets.Icon(c, "ok", 17, widgets.Ink)
			}
		})
	}).FillWidth().PaddingRight(widgets.ScrollGutter).Height(min(float32(rowHeight*len(p.visible)), max(2*rowHeight, h-350)))
}

func (p *jobPicker) search(c *ui.Context) {
	widgets.Row(c, 50).Gap(8).Children(func() {
		const name = "查找可用模型"
		search := widgets.Flex(widgets.SearchField(c, name, &p.query, "搜索名称、供应商或模型 ID")).Label(i18n.T(name))
		search.OnChange(p.filter).OnSubmit(func() {
			if p.cursor < len(p.visible) {
				p.choice = p.visible[p.cursor].Value
			}
		})
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			search.Focus()
		}
		if p.query != "" {
			widgets.Quick(c, "close", "清除模型搜索", func() {
				p.query = ""
				p.filter()
			})
		}
		widgets.Label(c, fmt.Sprintf("%d 项", len(p.visible)), 13, widgets.Body)
		if len(p.visible) > 0 {
			before := p.cursor
			if search.OverlayShortcut(0, ui.KeyDown) {
				p.cursor = min(p.cursor+1, len(p.visible)-1)
			}
			if search.OverlayShortcut(0, ui.KeyUp) {
				p.cursor = max(0, p.cursor-1)
			}
			if before != p.cursor {
				p.list.ScrollIntoView(p.cursor)
			}
		}
	})
}
