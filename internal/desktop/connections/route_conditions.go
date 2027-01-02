package connections

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// All draft lists are copy-on-write. The loaded catalog and the original
// snapshot used for conflict checks may share the backing slices.
func toggleRef(ids []string, id string) []string {
	if i := slices.Index(ids, id); i >= 0 {
		out := slices.Delete(slices.Clone(ids), i, i+1)
		if len(out) == 0 {
			return nil
		}
		return out
	}
	return append(slices.Clone(ids), id)
}

// Show the user's own order, including references removed from the
// parent draft. They must remain removable without switching to JSON.
func orderedFallbacks(c *ui.Context, title, primary string, more *[]string, choices []widgets.NamedValue) {
	available := make(map[string]bool, len(choices))
	selected := map[string]bool{primary: true}
	for _, ref := range *more {
		selected[ref] = true
	}
	var options []widgets.NamedValue
	for _, item := range choices {
		available[item.Value] = true
		if !selected[item.Value] {
			options = append(options, item)
		}
	}
	widgets.Row(c, 48).Gap(12).Children(func() {
		widgets.Heading(c, title)
		widgets.Flex(widgets.PickModels(c, "添加"+title, "plus", "按顺序尝试，点击添加", options, func(ids []string) {
			*more = append(slices.Clone(*more), ids...)
		})).Disabled(len(options) == 0)
	})
	previous, number := -1, 0
	for i, ref := range *more {
		if ref == primary {
			continue
		}
		up := previous
		previous = i
		number++
		widgets.Row(c.Key(ref), 38).Gap(6).Children(func() {
			widgets.Label(c, fmt.Sprint(number), 13, widgets.Body)
			widgets.Tip(c, widgets.Flex(widgets.Label(c, ref, 14, widgets.Ink)), ref)
			if !available[ref] {
				widgets.Label(c, "不在当前列表中", 13, widgets.Body)
			}
			widgets.Button(c, "上移", false, func() {
				next := slices.Clone(*more)
				next[up], next[i] = next[i], next[up]
				*more = next
			}).Label(i18n.T("上移" + title + " " + ref)).Disabled(up < 0)
			widgets.Quick(c, "close", "移除"+title+" "+ref, func() { *more = toggleRef(*more, ref) })
		})
	}
}

func (f *ruleDraft) weekdays(c *ui.Context) {
	widgets.Row(c, 42).Gap(4).MarginTop(8).Children(func() {
		days := f.window.Days
		widgets.Segment(c, "每天", "每天", len(days) == 0 || len(days) == 7, func() { f.window.Days = nil })
		for i, label := range []string{"一", "二", "三", "四", "五", "六", "日"} {
			id := provider.Weekdays[(i+1)%7]
			on := slices.Contains(days, id)
			widgets.Flex(widgets.Segment(c, "星期"+label, label, on, func() {
				f.window.Days = toggleRef(days, id)
			}))
		}
	})
	providerHint(c, "按开始时间所在的星期计算。结束时间早于开始时间时，时段延续至次日。")
}

var conditionNames = map[string]string{
	"tokens": "Token 数", "effort": "推理强度", "agent": "Agent", "subagent": "子代理请求", "refused": "此前被拒绝",
	"message": "消息文本", "system": "系统提示", "last": "末条用户消息",
	"gte": "≥", "gt": ">", "lt": "<", "lte": "≤", "is": "是", "not": "不是", "contains": "包含", "excludes": "不包含", "starts": "开头是", "matches": "正则匹配",
}

func conditionItems(keys []string) []widgets.NamedValue {
	items := widgets.Values(keys)
	for i, item := range items {
		items[i].Name = widgets.Fallback(conditionNames[item.Value], item.Value)
	}
	return items
}

func (f *ruleDraft) conditions(c *ui.Context) {
	r := &f.rule
	widgets.Row(c, 44).MarginTop(6).Children(func() {
		widgets.Heading(c, "附加条件")
		ui.Spacer(c)
		widgets.IconButton(c, "plus", "添加条件", false, func() {
			item := provider.Cond{Field: "agent", Op: "not"}
			if !r.Pause {
				item = provider.Cond{Field: "message", Op: "contains"}
			}
			r.Where = append(slices.Clone(r.Where), item)
		})
	})
	fields := provider.CondFields
	if r.Pause {
		fields = []string{"agent"}
	}
	for i, v := range r.Where {
		num := fmt.Sprint(i + 1)
		update := func(next provider.Cond) {
			r.Where = slices.Clone(r.Where)
			r.Where[i] = next
		}
		widgets.Row(c.Key(i), 44).Gap(6).Children(func() {
			widgets.SelectValue(c, "条件字段 "+num, v.Field, conditionItems(fields), func(id string) {
				if id != v.Field {
					update(provider.Cond{Field: id, Op: provider.CondOps[id][0]})
				}
			}).Width(128)
			widgets.SelectValue(c, "比较方式 "+num, v.Op, conditionItems(provider.CondOps[v.Field]), func(id string) {
				v.Op = id
				update(v)
			}).Width(105)
			switch v.Field {
			case "subagent", "refused":
				ui.Spacer(c)
			case "effort":
				values := effortLevels[2:]
				if v.Op == "is" || v.Op == "not" {
					values = append([]widgets.NamedValue{{Value: "off", Name: "关闭"}}, effortLevels[1:]...)
				}
				widgets.Flex(widgets.SelectValue(c, "条件值 "+num, v.Value, values, func(id string) { v.Value = id; update(v) }))
			default:
				hint := "匹配内容"
				if v.Field == "tokens" {
					hint = "例如 20k"
				} else if v.Field == "agent" {
					hint = "例如 codex"
				}
				val := v.Value
				widgets.Flex(providerInput(c.Key(v.Field), "条件值 "+num, hint, &val)).OnChange(func() { v.Value = val; update(v) })
			}
			widgets.Quick(c, "close", "移除条件 "+num, func() { r.Where = slices.Delete(slices.Clone(r.Where), i, i+1) })
		})
	}
}
