package connections

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Keep partial input (including a temporarily invalid suffix) with the
// model across filtering and nested forms. Only parsed limits enter a draft.
type modelLimitInput struct {
	text    string
	number  int
	invalid bool
}

func (r *preferenceRow) invalidLimit() string {
	if r.limits[0].invalid {
		return "上下文窗口"
	}
	if r.limits[1].invalid {
		return "最大输出"
	}
	return ""
}

func (r *preferenceRow) changed() bool {
	return r.value != r.saved || r.invalidLimit() != ""
}

func (f *modelLimitInput) field(c *ui.Context, title, id string, dst *int, listed int) {
	if f.number != *dst {
		*f = modelLimitInput{number: *dst}
		if *dst != 0 {
			f.text = strconv.Itoa(*dst)
		}
	}
	hint := "自动"
	if listed > 0 {
		hint = strconv.Itoa(listed)
	}
	field := providerInput(c, title, hint, &f.text).Label(i18n.T(title) + " " + id).Height(31).FillWidth()
	field.OnChange(func() {
		n, err := parseModelLimit(f.text)
		f.invalid = err != nil
		if err == nil {
			f.number, *dst = n, n
		}
	})
	if f.invalid {
		field.BorderColor(ui.Hex("#d3504c"))
	}
	widgets.Tip(c, field, "Token 数，支持 128k、1m，留空恢复默认")
}

type modelPreferenceView struct {
	sheet                            *core.Sheet
	info                             ProviderInfo
	editor                           *modelEditor
	rows                             []preferenceRow
	protocols                        []widgets.NamedValue
	query, last                      string
	modified                         bool
	details                          ui.Handle
	editing                          *preferenceRow
	shown                            []*preferenceRow
	selected                         int
	rail                             ui.ListState
	capabilities                     *preferenceRow
	previewID, previewAlias, preview string
}

func (v *modelPreferenceView) filter() {
	if v.shown != nil && v.last == v.query {
		return
	}
	v.last = v.query
	v.shown = make([]*preferenceRow, 0, len(v.rows))
	for i := range v.rows {
		r := &v.rows[i]
		if v.modified && !r.changed() {
			continue
		}
		if v.query == "" || widgets.Matches(v.query, r.model.ID, r.model.Name, v.info.catalogNames[r.model.ID], r.value.name, r.capabilities.original, r.value.sameAs) {
			v.shown = append(v.shown, r)
		}
	}
	v.selectIndex(0)
}

func (v *modelPreferenceView) selectIndex(index int) {
	v.selected = max(0, min(index, len(v.shown)-1))
	if len(v.shown) > 0 {
		v.rail.ScrollIntoView(v.selected)
	}
}

func (v *modelPreferenceView) search(c *ui.Context, split bool) {
	widgets.Row(c, 36).Gap(6).Children(func() {
		search := widgets.Flex(widgets.SearchField(c, "搜索模型", &v.query, i18n.F("搜索 %d 个模型", len(v.rows)))).Label(i18n.T("搜索模型"))
		if c.Shortcut(ui.Cmd, ui.KeyF) {
			search.Focus()
		}
		search.OnChange(v.filter)
		search.OnShortcut(0, ui.KeyUp, func() { v.selectIndex(v.selected - 1) })
		search.OnShortcut(0, ui.KeyDown, func() { v.selectIndex(v.selected + 1) })
		if v.query != "" {
			clear := func() { v.query = ""; v.filter(); search.Focus() }
			search.OnShortcut(0, ui.KeyEscape, clear)
			widgets.Quick(c, "close", "清除模型搜索", clear)
		}
		if !split {
			v.modifiedToggle(c)
		}
		if !split && len(v.shown) > 0 {
			widgets.Quick(c, "prev", "上一个模型", func() { v.selectIndex(v.selected - 1) }).Disabled(v.selected == 0)
			widgets.RawLabel(c, fmt.Sprintf("%d / %d", v.selected+1, len(v.shown)), 12, widgets.Body)
			widgets.Quick(c, "next", "下一个模型", func() { v.selectIndex(v.selected + 1) }).Disabled(v.selected+1 >= len(v.shown))
		}
	})
}

func (v *modelPreferenceView) modifiedToggle(c *ui.Context) {
	widgets.Segment(c, "已修改", "已修改", v.modified, func() {
		v.modified = !v.modified
		v.shown = nil
		v.filter()
	}).MaxWidth(110)
}

func (v *modelPreferenceView) originalName(r *preferenceRow) string {
	if name := v.info.catalogNames[r.model.ID]; name != "" {
		return name
	}
	if r.saved.name == "" && r.model.Name != "" {
		return r.model.Name
	}
	return r.model.ID
}

func (v *modelPreferenceView) modelList(c *ui.Context) {
	widgets.Row(c, 36).Gap(8).Children(func() {
		name := cmp.Or(v.info.Name, v.info.ID)
		widgets.RawTip(c, widgets.Flex(widgets.RawLabel(c, name, 14, widgets.Ink)).FontWeight(600).TruncateMiddle(), name)
		v.modifiedToggle(c)
	})
	v.search(c, true)
	ui.List(c.Key("model-preferences"), &v.rail, len(v.shown), func(i int) {
		r := v.shown[i]
		id := r.model.ID
		name := cmp.Or(strings.TrimSpace(r.value.name), v.originalName(r))
		button := widgets.Action(c.Key(id), i18n.T("模型设置")+" "+id, func() { v.selectIndex(i) }).Height(49).FillWidth().Gap(6).PaddingX(8)
		if i == v.selected {
			button.Background(widgets.SelectedFill)
		}
		widgets.RawTip(c, button, name+"\n"+id).Children(func() {
			if i == v.selected {
				widgets.SelectionMark(c, 49)
			}
			widgets.Flex(ui.Column(c)).Gap(2).Children(func() {
				widgets.RawLabel(c, name, 13, widgets.Ink).FontWeight(600).TruncateMiddle()
				if id != name {
					widgets.RawLabel(c, id, 12, widgets.Body).TruncateMiddle()
				}
			})
			if r.changed() {
				widgets.Label(c, "未保存", 11, widgets.Body).MaxWidthPercent(32)
			}
		})
	}).Grow(1).MinHeight(0).FillWidth().PaddingRight(widgets.ScrollGutter)
}

// Keep the last matching row while its field is being edited. Clearing a
// value can be the first keystroke of a replacement, even in modified mode.
func (v *modelPreferenceView) refreshModified(c *ui.Context) {
	if !v.modified || v.editing == nil || len(v.shown) == 0 || v.editing.changed() {
		return
	}
	current := v.shown[v.selected]
	if current == v.editing && v.details.FocusWithin(c) {
		return
	}
	index := v.selected
	v.shown = nil
	v.filter()
	if i := slices.Index(v.shown, current); i >= 0 {
		index = i
	}
	v.selectIndex(index)
}

func (v *modelPreferenceView) body(c *ui.Context) {
	if v.capabilities != nil {
		v.capabilities.editCapabilities(c, func() { v.capabilities = nil })
		return
	}
	v.refreshModified(c)
	v.editing = nil
	v.filter()
	w, h := c.Size()
	w = min(w, v.sheet.Width) - 52
	split := len(v.rows) > 1 && w >= 700
	height := max(196, h-184)
	if v.sheet.Issue != "" {
		height -= 68
	}
	ui.Row(c).FillWidth().Height(height).Shrink(0).AlignItems(ui.Stretch).Gap(16).Children(func() {
		if split {
			ui.Column(c).Width(min(248, w*.30)).Gap(8).Children(func() { v.modelList(c) })
			widgets.PaneDivider(c).MarginY(0)
		}
		gap := float32(6)
		if h < 520 {
			gap = 2
		}
		widgets.Flex(ui.Column(c)).Gap(gap).Children(func() {
			if !split && len(v.rows) > 1 {
				v.search(c, false)
			}
			if len(v.shown) == 0 {
				widgets.Empty(c, "没有匹配的模型")
				return
			}
			r := v.shown[v.selected]
			v.editing = r
			detail := c.Key(r.model.ID)
			v.header(detail, r)
			widgets.Rule(detail)
			widgets.ScrollPage(detail, "model-details-"+r.model.ID, func() {
				v.fields(detail, r)
				if v.editor != nil {
					v.options(detail, r)
				}
			}).Bind(&v.details)
		})
	})
}

func (v *modelPreferenceView) header(c *ui.Context, r *preferenceRow) {
	id := r.model.ID
	widgets.Row(c, 36).Gap(5).Children(func() {
		widgets.RawTip(c, widgets.Flex(widgets.RawLabel(c, id, 15, widgets.Ink)).FontWeight(650).TruncateMiddle(), id)
		if r.changed() {
			widgets.Label(c, "未保存", 12, widgets.Body).MaxWidthPercent(20)
		}
		if r.canEditCapabilities() {
			w, _ := c.Size()
			compact := w < 600 || widgets.LabelWidth(c, "补充模型能力") > 126
			identityAction(c, compact, "Advanced", "补充模型能力", func() {
				v.capabilities = r
			}).Label(i18n.T("补充模型能力") + " " + id).Disabled(v.info.away[id])
		}
		if v.editor != nil {
			e := *v.editor
			e.optionParent, e.optionRow = v.sheet, r
			widgets.Quick(c, "copy", "复制模型 ID", func() { e.CopyText(id) })
			widgets.Action(c, i18n.T("模型操作")+" "+id, nil).Size(28, 28).Children(func() { widgets.RawLabel(c, "•••", 11, widgets.Body) }).Disabled(v.sheet.Working || v.info.away[id]).PopoverMenuButton(func(menu *ui.Menu) { e.draftOptionsMenu(menu, r.model) })
		}
		widgets.Quick(c, "refresh", "撤销模型设置", func() {
			r.value = r.saved
			r.limits = [2]modelLimitInput{}
			if v.modified {
				v.shown = nil
			}
		}).Label(i18n.T("撤销模型设置") + " " + id).Disabled(!r.changed())
	})
}

// A preview uses the same naming mode as Magpie's default Agent list.
// Only the current model and a public provider name are needed.
func (v *modelPreferenceView) displayName(r *preferenceRow) string {
	id := r.model.ID
	alias := strings.Join(strings.Fields(r.value.name), " ")
	if v.previewID != id || v.previewAlias != alias {
		v.previewID, v.previewAlias = id, alias
		name := v.originalName(r)
		entry := provider.Entry{ID: id, Model: id, Name: name, Provider: &provider.Provider{ID: v.info.ID, Name: cmp.Or(v.info.Name, v.info.ID)}}
		if v.info.ID != "" {
			entry.ID = v.info.ID + "/" + id
		}
		if alias != "" {
			entry.Name, entry.Default = alias, name
		}
		v.preview = provider.Labels([]provider.Entry{entry})[0]
	}
	return v.preview
}

func preferencePair(c *ui.Context, left, right string, draw func(string)) {
	height, gap, margin := float32(58), float32(5), float32(7)
	if _, h := c.Size(); h < 520 {
		height, gap, margin = 50, 1, 1
	}
	widgets.Row(c, height).Gap(14).MarginTop(margin).Children(func() {
		for _, label := range []string{left, right} {
			widgets.Flex(ui.Column(c.Key(label))).Gap(gap).Children(func() {
				widgets.Label(c, label, 13, widgets.Body)
				draw(label)
			})
		}
	})
}

func (v *modelPreferenceView) fields(c *ui.Context, r *preferenceRow) {
	id := r.model.ID
	preferencePair(c, "模型别名", "名称预览", func(label string) {
		if label == "模型别名" {
			providerInput(c, label, "", &r.value.name).Placeholder(v.originalName(r)).Label(i18n.T(label) + " " + id).Height(31).FillWidth()
		} else {
			name := v.displayName(r)
			widgets.Row(c, 31).Children(func() {
				widgets.RawTip(c, widgets.Flex(widgets.RawLabel(c, name, 14, widgets.Ink)).TruncateMiddle().FontWeight(550), name)
			})
		}
	})
	preferencePair(c, "请求协议", "图片输入", func(label string) {
		current, opts := &r.value.api, v.protocols
		if label == "图片输入" {
			current, opts = &r.value.images, []widgets.NamedValue{{Name: "自动"}, {Name: "允许", Value: "on"}, {Name: "禁用", Value: "off"}}
		}
		title := widgets.Fallback(widgets.NameOf(opts, *current), *current)
		widgets.PickValue(c, label, "switch", title, *current, opts, func(next string) { *current = next }).Label(i18n.T(label) + " " + id).FillWidth().Disabled(len(opts) <= 1 && *current == "")
	})
	preferencePair(c, "上下文窗口", "最大输出", func(label string) {
		if label == "上下文窗口" {
			r.limits[0].field(c, label, id, &r.value.window, r.capabilities.window)
		} else {
			r.limits[1].field(c, label, id, &r.value.output, r.capabilities.output)
		}
	})
}

func (v *modelPreferenceView) options(c *ui.Context, r *preferenceRow) {
	e := *v.editor
	e.optionParent, e.optionRow = v.sheet, r
	id := r.model.ID
	disabled := e.busy || v.info.away[id]
	type option struct {
		title, value string
		open         func()
	}
	group := func(title string, opts []option) {
		widgets.Label(c, title, 14, widgets.Ink).FontWeight(650).MarginTop(17).MarginBottom(6)
		widgets.Rule(c)
		for pair := range slices.Chunk(opts, 2) {
			widgets.Row(c, 46).Gap(14).Children(func() {
				for _, o := range pair {
					name := i18n.T(o.title)
					btn := widgets.Flex(widgets.TextAction(c, name+" "+id, o.open)).Height(41).Gap(6).Disabled(disabled || o.open == nil)
					widgets.RawTip(c, btn, strings.TrimSpace(name+"\n"+o.value)).Children(func() {
						widgets.Flex(ui.Column(c)).Gap(1).Children(func() {
							widgets.RawLabel(c, name, 13, widgets.Ink)
							if o.value != "" {
								widgets.RawLabel(c, o.value, 12, widgets.Body).TruncateMiddle()
							}
						})
						widgets.Icon(c, "next", 14, widgets.Body)
					})
				}
				if len(pair) == 1 {
					widgets.Flex(ui.Box(c))
				}
			})
		}
	}
	on := func(value string) string {
		if value != "" {
			return i18n.T("已设置")
		}
		return i18n.T("默认")
	}
	effort := i18n.T("自动")
	if r.value.off {
		effort = i18n.T("禁用")
	} else if r.value.efforts != "" {
		levels := strings.Split(r.value.efforts, ",")
		for i, level := range levels {
			levels[i] = i18n.T(cmp.Or(effortNames[level], level))
		}
		effort = strings.Join(levels, " · ")
	}
	association := cmp.Or(r.value.sameAs, r.value.upstream, i18n.T("自动"))
	price := i18n.T("默认")
	if r.value.price != "" {
		price = i18n.T("已设置")
		var stated settings.ModelPrice
		if json.Unmarshal([]byte(r.value.price), &stated) == nil {
			if pr, issue := stated.Price(); issue == "" {
				price = associationPrice(pr.Input, pr.Output)
			}
		}
	}
	model := []option{
		{"推理等级", effort, func() { e.editDraftEffort(id, false) }},
		{"单模型价格", price, func() { e.editDraftPrice(id) }},
		{"按轮选择推理强度", cmp.Or(r.value.decider, i18n.T("跟随客户端")), func() { e.editDraftEffort(id, true) }},
		{"服务速度", i18n.T(widgets.NameOf(modelSpeeds, r.value.tier)), func() { e.draftOption(id, "服务速度", parameterEditor("服务速度")) }},
		{"模型关联", association, func() { e.editAssociation(id) }},
	}
	if e.creating == nil {
		mapping := option{title: "模型 ID 映射", value: cmp.Or(r.capabilities.original, id)}
		if !e.pending() && !v.sheet.Dirty() {
			mapping.open = func() { e.modelMapping(e.draft.base, r.model) }
		} else {
			mapping.value = i18n.T("请先保存或取消模型修改")
		}
		model = append(model, mapping)
	}
	group("协议与能力", model)
	request := []option{
		{"系统提示词", on(r.value.prompt), func() { e.draftOption(id, "系统提示词", parameterEditor("系统提示词")) }},
		{"模型代理", on(r.value.proxy), func() { e.editDraftProxy(id) }},
		{"模型备注", on(r.value.note), func() { e.draftOption(id, "模型备注", parameterEditor("模型备注")) }},
	}
	if v.info.login == "" {
		request = append(request, option{"模型请求头", on(r.value.headers), func() { e.draftOption(id, "模型请求头", parameterEditor("模型请求头")) }})
	}
	group("模型参数", request)
	widgets.Rule(c)
	widgets.Button(c, "重置单模型设置", false, func() { e.resetDraftOptions(id) }).MarginTop(12).Disabled(disabled)
}
