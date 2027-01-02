package connections

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type groupEditor struct {
	cat                  *ProviderCatalog
	initial, group       provider.Group
	weights              map[string]*string
	rawMembers           bool
	memberText           string
	showRules, rawRules  bool
	ruleText, ruleSource string
	parsedText           string
	parsedRules          []provider.Rule
	parseErr             error
	advancedOpen         bool
	options, original    groupOptions
	classifiers          []widgets.NamedValue
	suggested            string
}

func newGroupEditor(g provider.Group, cat *ProviderCatalog) *groupEditor {
	opts := groupOptionsFor(g)
	return &groupEditor{initial: g, group: g, cat: cat, weights: map[string]*string{},
		rawMembers: len(g.Members) == 0 && len(g.Match) == 0, options: opts, original: opts}
}

func (e *groupEditor) refs() []string {
	if e.rawMembers {
		return ruleFolders(e.memberText)
	}
	return e.group.Members
}

func (e *groupEditor) setMembers(ids []string) {
	// Batch paste can contain duplicates. Switching to the list keeps
	// the first occurrence in place, like Magpie's group normalizer.
	e.group.Members = distinctRefs(ids)
	e.rawMembers = false
}

func distinctRefs(ids []string) []string {
	seen := make(map[string]bool, len(ids))
	var refs []string
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			refs = append(refs, id)
		}
	}
	return refs
}

// Keep validation, the visual editor and the save path on the same parse
// of the draft. Never decode a large pasted array on every paint.
func (e *groupEditor) rulesValue() ([]provider.Rule, error) {
	if !e.rawRules || e.ruleText == e.ruleSource {
		return e.group.Rules, nil
	}
	if e.parsedText != e.ruleText || e.parsedText == "" {
		e.parsedText = e.ruleText
		e.parsedRules, e.parseErr = parseRuleJSON(e.ruleText)
	}
	return e.parsedRules, e.parseErr
}

func (e *groupEditor) dirty() bool {
	if e.rawRules && e.ruleText != e.ruleSource || e.options != e.original ||
		!slices.Equal(e.refs(), e.initial.Members) || !reflect.DeepEqual(e.initial, e.group) {
		return true
	}
	for ref, w := range e.weights {
		if *w != fmt.Sprint(e.initial.MemberWeight(ref)) {
			return true
		}
	}
	return false
}

func (e *groupEditor) validate() string {
	id := strings.ToLower(strings.TrimSpace(e.group.ID))
	if id == "" {
		id = provider.GroupSlug(e.group.Name)
	}
	if id == "" || id != provider.GroupSlug(id) {
		return "请填写路由组 ID，可用英文字母、数字、点和短横线"
	}
	if e.initial.ID == "" {
		if g, ok := e.cat.Stored[id]; ok && !g.Hidden {
			return "此路由组 ID 已使用，请换一个 ID"
		}
	}
	seen := map[string]bool{}
	refs := e.refs()
	if len(refs) == 0 && strings.TrimSpace(e.options.match) == "" && e.group.Routing != provider.Dynamic {
		return "请添加成员，或在高级设置中填写匹配模式"
	}
	for i, ref := range refs {
		if seen[ref] {
			return fmt.Sprintf("第 %d 个成员重复，请修改成员列表", i+1)
		}
		if ref == provider.GroupPrefix+id {
			return "路由组不能将自己设为成员"
		}
		seen[ref] = true
		if w := e.weights[ref]; w != nil {
			if _, err := provider.ParseWeight(*w); err != nil {
				return i18n.F("请检查第 %d 个成员的权重（%g 至 %d）", i+1, provider.MinWeight, provider.MaxKeyWeight)
			}
		}
	}
	g := e.group
	rules, err := e.rulesValue()
	if err != nil {
		return err.Error()
	}
	g.Rules = rules
	if len(rules) > 0 && strings.TrimSpace(e.options.match) == "" && g.Routing != provider.Dynamic {
		for i, r := range rules {
			for _, ref := range r.Uses() {
				if !seen[ref] && slices.Contains(e.initial.Members, ref) {
					return fmt.Sprintf("第 %d 条规则仍引用已移出的成员，请在「条件路由」中调整", i+1)
				}
			}
		}
	}
	if needsClassifier(g) && g.Classifier == "" {
		if g.Routing == provider.Dynamic {
			return "请为动态路由选择分类模型"
		}
		return "请在「条件路由」中选择分类模型"
	}
	if g.ClassifiesWith(provider.GroupPrefix + id) {
		return "分类模型及后备分类模型不能使用路由组自身"
	}
	return e.options.validate()
}

func (e *groupEditor) proposal() (provider.Group, error) {
	if hint := e.validate(); hint != "" {
		return provider.Group{}, errors.New(hint)
	}
	g := e.group
	g.Members = e.refs()
	g.SetClassifiers(g.Classifiers())
	g.Rules, _ = e.rulesValue()
	for _, ref := range g.Members {
		if w := e.weights[ref]; w != nil && *w != fmt.Sprint(g.MemberWeight(ref)) {
			value, err := provider.ParseWeight(*w)
			if err != nil {
				return g, err
			}
			g.SetMemberWeight(ref, value)
		}
	}
	e.options.apply(&g)
	return g, nil
}

func (e *groupEditor) members(c *ui.Context, labelWidth float32, editEfforts func()) {
	g, refs := &e.group, e.refs()
	widgets.Row(c, 30).MarginTop(10).Gap(12).Children(func() {
		widgets.Label(c, "添加成员", 14, widgets.Body).Width(labelWidth)
		widgets.Flex(memberPicker(c, e.cat, g.ID, e.targets(), func(added []string) {
			e.setMembers(append(slices.Clone(refs), added...))
		}))
	})
	widgets.Row(c, 33).MarginTop(4).Children(func() {
		widgets.Heading(c, fmt.Sprintf("成员顺序  %d", len(refs)))
		ui.Spacer(c)
		if len(refs) > 0 {
			widgets.Tip(c, widgets.TextAction(c, "成员推理强度", editEfforts).Height(28), e.effortLabel()).Children(func() {
				widgets.Label(c, "推理强度", 13, widgets.Ink)
			})
		}
		label := "批量输入"
		if e.rawMembers {
			label = "返回列表"
		}
		widgets.TextAction(c, label, func() {
			if e.rawMembers {
				e.setMembers(refs)
			} else {
				e.memberText = strings.Join(refs, "\n")
				e.rawMembers = true
			}
		}).Height(28).Children(func() { widgets.Label(c, label, 13, widgets.Body) })
	})
	if e.rawMembers {
		ui.TextArea(c.Key("members"), &e.memberText).Label(i18n.T("按优先级排列成员（每行一个模型或路由组 ID）")).
			Placeholder(i18n.T("每行一个模型或路由组 ID，例如 group/work")).FillWidth().Height(76).Padding(9).Border(1, widgets.Line).Background(widgets.Soft).Radius(5).FontSize(14)
	} else {
		widgets.Rule(c)
		groupRows(c, "搜索草稿成员", len(refs), func(i int) string { return refs[i] }, func(i int) {
			ref := refs[i]
			widgets.Row(c.Key(ref), 38).Gap(5).Children(func() {
				widgets.Label(c, fmt.Sprintf("%02d", i+1), 12, widgets.Body).Font(widgets.Tokens.Font.Mo)
				pid, _, _ := strings.Cut(ref, "/")
				if strings.HasPrefix(ref, provider.GroupPrefix) {
					widgets.Icon(c, "路由组", 17, widgets.Body)
				} else {
					widgets.Brand(c, pid, e.cat.Sources[pid].Icon, 18)
				}
				widgets.Tip(c, widgets.Flex(widgets.Label(c, ref, 14, widgets.Ink)), ref)
				if g.Routing == provider.Weighted {
					if e.weights[ref] == nil {
						v := fmt.Sprint(g.MemberWeight(ref))
						e.weights[ref] = &v
					}
					widgets.Label(c, "权重", 12, widgets.Body)
					providerInput(c, "权重 "+ref, "1", e.weights[ref]).Width(64).Height(29)
				}
				if g.Routing != provider.Manual {
					on := !g.IsOff(ref)
					widgets.Tip(c, widgets.Switch(c.Key("active"), &on).Label(i18n.T("启用成员")+" "+ref), widgets.SwitchText(on)+"成员").
						OnChange(func() { g.Off = toggleRef(g.Off, ref) })
				}
				for _, step := range []int{-1, 1} {
					name, arrow := "上移", "↑"
					if step == 1 {
						name, arrow = "下移", "↓"
					}
					j := i + step
					disabled := j < 0 || j >= len(refs)
					widgets.Tip(c, widgets.Action(c, name+"成员 "+ref, func() {
						next := slices.Clone(refs)
						next[i], next[j] = next[j], next[i]
						e.setMembers(next)
					}), name).Size(25, 28).Disabled(disabled).Children(func() {
						tone := widgets.Ink
						if disabled {
							tone = widgets.Dim
						}
						widgets.Label(c, arrow, 15, tone)
					})
				}
				widgets.Quick(c, "close", "移出草稿 "+ref, func() { e.setMembers(slices.Delete(slices.Clone(refs), i, i+1)) })
			})
			widgets.Rule(c)
		})
	}
	if g.Routing == provider.Manual {
		opts := append([]widgets.NamedValue{{Value: "", Name: "首个成员"}}, widgets.Values(e.targets())...)
		widgets.Row(c, 38).Gap(8).Children(func() {
			widgets.Label(c, "指定成员", 13, widgets.Body)
			widgets.Flex(widgets.PickModel(c, "指定成员", "model", widgets.NameOf(opts, g.Pick), g.Pick, opts, func(id string) { g.Pick = id }))
		})
	}
}

// Pattern matches participate in rules but must never be serialized as
// explicit picks just because the editor was opened.
func (e *groupEditor) targets() []string {
	out := slices.Clone(e.refs())
	if e.options.match == e.original.match {
		out = append(out, e.cat.Groups[e.group.ID].Matched...)
	}
	return distinctRefs(out)
}

func needsClassifier(g provider.Group) bool {
	return g.Routing == provider.Dynamic || g.Effort == provider.EffortAuto ||
		slices.ContainsFunc(g.Rules, func(r provider.Rule) bool { return r.Intent != "" })
}

func (e *groupEditor) rules(c *ui.Context, d *Manager) {
	g := &e.group
	toggle := fmt.Sprintf("编辑条件规则 %d 条", len(g.Rules))
	widgets.SheetAction(c, toggle, func() { e.showRules = !e.showRules }, func() {
		widgets.Label(c, "条件路由", 14, widgets.Ink).FontWeight(600)
		ui.Spacer(c)
		text := fmt.Sprintf("%d 条规则", len(g.Rules))
		if e.rawRules {
			text = "正在编辑 JSON"
		}
		widgets.Label(c, text, 13, widgets.Body)
		widgets.Icon(c, "next", 15, widgets.Body)
	}).MarginTop(10)
	widgets.Rule(c)
	if !e.showRules {
		return
	}
	if g.Routing == provider.Manual || g.Routing == provider.Dynamic {
		providerHint(c, "此策略会保留手动编写的规则，切换到其他策略后才会使用。")
	}
	widgets.Row(c, 44).Gap(8).Children(func() {
		widgets.Heading(c, "Magpie 路由规则")
		ui.Spacer(c)
		if e.rawRules {
			_, err := e.rulesValue()
			widgets.Button(c, "还原 JSON", false, func() { e.ruleText = e.ruleSource }).Disabled(e.ruleText == e.ruleSource)
			widgets.Button(c, "返回列表", false, func() {
				if rules, err := e.rulesValue(); err == nil {
					g.Rules = rules
					e.rawRules = false
				}
			}).Disabled(err != nil)
			return
		}
		widgets.Button(c, "编辑 JSON", false, func() {
			raw, _ := json.MarshalIndent(g.Rules, "", "  ")
			if len(g.Rules) == 0 {
				raw = []byte("[]")
			}
			e.ruleText, e.ruleSource, e.rawRules = string(raw), string(raw), true
		})
		widgets.IconButton(c, "plus", "添加规则", false, func() {
			d.Host.PromptSheet(ruleSheet(*g, e.targets(), len(g.Rules), func(next []provider.Rule) { g.Rules = next }))
		}).Disabled(len(e.refs()) == 0 && (e.options.match != e.original.match || len(e.cat.Groups[g.ID].Matched) == 0))
	})
	if e.rawRules {
		widgets.Area(c, "Magpie 路由规则（JSON 数组）", &e.ruleText, 168)
		providerHint(c, "请用 [] 清空规则。返回列表后可继续逐条编辑。")
	} else {
		if len(g.Rules) == 0 {
			providerHint(c, "按顺序匹配条件。规则和成员将在保存路由组后一起生效。")
		}
		ruleRows(c, g.Rules, false, func(i int) {
			d.Host.PromptSheet(ruleSheet(*g, e.targets(), i, func(next []provider.Rule) { g.Rules = next }))
		}, func(next []provider.Rule, _ string) { g.Rules = next })
	}
	if g.Routing != provider.Dynamic {
		widgets.SheetSwitch(c, "由分类模型按轮选择推理强度", g.Effort == provider.EffortAuto, false, func(on bool) {
			g.Effort = ""
			if on {
				g.Effort = provider.EffortAuto
			}
		})
		if needsClassifier(*g) || g.Classifier != "" || e.rawRules {
			e.classification(c)
			if e.rawRules || slices.ContainsFunc(g.Rules, func(r provider.Rule) bool { return r.Intent != "" }) {
				e.intentSettings(c)
			}
		}
	}
}

// Rule implements UnmarshalJSON, so DisallowUnknownFields alone would
// silently discard misspelled conditions. Validate the wire shape first,
// including Magpie's nested representation for a metered pause.
func parseRuleJSON(raw string) ([]provider.Rule, error) {
	type fields provider.Rule
	type after struct {
		provider.PauseAfter
		Time                           *provider.TimeWindow
		Agents, Folders, ExceptFolders []string
		Where                          []provider.Cond
	}
	var shape []struct {
		fields
		After *after `json:"after"`
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	var rules []provider.Rule
	if dec.Decode(&shape) != nil || shape == nil || json.Unmarshal([]byte(raw), &rules) != nil {
		return nil, errors.New("请检查规则数组和字段名，清空规则请填写 []")
	}
	for i, r := range rules {
		if r.Use == "" || len(r.Conditions()) == 0 {
			return nil, fmt.Errorf("第 %d 条规则缺少成员或条件", i+1)
		}
	}
	if len(rules) == 0 {
		return nil, nil
	}
	return rules, nil
}
