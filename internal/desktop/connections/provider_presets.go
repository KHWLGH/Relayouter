package connections

import (
	"cmp"
	"net/url"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var presetKinds = []struct {
	kind provider.Kind
	name string
}{
	{"", "全部"},
	{provider.KindVendor, "模型厂商"},
	{provider.KindRelay, "中转平台"},
	{provider.KindLocal, "本地服务"},
	{provider.KindRemote, "远程服务"},
}

// Keep Magpie's IDs, order and regions intact. These are search aliases only.
var presetAliases = map[string]string{
	"anthropic": "claude", "openai": "chatgpt", "google": "谷歌",
	"deepseek": "深度求索", "moonshot": "月之暗面", "kimi": "月之暗面",
	"zhipu": "智谱", "stepfun": "阶跃星辰", "xiaomi": "小米",
	"baidu": "百度 千帆", "tencent": "腾讯云", "huaweicloud": "华为云",
	"volcengine": "火山引擎 方舟", "qwen": "通义千问 阿里云",
	"qwencloud": "通义千问 阿里云", "bailian": "百炼 阿里云", "alibaba": "阿里云",
	"siliconflow": "硅基流动", "modelscope": "魔搭", "nvidia": "英伟达",
}

type presetOption struct {
	id, name, icon, host, keywords string
	kind                           provider.Kind
}

func describePreset(p *provider.PresetDef) presetOption {
	host := ""
	if u, err := url.Parse(cmp.Or(p.Chat, p.Responses, p.Anthropic, p.Decide)); err == nil {
		host = u.Host
	}
	base, _, _ := strings.Cut(p.ID, "-")
	words := []string{p.ID, p.Name, p.Short, host, strings.TrimSuffix(p.Icon, "-color"), presetAliases[base]}
	for _, r := range p.Regions {
		words = append(words, r.Name, r.ID)
	}
	for _, k := range presetKinds {
		if p.Kind == k.kind {
			words = append(words, k.name)
		}
	}
	if p.ID == provider.VertexPreset {
		host = "Google Cloud"
	} else if p.Endpoint != "" && host == "" {
		host = "需要填写地址"
	}
	return presetOption{
		id: p.ID, name: widgets.MagpieCaption(p.Name), icon: p.Icon, kind: p.Kind,
		host: host, keywords: strings.ToLower(strings.Join(words, " ")),
	}
}

func PresetKeywords(p *provider.PresetDef) string {
	return describePreset(p).keywords
}

func presetOptions(presets []provider.PresetDef) []presetOption {
	options := make([]presetOption, 0, len(presets))
	for i := range presets {
		options = append(options, describePreset(&presets[i]))
	}
	return options
}

type presetPicker struct {
	open, focus bool
	kind        provider.Kind
	query       string
	cursor      int
	list        ui.ListState
	visible     []presetOption
}

func (p *presetPicker) filter(options []presetOption, selected string) {
	words := strings.Fields(strings.ToLower(p.query))
	p.visible = p.visible[:0]
	p.cursor = 0
	for _, option := range options {
		if p.kind != "" && option.kind != p.kind {
			continue
		}
		if slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(option.keywords, word) }) {
			continue
		}
		if option.id == selected || len(words) == 1 && option.id == words[0] {
			p.cursor = len(p.visible)
		}
		p.visible = append(p.visible, option)
	}
	p.list.ScrollTo(p.cursor, ui.Start)
}

func presetField(c *ui.Context, options []presetOption, current provider.PresetDef, choose func(string)) {
	button := widgets.Flex(ui.ButtonBase(c.Key("供应商预设")).Label(i18n.T("供应商预设"))).
		Height(34).Gap(8).PaddingX(10).Radius(5).Background(widgets.Soft).Cursor(ui.CursorPointer)
	p := ui.Local(button, "picker", func() presetPicker { return presetPicker{} })
	button.OnClick(func() {
		if p.open {
			p.open = false
			return
		}
		*p = presetPicker{open: true, focus: true}
		p.filter(options, current.ID)
	})
	if button.Hovered() || p.open {
		button.Background(widgets.Shade)
	}
	button.Children(func() {
		if current.ID == "" {
			ui.Icon(c, widgets.SearchIcon).Size(16, 16).TextColor(widgets.Body)
			widgets.Flex(widgets.Label(c, "搜索供应商预设", 13, widgets.Body))
		} else {
			widgets.Brand(c, current.ID, current.Icon, 22)
			title := widgets.MagpieCaption(current.Name)
			widgets.Tip(c, widgets.Flex(widgets.Label(c, title, 14, widgets.Ink)).FontWeight(600), title)
		}
		ui.Icon(c, widgets.DownIcon).Size(15, 15).TextColor(widgets.Body)
	})
	if !p.open {
		return
	}
	pick := func(id string) {
		p.open = false
		choose(id)
	}
	ui.PopoverBase(c, button, &p.open, func(panel ui.Element) {
		w, h := c.Size()
		r := button.Bounds()
		space := max(r.Y, h-r.Y-r.H)
		panel.Width(min(528, w-52)).MarginTop(5).Padding(10).Radius(8).Background(widgets.Paper).
			Border(1, widgets.Line).Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, .15))
		search := widgets.SearchField(c, "查找供应商预设", &p.query, "搜索名称、ID 或域名").Label(i18n.T("查找供应商预设")).Height(34).PaddingX(10)
		if p.query != "" {
			search.PaddingRight(36)
			widgets.Action(c, "清除预设搜索", func() {
				p.query, p.focus = "", true
				p.filter(options, "")
			}).Absolute().Right(14).Top(14).Size(26, 26).KeepFocus().Children(func() {
				ui.Icon(c, widgets.CloseIcon).Size(14, 14).TextColor(widgets.Body)
			})
		}
		if p.focus {
			search.Focus()
			p.focus = false
		}
		search.OnChange(func() {
			p.filter(options, "")
		}).OnSubmit(func() {
			if p.cursor < len(p.visible) {
				pick(p.visible[p.cursor].id)
			}
		})
		widgets.Row(c, 42).Gap(4).Children(func() {
			for _, k := range presetKinds {
				widgets.Segment(c, "预设分类 "+k.name, k.name, p.kind == k.kind, func() {
					p.kind = k.kind
					p.filter(options, "")
					p.focus = true
				}).KeepFocus()
			}
			ui.Spacer(c)
			widgets.Label(c, widgets.Number(len(p.visible))+" 项", 12, widgets.Body).MarginRight(8)
		})
		widgets.Rule(c)
		if len(p.visible) == 0 {
			widgets.Row(c, 72).Center().Gap(12).Children(func() {
				widgets.Label(c, "没有找到匹配的预设", 14, widgets.Body)
				widgets.Button(c, "重置筛选", false, func() {
					p.kind, p.query, p.focus = "", "", true
					p.filter(options, "")
				})
			})
			return
		}
		move := func(delta int) {
			p.cursor = max(0, min(p.cursor+delta, len(p.visible)-1))
			p.list.ScrollIntoView(p.cursor)
		}
		search.OnShortcut(0, ui.KeyDown, func() { move(1) })
		search.OnShortcut(0, ui.KeyUp, func() { move(-1) })
		const rowHeight = 39
		rows := min(len(p.visible), 8, max(1, int((space-116)/rowHeight)))
		ui.List(c.Key("供应商预设列表"), &p.list, len(p.visible), func(i int) {
			item := p.visible[i]
			b := widgets.TextAction(c, "选择供应商预设 "+item.id, func() { pick(item.id) }).
				KeepFocus().FillWidth().Height(rowHeight).Gap(10)
			if i == p.cursor {
				b.Background(widgets.Soft)
			}
			widgets.CardTip(c, b, item.name+"\nID  "+item.id+"\n"+item.host).Children(func() {
				widgets.Brand(c, item.id, item.icon, 24)
				widgets.Label(c, item.name, 14, widgets.Ink).MaxWidthPercent(55).FontWeight(550)
				widgets.Flex(widgets.Label(c, item.host, 12, widgets.Body)).TextAlign(ui.End).TruncateMiddle()
				if current.ID == item.id {
					widgets.Icon(c, "ok", 16, widgets.Ink)
				} else {
					ui.Box(c).Size(16, 16)
				}
			})
		}).PaddingRight(widgets.ScrollGutter).FillWidth().Height(float32(rows * rowHeight)).MarginTop(5)
	})
}
