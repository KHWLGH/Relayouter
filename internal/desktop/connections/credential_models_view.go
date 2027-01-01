package connections

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type credentialScope struct {
	data               credentialModels
	initial, selection map[string]bool
	mode, query        string
	filtered           []int
	focus, confirmed   bool
	changes, unserved  int
	affected           string
	rows               ui.ListState
}

func (m credentialModel) status() string {
	if m.protected != "" {
		return widgets.MagpieCaption(m.protected) + " 在用"
	}
	if m.last {
		return "仅此凭据"
	}
	return m.Note
}

func (l *credentialScope) filter() {
	l.filtered = l.filtered[:0]
	for i, m := range l.data.rows {
		if widgets.Matches(l.query, m.ID, m.Name, m.Note, m.status()) {
			l.filtered = append(l.filtered, i)
		}
	}
	l.rows.ScrollTo(0, ui.Start)
}

func (l *credentialScope) choose(m credentialModel, on bool) {
	if m.protected != "" || m.separate && !l.initial[m.ID] || l.selection[m.ID] == on {
		return
	}
	if l.initial[m.ID] == on {
		l.changes--
	} else {
		l.changes++
	}
	if m.last {
		l.confirmed = false
		l.affected = ""
		if on {
			l.unserved--
		} else {
			l.unserved++
		}
	}
	if on {
		l.selection[m.ID] = true
	} else {
		delete(l.selection, m.ID)
	}
}

// Recompute only after an affected pick changes, not for every frame
// or each individual row in a bulk edit.
func (l *credentialScope) impact() string {
	if l.affected == "" {
		var names []string
		for _, m := range l.data.rows {
			if m.last && !l.selection[m.ID] {
				names = append(names, m.ID)
				if len(names) == 3 {
					break
				}
			}
		}
		l.affected = strings.Join(names, "、")
		if len(names) < l.unserved {
			l.affected += "等"
		}
		l.affected += "没有其它启用的账号或密钥可接收请求。"
	}
	return l.affected
}

// Keep the user's original order, including entries outside the catalog.
func (l *credentialScope) ids() []string {
	if l.mode == "" {
		return nil
	}
	var out []string
	for _, id := range l.data.scope {
		if l.selection[id] {
			out = append(out, id)
		}
	}
	for _, m := range l.data.rows {
		if l.selection[m.ID] && !l.initial[m.ID] {
			out = append(out, m.ID)
		}
	}
	return out
}

func (data credentialModels) scopeSheet(t keyTarget, name string, save saveCredentialModels) *core.Sheet {
	l := credentialScope{data: data, initial: modelIDSet(data.scope), selection: modelIDSet(data.scope)}
	for _, m := range data.rows {
		if m.protected != "" {
			l.selection[m.ID] = true
		}
		if m.last && !l.selection[m.ID] {
			l.unserved++
		}
	}
	if len(data.scope) > 0 {
		l.mode = "pick"
	}
	initial := l.mode
	l.filter()
	dirty := func() bool { return l.mode != initial || l.mode == "pick" && l.changes != 0 }
	validate := func() string {
		if l.mode == "pick" {
			if len(l.selection) == 0 {
				return "请至少选择一个模型，或切换到「全部模型」"
			}
			if l.unserved > 0 && !l.confirmed && dirty() {
				return "请确认排除模型的影响"
			}
		}
		return ""
	}
	return &core.Sheet{Title: "模型范围", Width: 566, Back: true, Saved: "已更新模型范围", Dirty: dirty, Validate: validate, Body: func(c *ui.Context) {
		t.heading(c, name)
		widgets.ChoiceTabs(c, "使用范围", l.mode, []widgets.NamedValue{{Name: "全部模型"}, {Value: "pick", Name: "自选模型"}}, func(mode string) { l.mode = mode })
		if l.mode == "" {
			providerHint(c, "跟随供应商已启用的模型。其它账号或密钥独有的额外模型仍由相应账号或密钥提供。")
			if t.account == nil {
				if len(data.scope) > 0 || data.all {
					providerHint(c, "这把密钥将保持全部模型，重新拉取列表时不会自动缩小范围。")
				} else {
					providerHint(c, "当前使用默认范围。分别拉取密钥列表后，Magpie 可根据密钥实际提供的模型调整范围。")
				}
			}
			widgets.KeyValue(c, "供应商已启用", fmt.Sprintf("%d 个模型", len(data.offered)))
		} else {
			providerHint(c, "本次未选的模型会交给其它账号或密钥。以后新增的模型若没有其它账号或密钥接收，Magpie 仍可尝试此处。")
			if data.known {
				providerHint(c, "「选中可用」按上次读取的独立列表勾选，不会取消已有选择。")
			}
		}
		if len(data.extra) > 0 {
			providerHint(c, fmt.Sprintf("另有 %d 个额外模型独立生效，请在「额外模型」中调整。", len(data.extra)))
		}
		if l.mode != "" {
			l.view(c)
		}
	}, Apply: func(ctx context.Context) (string, error) {
		if issue := validate(); issue != "" {
			return "", errors.New(issue)
		}
		if !dirty() {
			return "", nil
		}
		return save(ctx, l.ids())
	}}
}

func (l *credentialScope) view(c *ui.Context) {
	widgets.Row(c, 46).Gap(5).Children(func() {
		search := widgets.Flex(widgets.SearchField(c, "搜索范围模型", &l.query, "搜索名称、ID 或状态")).Label(i18n.T("搜索范围模型"))
		search.OnChange(l.filter)
		if l.focus || c.Shortcut(ui.Cmd, ui.KeyF) {
			l.focus = false
			search.Focus()
		}
		if l.query != "" {
			clear := func() { l.query = ""; l.filter(); l.focus = true }
			search.OnShortcut(0, ui.KeyEscape, clear)
			widgets.Quick(c, "close", "清除范围搜索", clear)
		}
	})
	widgets.Row(c, 36).Gap(5).Children(func() {
		widgets.Flex(widgets.Label(c, fmt.Sprintf("已选 %d", len(l.selection)), 13, widgets.Ink)).FontWeight(600)
		button := "全选结果"
		if l.data.known {
			button = "选中可用"
		}
		widgets.Button(c, button, false, func() {
			for _, i := range l.filtered {
				m := l.data.rows[i]
				if m.available {
					l.choose(m, true)
				}
			}
		}).Disabled(len(l.filtered) == 0)
		widgets.Button(c, "取消选中", false, func() {
			for _, i := range l.filtered {
				l.choose(l.data.rows[i], false)
			}
		}).Disabled(len(l.filtered) == 0 || len(l.selection) == 0)
	})
	if l.unserved > 0 {
		widgets.Tip(c, ui.Text(c, i18n.T(l.impact())).FillWidth().FontSize(13).TextColor(widgets.Body).LineHeight(1.4).MarginTop(6).MaxLines(2), l.impact())
		label := fmt.Sprintf("确认仍排除这 %d 个模型", l.unserved)
		ui.Checkbox(c.Key("确认范围"), &l.confirmed, i18n.T(label)).Label(i18n.T("确认范围变更")).FillWidth().Height(38)
	}
	widgets.Rule(c)
	if len(l.filtered) == 0 {
		text := "没有匹配的模型"
		if l.query == "" {
			text = "请先在供应商中启用模型"
		}
		widgets.Empty(c, text)
		return
	}
	_, h := c.Size()
	ui.List(c.Key("范围列表"), &l.rows, len(l.filtered), func(i int) {
		m := l.data.rows[l.filtered[i]]
		locked := m.protected != "" || m.separate && !l.initial[m.ID]
		note := m.status()
		widgets.Row(c.Key(m.ID), 50).Gap(5).Children(func() {
			on := l.selection[m.ID]
			ui.Checkbox(c.Key("勾选"), &on, "").Label(i18n.T("勾选范围") + " " + m.ID).Disabled(locked).OnChange(func() { l.choose(m, on) })
			widgets.Tip(c, widgets.Flex(widgets.TextAction(c, "切换范围 "+m.ID, func() { l.choose(m, !on) })).Height(48).Gap(5).Disabled(locked), m.ID+"\n"+note).Children(func() {
				widgets.Flex(ui.Column(c)).Gap(2).Children(func() {
					widgets.RawLabel(c, m.Name, 14, widgets.Ink).FontWeight(600).TruncateMiddle()
					if m.ID != m.Name {
						widgets.RawLabel(c, m.ID, 12, widgets.Body).TruncateMiddle()
					}
				})
				widgets.Label(c, note, 13, widgets.Body).MaxWidthPercent(38).TruncateMiddle()
			})
		})
		widgets.Rule(c)
	}).PaddingRight(widgets.ScrollGutter).FillWidth().Height(min(float32(len(l.filtered))*51, max(132, h-450)))
}

func extraIDs(raw string) []string {
	return strings.FieldsFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || r == ',' || r == '，' })
}

func (data credentialModels) extraSheet(t keyTarget, name string, save saveCredentialModels) *core.Sheet {
	removed := map[string]bool{}
	var raw, issue string
	var draft []string
	added, dropped := 0, 0
	refresh := func() {
		draft = nil
		issue = ""
		added, dropped = 0, 0
		seen := make(map[string]bool)
		for _, id := range data.extra {
			if !removed[id] {
				draft = append(draft, id)
				seen[id] = true
			}
		}
		for _, id := range extraIDs(raw) {
			if removed[id] {
				issue = "同一个模型同时添加和移除，请撤销其中一项"
				continue
			}
			if id == "*" || strings.IndexFunc(id, unicode.IsControl) >= 0 {
				issue = "请输入具体模型 ID，不能使用通配符或控制字符"
				continue
			}
			if !seen[id] {
				draft = append(draft, id)
				seen[id] = true
			}
		}
		for _, id := range data.extra {
			if !seen[id] {
				dropped++
			}
		}
		added = len(draft) - len(data.extra) + dropped
	}
	refresh()
	dirty := func() bool { return issue != "" || !slices.Equal(draft, data.extra) }
	return &core.Sheet{Title: "额外模型", Back: true, Saved: "已更新额外模型", Dirty: dirty, Validate: func() string { return issue }, Body: func(c *ui.Context) {
		t.heading(c, name)
		providerHint(c, "适用于供应商列表之外、此账号或密钥实际可用的模型。额外模型独立于自选范围，只有添加它的凭据能接收请求。供应商已列出的模型仍可由其它凭据提供。")
		if data.disabled {
			providerHint(c, "供应商已停用全部模型。重新启用供应商的模型后，额外模型才可使用。")
		}
		widgets.Label(c, "添加模型 ID", 14, widgets.Ink).FontWeight(600).MarginTop(14)
		ui.TextArea(c.Key("额外模型输入"), &raw).Label(i18n.T("添加额外模型")).Placeholder(i18n.T("每行一个，或用逗号分隔")).OnChange(refresh).FillWidth().Height(94).Padding(8).Border(1, widgets.Line).Radius(5).MarginTop(6)
		providerHint(c, fmt.Sprintf("保存后共 %d 个模型，新增 %d 个，移除 %d 个。重复 ID 会自动合并。", len(draft), added, dropped))
		if dropped > 0 {
			providerHint(c, "移除最后一份额外配置后，供应商未列出的模型可能不再可用。")
		}
		if len(data.extra) == 0 {
			return
		}
		widgets.SectionLabel(c, "已添加")
		for _, id := range data.extra {
			widgets.Row(c.Key(id), 40).Gap(6).Children(func() {
				widgets.Tip(c, widgets.Flex(widgets.Label(c, id, 14, widgets.Ink)).TruncateMiddle(), id)
				if user := data.protectedExtra[id]; user != "" {
					widgets.Label(c, widgets.MagpieCaption(user)+" 在用", 13, widgets.Body).MaxWidthPercent(42).TruncateMiddle()
				} else if removed[id] {
					widgets.Label(c, "待移除", 13, widgets.Body)
					widgets.Quick(c, "refresh", "恢复额外模型 "+id, func() { delete(removed, id); refresh() })
				} else {
					widgets.Quick(c, "close", "移除额外模型 "+id, func() { removed[id] = true; refresh() })
				}
			})
			widgets.Rule(c)
		}
	}, Apply: func(ctx context.Context) (string, error) {
		if issue != "" {
			return "", errors.New(issue)
		}
		if !dirty() {
			return "", nil
		}
		return save(ctx, draft)
	}}
}
