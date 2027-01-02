// Package tray draws the compact controls used in the native tray flyout.
package tray

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/relayouter/internal/desktop/connections"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// Switcher is local to one flyout. It retains IDs, never an old catalog's
// write callbacks. A refresh while searching must rebind the selection.
type Switcher struct {
	all              bool
	agentID, fieldID string
	search, filter   string
	locale           string
	focus            bool
	cursor           int
	list             ui.ListState
	picker           connections.AgentPicker
	warning          *choiceWarning
	source           *connections.AgentCatalog
	visible          []int
	message          string
	until            time.Time
}

type choiceWarning struct {
	source *connections.AgentCatalog
	a      connections.AgentInfo
	field  widgets.Item
	choice agent.Option
	text   string
}

func (s *Switcher) Open() bool { return s.all || s.agentID != "" }

func (s *Switcher) AgentID() string { return s.agentID }

func (s *Switcher) All() {
	*s = Switcher{all: true, focus: true}
}

func (s *Switcher) Select(id, field string) {
	*s = Switcher{all: s.all, agentID: id, fieldID: field, focus: true}
	s.picker.Focus = true
}

func (s *Switcher) back() {
	if s.agentID != "" && s.all {
		s.All()
		return
	}
	*s = Switcher{}
}

func (s *Switcher) Result(id, field, text string, ok bool) {
	if ok && s.agentID == id && s.fieldID == field {
		s.back()
	}
	s.message, s.until = text, time.Now().Add(5*time.Second)
}

// A tier change does not select a model or dismiss the open picker.
func (s *Switcher) TierResult(id, field, text string) {
	if s.agentID == id && s.fieldID == field {
		s.message, s.until = text, time.Now().Add(5*time.Second)
	}
}

func (s *Switcher) status(c *ui.Context, fallback string) {
	text := fallback
	if left := time.Until(s.until); left > 0 {
		text = s.message
		c.After(left)
	}
	widgets.Tip(c, widgets.Flex(widgets.Label(c, text, 12, widgets.Body)), text)
}

func (s *Switcher) Home(c *ui.Context, catalog *connections.AgentCatalog, manage func()) {
	var ids []string
	if catalog != nil {
		ids = catalog.Quick
	}
	widgets.Row(c, 36).PaddingLeft(8).Gap(6).Children(func() {
		widgets.Icon(c, "model", 16, widgets.Ink)
		widgets.Heading(c, "切换模型")
		s.status(c, "")
		if len(ids) > 3 {
			widgets.Tip(c, widgets.TextAction(c, "全部 Agent", s.All).Height(30).Gap(4), "查找 Agent   Ctrl+K").Children(func() {
				widgets.Label(c, i18n.T("全部")+" "+widgets.Number(len(ids)), 13, widgets.Body)
				widgets.Icon(c, "next", 14, widgets.Body)
			})
		}
		widgets.Quick(c, "Agents", "管理 Agent", manage)
	})
	if len(ids) == 0 {
		label := "正在检测本机 Agent…"
		if catalog != nil {
			label = "前往 Agents 检查可用模型"
		}
		widgets.TextAction(c, label, manage).Height(32).FillWidth().Justify(ui.Start).Children(func() {
			widgets.Label(c, label, 13, widgets.Body)
		})
		return
	}
	ui.List(c.Key("tray-agents"), nil, min(3, len(ids)), func(i int) {
		s.row(c, catalog.Agents[ids[i]], false)
	}).Height(float32(min(3, len(ids))) * 33).FillWidth()
	ui.Box(c).Height(5)
}

func effortOf(a connections.AgentInfo) (widgets.Item, bool) {
	if f, ok := a.QuickField("effort"); ok {
		return f, true
	}
	return a.QuickField("reasoning_effort")
}

func current(a connections.AgentInfo, field widgets.Item) string {
	if field.ID == "effort" || strings.HasSuffix(field.ID, "_effort") {
		// Use the same localized captions as the Agent's effort slider.
		if label := widgets.NameOf(a.Choices[field.ID], field.Note); label != "" && label != field.Note {
			return i18n.T(label)
		}
	}
	for _, o := range a.Options[field.ID] {
		if o.Value == field.Note {
			return optionName(o, field.ID)
		}
	}
	return widgets.Fallback(field.Note, i18n.T("默认"))
}

func (s *Switcher) row(c *ui.Context, a connections.AgentInfo, highlighted bool) {
	field := a.Primary()
	title := current(a, field)
	effort, hasEffort := effortOf(a)
	effortWidth := float32(46)
	if i18n.Lang() != "zh" && i18n.Lang() != "zh-TW" {
		effortWidth = 68
	}
	widgets.Row(c, 33).Gap(4).PaddingRight(8).Children(func() {
		main := widgets.Flex(widgets.TextAction(c, "切换模型 "+a.ID, func() { s.Select(a.ID, field.ID) })).Height(30).Gap(6)
		detail := widgets.NameOf(a.Choices[field.ID], field.Note)
		if !strings.Contains(detail, title) {
			detail = strings.TrimSpace(title + "  " + detail)
		}
		widgets.RawTip(c, main.Label(i18n.T("切换模型")+" "+a.ID), widgets.MagpieCaption(a.Name)+"  "+i18n.T(field.Name)+"  "+detail)
		if highlighted {
			main.Background(widgets.Shade)
		}
		main.Children(func() {
			widgets.Brand(c, a.ID, a.Icon, 17)
			widgets.RawLabel(c, widgets.MagpieCaption(a.Name), 13, widgets.Ink).MarginLeft(1).MaxWidth(100).Shrink(0).FontWeight(600)
			widgets.Flex(widgets.RawLabel(c, title, 13, widgets.Body)).TruncateMiddle().TextAlign(ui.End)
			widgets.Icon(c, "switch", 14, widgets.Body)
		})
		if !hasEffort || effort.ID == field.ID {
			ui.Box(c).Width(effortWidth).Shrink(0)
			return
		}
		value := current(a, effort)
		label := i18n.T("推理强度") + " " + a.ID
		widgets.RawTip(c, widgets.Action(c, "推理强度 "+a.ID, func() { s.Select(a.ID, effort.ID) }).Label(label).Size(effortWidth, 24).Shrink(0).PaddingX(5).Background(widgets.Soft), i18n.T("推理强度")+" "+value).Children(func() {
			widgets.RawLabel(c, value, 12, widgets.Body)
		})
	})
}

func (s *Switcher) searchBox(c *ui.Context, hint string, submit func()) {
	widgets.Row(c, 44).Gap(7).Children(func() {
		ui.Icon(c, widgets.SearchIcon).Size(15, 15).TextColor(widgets.Body)
		field := widgets.Flex(widgets.SearchField(c, "tray-search", &s.search, hint)).Label(i18n.T(hint))
		if s.focus || c.Shortcut(ui.Cmd, ui.KeyF) {
			field.Focus()
			s.focus = false
		}
		field.OnSubmit(submit)
		if s.search != "" {
			widgets.Quick(c, "close", "清除搜索", func() { s.search = ""; s.focus = true }).KeepFocus()
		}
	})
}

func (s *Switcher) move(c *ui.Context, count int) {
	was := s.cursor
	if c.Shortcut(0, ui.KeyDown) {
		s.cursor++
	}
	if c.Shortcut(0, ui.KeyUp) {
		s.cursor--
	}
	s.cursor = max(0, min(count-1, s.cursor))
	if s.cursor != was {
		s.list.ScrollIntoView(s.cursor)
	}
}

func (s *Switcher) filterAgents(catalog *connections.AgentCatalog) {
	if s.source == catalog && s.filter == s.search && s.locale == i18n.Lang() {
		return
	}
	var selected string
	if s.source != nil && s.search == s.filter && s.cursor < len(s.visible) {
		selected = s.source.Quick[s.visible[s.cursor]]
	}
	s.source, s.filter, s.locale = catalog, s.search, i18n.Lang()
	s.visible, s.cursor = s.visible[:0], 0
	for i, id := range catalog.Quick {
		a := catalog.Agents[id]
		if widgets.Matches(s.search, id, a.Name, current(a, a.Primary())) {
			if id == selected {
				s.cursor = len(s.visible)
			}
			s.visible = append(s.visible, i)
		}
	}
	s.list.ScrollTo(s.cursor, ui.Start)
}

func (s *Switcher) directory(c *ui.Context, catalog *connections.AgentCatalog, manage func()) {
	widgets.Row(c, 40).Gap(6).Children(func() {
		widgets.Quick(c, "prev", "返回快速面板", s.back)
		widgets.Heading(c, "选择 Agent")
		ui.Spacer(c)
		widgets.IconButton(c, "Agents", "管理", false, manage)
	})
	widgets.Rule(c)
	s.filterAgents(catalog)
	at := func(i int) connections.AgentInfo { return catalog.Agents[catalog.Quick[s.visible[i]]] }
	s.move(c, len(s.visible))
	s.searchBox(c, "搜索 Agent 或当前模型", func() {
		s.filterAgents(catalog)
		if s.cursor < len(s.visible) {
			a := at(s.cursor)
			s.Select(a.ID, a.Primary().ID)
		}
	})
	if len(catalog.Quick) == 0 {
		widgets.Empty(c, "暂无可切换模型的 Agent")
	} else if len(s.visible) == 0 {
		widgets.Empty(c, "没有匹配的 Agent")
	} else {
		ui.List(c.Key("tray-directory"), &s.list, len(s.visible), func(i int) {
			s.row(c, at(i), i == s.cursor)
		}).PaddingRight(widgets.ScrollGutter).Height(float32(min(9, len(s.visible))) * 33).FillWidth()
	}
	widgets.Row(c, 34).Children(func() { s.status(c, "↑ ↓  选择     Enter  打开     Esc  返回") })
}

func (s *Switcher) fields(c *ui.Context, a connections.AgentInfo, field widgets.Item) {
	widgets.Row(c, 36).Gap(4).Children(func() {
		main := a.Primary()
		effort, _ := effortOf(a)
		tabs := []widgets.Item{main}
		if effort.ID != "" && effort.ID != main.ID {
			tabs = append(tabs, effort)
		}
		for _, f := range tabs {
			tab := widgets.TabControl(c, "字段 "+f.ID, f.Name, s.fieldID == f.ID, func() { s.Select(a.ID, f.ID) }).MaxWidth(118)
			if i18n.Lang() != "zh" {
				tab.Label(i18n.T(f.Name))
			}
		}
		other := field.ID != main.ID && field.ID != effort.ID
		if other {
			widgets.Tip(c, widgets.Flex(widgets.Label(c, field.Name, 13, widgets.Ink)), field.Name)
		} else {
			ui.Spacer(c)
		}
		if len(a.Options) > len(tabs) {
			widgets.MoreMenu(c, "其他模型字段", func(m *ui.Menu) {
				for _, f := range a.Fields {
					if f.ID != main.ID && f.ID != effort.ID && len(a.Options[f.ID]) > 0 && m.Item(i18n.T(f.Name)).Chosen() {
						s.Select(a.ID, f.ID)
					}
				}
			})
		}
	})
}

func optionName(o agent.Option, field string) string {
	title := widgets.Fallback(o.Label, widgets.Fallback(o.Value, "默认"))
	if o.Value == "" || field == "effort" || strings.HasSuffix(field, "_effort") {
		return i18n.T(title)
	}
	return title
}

func optionSource(o agent.Option) string {
	switch {
	case strings.HasPrefix(o.Ref, "group/"):
		return i18n.T("路由组")
	case o.Direct != "":
		return i18n.T("直连") + " " + o.Direct
	case o.Ref != "" || o.Via:
		return widgets.Fallback(o.Group, i18n.T("网关"))
	case o.Takes != "":
		return o.Takes
	}
	return o.Group
}

func (s *Switcher) filterOptions(catalog *connections.AgentCatalog, field widgets.Item, options []agent.Option) {
	if catalog == s.source && s.search == s.filter && s.locale == i18n.Lang() {
		return
	}
	// Rebind by value when a refresh reorders rows under an open picker.
	wanted := field.Note
	if s.source != nil && s.filter == s.search && s.cursor < len(s.visible) {
		old := s.source.Agents[s.agentID].Options[field.ID]
		wanted = old[s.visible[s.cursor]].Value
	}
	retain := s.source == nil || s.filter == s.search
	s.source, s.filter, s.locale = catalog, s.search, i18n.Lang()
	s.visible, s.cursor = s.visible[:0], 0
	for i, option := range options {
		if !widgets.Matches(s.filter, option.Value, optionName(option, field.ID), optionSource(option), option.Ref, option.Group) {
			continue
		}
		if retain && option.Value == wanted {
			s.cursor = len(s.visible)
		}
		s.visible = append(s.visible, i)
	}
	if len(s.visible) > 0 {
		s.list.ScrollTo(s.cursor, ui.Center)
	}
}

type SaveChoice func(connections.AgentInfo, widgets.Item, agent.Option)
type SaveTier func(connections.AgentInfo, widgets.Item, agent.Option, string)

func (s *Switcher) Navigate(c *ui.Context) {
	if s.Open() && c.Shortcut(0, ui.KeyEscape) {
		if s.warning != nil {
			s.warning, s.picker.Focus = nil, true
			return
		}
		if !s.picker.CancelTier() {
			s.back()
		}
	} else if c.Shortcut(ui.Cmd, ui.KeyK) {
		s.All()
	}
}

func (s *Switcher) View(c *ui.Context, catalog *connections.AgentCatalog, blocked string, save SaveChoice, manage func()) {
	s.ViewWithModels(c, catalog, blocked, save, manage, nil, func(string, string) { manage() }, nil)
}

func (s *Switcher) ViewWithModels(c *ui.Context, catalog *connections.AgentCatalog, blocked string, save SaveChoice, manage func(), page *stats.Page, help func(string, string), changeTier SaveTier) {
	a, ok := catalog.Agents[s.agentID]
	field, exists := a.QuickField(s.fieldID)
	if !ok || !exists || !slices.Contains(catalog.Quick, s.agentID) {
		if s.agentID != "" {
			s.All()
		}
		s.directory(c, catalog, manage)
		return
	}
	options := a.Options[field.ID]
	pick := func(i int) {
		if blocked != "" || i < 0 || i >= len(s.visible) || s.search != s.filter {
			return
		}
		option := options[s.visible[i]]
		if option.Value == field.Note {
			s.back()
			return
		}
		save(a, field, option)
	}
	widgets.Row(c, 40).Gap(7).Children(func() {
		widgets.Quick(c, "prev", "返回", s.back)
		title := widgets.MagpieCaption(a.Name)
		widgets.RawTip(c, widgets.Flex(widgets.RawLabel(c, title, 16, widgets.Ink)).FontWeight(700), title)
		state := "未接入"
		if a.Connected {
			state = "已接入"
		}
		widgets.Label(c, state, 12, widgets.Body)
		widgets.Quick(c, "Agents", "管理 Agent", manage)
	})
	widgets.Rule(c)
	s.fields(c, a, field)
	if a.ModelField(field) {
		if request := s.warning; request != nil {
			if request.source != catalog || request.a.ID != a.ID || request.field.ID != field.ID {
				s.warning, s.picker.Focus = nil, true
			} else {
				s.confirmChoice(c, request, blocked, save)
				return
			}
		}
		s.picker.BindAgent(catalog, a, field, false, page)
		choose := func(next connections.AgentInfo, option agent.Option) {
			if blocked != "" || s.agentID != a.ID || s.fieldID != field.ID {
				return
			}
			if option.Value == field.Note {
				s.back()
			} else if text := next.ChoiceWarning(field, option.Value); text != "" {
				s.warning = &choiceWarning{catalog, next, field, option, text}
			} else {
				save(next, field, option)
			}
		}
		var saveTier func(int, string)
		if changeTier != nil {
			saveTier = func(i int, tier string) {
				if blocked == "" && s.agentID == a.ID && s.fieldID == field.ID && i >= 0 && i < len(options) {
					changeTier(a, field, options[i], tier)
				}
			}
		}
		width, _ := c.Size()
		s.picker.View(c, widgets.ModelView{
			Name: field.Name, Current: field.Note, Blocked: blocked != "",
			Width: width - 32, Height: 40 + widgets.ModelRowHeight*float32(min(7, max(6, len(options)))),
			SearchName: "查找 Agent 模型", EscReturns: true,
			ManageList: s.picker.ModelListShortcut(help),
			SaveTier:   saveTier,
			Typed:      s.picker.TypedAction(a, field, choose),
			Choose: func(i int) {
				if next, opt, ok := s.picker.Choice(a, field, i); ok {
					choose(next, opt)
				}
			},
			Empty: func(c *ui.Context, query string) {
				s.picker.EmptyModelView(c, a, field, query, blocked != "", help, choose)
			},
		})
		s.visible = s.picker.Visible
		if !s.picker.ConfirmingTier() {
			s.footer(c, blocked, a, field)
		}
		return
	}
	if connections.TrayEffort(c, a, field, blocked != "", func(option agent.Option) { save(a, field, option) }) {
		s.visible = nil
		widgets.Row(c, 30).Children(func() { s.status(c, widgets.Fallback(blocked, i18n.T("方向键调整，Esc 返回"))) })
		return
	}
	s.filterOptions(catalog, field, options)
	s.move(c, len(s.visible))
	s.searchBox(c, i18n.F("在 %d 项中搜索名称、ID 或供应商", len(options)), func() {
		// MyGo can deliver the final input and Enter before the next view.
		s.filterOptions(catalog, field, options)
		pick(s.cursor)
	})
	if len(s.visible) == 0 {
		widgets.Empty(c, "没有匹配项")
	} else {
		ui.List(c.Key("tray-options-"+field.ID), &s.list, len(s.visible), func(i int) {
			option := options[s.visible[i]]
			title, source := optionName(option, field.ID), optionSource(option)
			description := option.Value
			if field.ID == "effort" || strings.HasSuffix(field.ID, "_effort") {
				source = i18n.T(source)
				description = i18n.T(description)
			}
			active := option.Value == field.Note
			tip := title + "  " + widgets.Fallback(option.Ref, description)
			if option.Note != "" {
				tip += "  " + option.Note
			}
			b := widgets.RawTip(c, widgets.Action(c, "使用 "+option.Value, func() { pick(i) }).Label(i18n.T("使用")+" "+description).FillWidth().Height(36).Gap(6).PaddingX(7).KeepFocus(), tip).Disabled(blocked != "")
			if i == s.cursor {
				b.Background(widgets.Shade)
			}
			b.Children(func() {
				if active {
					widgets.Icon(c, "ok", 15, widgets.Ink)
				} else {
					ui.Box(c).Size(15, 15)
				}
				widgets.Flex(widgets.RawLabel(c, title, 14, widgets.Ink))
				if source != "" {
					widgets.RawTip(c, widgets.RawLabel(c, source, 12, widgets.Body).MaxWidth(102), source)
				}
			})
		}).PaddingRight(widgets.ScrollGutter).Height(float32(min(8, len(options))) * 36).FillWidth()
	}
	s.footer(c, blocked, a, field)
}

func (s *Switcher) confirmChoice(c *ui.Context, request *choiceWarning, blocked string, save SaveChoice) {
	ui.Column(c.Key("tray-confirm-choice")).FillWidth().Padding(6).Gap(8).Children(func() {
		widgets.Heading(c, "确认切换模型")
		widgets.RawParagraph(c, request.text)
		widgets.Row(c, 38).Gap(6).Children(func() {
			ui.Spacer(c)
			widgets.Button(c, "取消", false, func() { s.warning, s.picker.Focus = nil, true })
			widgets.Button(c, "切换模型", true, func() {
				if blocked == "" && s.warning == request {
					s.warning = nil
					save(request.a, request.field, request.choice)
				}
			}).Disabled(blocked != "")
		})
	})
}

func (s *Switcher) footer(c *ui.Context, blocked string, a connections.AgentInfo, field widgets.Item) {
	widgets.Rule(c)
	widgets.Row(c, 36).Gap(5).Children(func() {
		hint := "↑ ↓  选择     Enter  应用     Esc  返回"
		if blocked != "" {
			hint = blocked
		} else if !a.Connected && field.ID == "model" {
			hint = "选择网关模型会自动接入此 Agent"
		}
		s.status(c, hint)
		widgets.Label(c, i18n.F("%d 项", len(s.visible)), 12, widgets.Body)
	})
}
