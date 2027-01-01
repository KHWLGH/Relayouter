package history

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/labels"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

type labelTarget struct {
	Agent string   `json:"agent"`
	ID    string   `json:"id"`
	Keys  []string `json:"keys,omitempty"`
}

func LabelTargets(list []sessions.Session) []labelTarget {
	targets := make([]labelTarget, 0, len(list))
	for _, s := range list {
		targets = append(targets, labelTarget{Agent: s.Agent, ID: s.ID, Keys: sessions.GatewayKeys(s)[1:]})
	}
	return targets
}

type sessionLabelPlan struct {
	view     labels.View
	count    map[string]int
	names    []string
	spelling map[string]string
	total    int
}

// A conversation can appear under several agent IDs. Match Magpie's
// sessions/labels route and count a label once per selected conversation.
func readLabelPlan(ctx context.Context, list []sessions.Session) (*sessionLabelPlan, error) {
	v, err := labels.Read()
	if err != nil {
		return nil, err
	}
	p := &sessionLabelPlan{view: v, total: len(list), count: map[string]int{}, spelling: map[string]string{}}
	for _, label := range v.Counts() {
		p.names = append(p.names, label.Name)
		p.count[label.Name] = 0
		key := strings.ToLower(label.Name)
		if was := p.spelling[key]; was == "" || label.Name < was {
			p.spelling[key] = label.Name
		}
	}
	for j := range list {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, name := range sessionLabelNames(v, &list[j]) {
			p.count[name]++
		}
	}
	slices.SortStableFunc(p.names, func(a, b string) int { return cmp.Compare(p.count[b], p.count[a]) })
	return p, nil
}

func (p *sessionLabelPlan) name(input string) string {
	tag := labels.Name(input)
	if _, exact := p.count[tag]; !exact {
		return widgets.Fallback(p.spelling[strings.ToLower(tag)], tag)
	}
	return tag
}

func (p *sessionLabelPlan) covered(name string) string {
	switch n := p.count[name]; n {
	case 0:
		return "未添加"
	case p.total:
		if p.total == 1 {
			return "已添加"
		}
		return "全部已有"
	default:
		return fmt.Sprintf("%d / %d 已有", n, p.total)
	}
}

func (p *sessionLabelPlan) issue(tag string, on bool) string {
	if utf8.RuneCountInString(strings.Join(strings.Fields(tag), " ")) > labels.MaxName {
		return fmt.Sprintf("标签最多 %d 个字符", labels.MaxName)
	}
	name := p.name(tag)
	switch {
	case name == "":
		if !on {
			return "请选择要移除的标签"
		}
		return "请输入或选择标签"
	case on && p.count[name] == p.total:
		return "所选会话已有此标签"
	case !on && p.count[name] == 0:
		return "所选会话没有此标签"
	}
	return ""
}

func (p *sessionLabelPlan) edit(c *ui.Context, d *Browser, tag *string, on *bool) {
	widgets.Row(c, 47).Gap(6).Children(func() {
		widgets.Segment(c, "批量添加", "添加", *on, func() { *on = true })
		widgets.Segment(c, "批量移除", "移除", !*on, func() { *on = false })
	})
	widgets.Input(c, "标签", "输入名称或从下方选择", tag).Label(i18n.T("输入会话标签"))
	if p.issue(*tag, *on) == "" {
		name := p.name(*tag)
		msg := i18n.F("将从 %d 个会话移除「%s」", p.count[name], name)
		if *on {
			msg = i18n.F("将为 %d 个会话添加「%s」", p.total-p.count[name], name)
		}
		ui.Text(c, i18n.T(msg)).FillWidth().FontSize(13).TextColor(widgets.Body).MarginTop(8)
	}
	if len(p.names) == 0 {
		widgets.FormSection(c, "还没有标签", "输入新名称即可创建标签。之后可按标签筛选会话和用量。")
		return
	}
	widgets.FormSection(c, "已有标签", "右侧显示当前所选会话使用此标签的情况。")
	if len(p.names) > 6 {
		widgets.Row(c, 40).Children(func() {
			d.Picker.Field(c, "标签", *tag, "查找全部标签", false, func() []widgets.Item {
				opts := make([]widgets.Item, 0, len(p.names))
				for _, name := range p.names {
					opts = append(opts, widgets.Item{ID: name, Name: name, Note: p.covered(name)})
				}
				return opts
			}, func(id string) { *tag = id })
		})
	}
	for _, name := range p.names[:min(6, len(p.names))] {
		widgets.SheetLink(c.Key(name), name, p.covered(name), func() { *tag = name }).Label(i18n.T("选择标签") + " " + name)
	}
}

func (d *Browser) EditLabels(list []sessions.Session, tag string) {
	d.editLabels(list, tag, nil)
}

func (d *Browser) editLabels(list []sessions.Session, tag string, changed func([]string)) {
	if len(list) == 0 {
		return
	}
	form := &sessionLabelEditor{list: list, changed: changed}
	d.Host.PromptSheet(form.sheet(d, tag))
}

type sessionLabelEditor struct {
	list    []sessions.Session
	changed func([]string)
	plan    core.Dataset[sessionLabelPlan]
}

func (edit *sessionLabelEditor) sheet(d *Browser, tag string) *core.Sheet {
	list, changed, plan := edit.list, edit.changed, &edit.plan
	on := tag == ""
	fixed := !on && len(list) == 1
	name, title, verb := widgets.SessionName(list[0]), "编辑会话标签", "应用"
	if fixed {
		title, verb = "移除会话标签", "移除"
	} else if len(list) > 1 {
		name, title = fmt.Sprintf("已选 %d 个会话", len(list)), "批量编辑标签"
	}
	load := func() {
		core.LoadData(d.Runtime, plan, true, func(ctx context.Context) (*sessionLabelPlan, error) { return readLabelPlan(ctx, list) })
	}
	var names []string
	s := &core.Sheet{Title: title, Submit: verb, Transient: true, Back: changed != nil, Resume: changed != nil, Opened: load, Dismiss: func() { core.DiscardData(plan) }}
	s.Body = func(c *ui.Context) {
		widgets.DetailHeader(c, "tag", name, "仅修改会话标签，保留原始记录", "")
		if s.Issue != "" {
			widgets.LinkRow(c, "重新读取标签", "保留当前输入", func() {
				s.Issue = ""
				load()
			})
		}
		core.ShowData(load, c, plan, func(c *ui.Context, p *sessionLabelPlan) {
			if fixed {
				widgets.FormSection(c, "将从此会话移除标签", tag)
				return
			}
			p.edit(c, d, &tag, &on)
		})
	}
	s.Validate = func() string {
		if plan.Issue != "" {
			return "请重新读取标签"
		}
		if plan.Data == nil || plan.Busy {
			return "正在读取标签…"
		}
		return plan.Data.issue(tag, on)
	}
	s.Apply = func(ctx context.Context) (string, error) {
		now, err := readLabelPlan(ctx, list)
		if err != nil {
			return "", err
		}
		if before := plan.Data; before != nil && before.view.Stamp() != now.view.Stamp() {
			oldName, newName := before.name(tag), now.name(tag)
			for j := range list {
				had := slices.Contains(sessionLabelNames(before.view, &list[j]), oldName)
				has := slices.Contains(sessionLabelNames(now.view, &list[j]), newName)
				if had != has {
					return "", core.ErrChanged
				}
			}
		}
		if issue := now.issue(tag, on); issue != "" {
			return "", errors.New(issue)
		}
		payload := map[string]any{"sessions": LabelTargets(list), "label": now.name(tag), "on": on}
		var result struct {
			Label  string
			Labels []labels.Count
		}
		if err := magpieapi.Local.Call(ctx, "sessions/labels", nil, payload, &result); err != nil {
			return "", err
		}
		if changed != nil {
			names = slices.Clone(sessionLabelNames(now.view, &list[0]))
			if on {
				names = append(names, result.Label)
				slices.Sort(names)
			} else {
				names = slices.DeleteFunc(names, func(v string) bool { return v == result.Label })
			}
		}
		for _, v := range result.Labels {
			if v.Name == result.Label {
				return "", nil
			}
		}
		return result.Label, nil
	}
	s.Success = func(gone string) {
		if gone != "" && d.ActivityFilter.Label == gone {
			d.ActivityFilter.Label = ""
		}
		if gone != "" && d.sessionLabel == gone {
			d.sessionLabel = ""
		}
		if changed != nil {
			changed(names)
		}
		d.Books.Stale, d.Activity.Stale = true, true
		d.BookSelection = nil
		if d.Section == "Sessions" {
			d.LoadConversations(true)
		} else if d.Tab == "会话" {
			d.LoadActivity(true)
		}
		d.SavedNotice("会话标签已更新")
	}
	return s
}
