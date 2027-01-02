package connections

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (e *groupEditor) poolHint(c *ui.Context) {
	match := ruleFolders(e.options.match)
	if e.group.Routing == provider.Dynamic && len(e.refs()) == 0 && len(match) == 0 {
		providerHint(c, "未指定成员时，保存会自动匹配所有聊天模型（*）。添加成员或在「高级设置」限定范围。")
	} else if slices.Contains(match, "*") {
		widgets.SheetLink(c, "自动匹配所有聊天模型", "改为仅用指定成员", func() {
			e.options.match = strings.Join(slices.DeleteFunc(match, func(s string) bool { return s == "*" }), "\n")
		}).Disabled(len(e.refs()) == 0 || len(match) != 1)
		providerHint(c, "添加成员不会覆盖通配符。可在「高级设置」中修改匹配范围和排除项。")
	}
}

func (e *groupEditor) dynamicSettings(c *ui.Context) {
	g := &e.group
	// The catalog, the initial value for dirty checks and the edit draft
	// can share a pointer. Only change the draft on a user action.
	update := func(change func(*provider.DynamicConfig)) {
		v := g.Dynamic.Clone()
		if v == nil {
			v = &provider.DynamicConfig{}
		}
		change(v)
		if *v == (provider.DynamicConfig{}) {
			v = nil
		}
		g.Dynamic = v
	}
	widgets.FormSection(c, "动态路由", "Magpie 根据任务、额度和响应状况为每一轮选择模型与推理强度。手动条件规则将暂停。")
	widgets.ChoiceTabs(c, "动态路由目标", g.Dynamic.EffectiveGoal(), widgets.DynamicGoals, func(v string) {
		if v == provider.DynamicGoalBalanced {
			v = ""
		}
		update(func(d *provider.DynamicConfig) { d.Goal = v })
	})
	e.classification(c)
	widgets.FormSection(c, "主对话最低档位", "从快速、主力到旗舰，档位越高，符合条件的模型通常越少。")
	widgets.ChoiceTabs(c, "主对话最低档位", g.Dynamic.EffectiveFloor(), widgets.DynamicTiers, func(v string) {
		update(func(d *provider.DynamicConfig) { d.Floor = v })
	})
	widgets.SheetSwitch(c, "遇到重复错误或停滞时自动升档", g.Dynamic.Escalates(), false, func(on bool) {
		update(func(d *provider.DynamicConfig) { d.NoEscalate = !on })
	})
	widgets.SheetSwitch(c, "将标题、压缩等辅助请求分流", g.Dynamic.Offloads(), false, func(on bool) {
		update(func(d *provider.DynamicConfig) { d.NoOffload = !on })
	})
}

func (e *groupEditor) classification(c *ui.Context) {
	g := &e.group
	widgets.FormSection(c, "分类模型", "分类时会将消息内容发给所选模型，可能产生费用。首选模型无法回答时，按顺序尝试后备模型。")
	widgets.Row(c, 38).Gap(8).Children(func() {
		title := widgets.Fallback(widgets.NameOf(e.classifiers, g.Classifier), "选择决策模型、聊天模型或路由组")
		widgets.Flex(widgets.PickModel(c, "分类模型", "model", title, g.Classifier, e.classifiers, func(id string) { g.Classifier = id })).Disabled(len(e.classifiers) == 0)
		if e.suggested != "" && e.suggested != g.Classifier {
			widgets.Tip(c, widgets.Button(c, "使用推荐", false, func() { g.Classifier = e.suggested }), "Magpie 推荐 "+e.suggested)
		}
		if g.Classifier != "" {
			widgets.Quick(c, "close", "清除分类模型", func() { g.Classifier = "" })
		}
	})
	if len(e.classifiers) == 0 && g.Classifier == "" {
		providerHint(c, "暂无可选模型，请先在供应商中启用决策模型或聊天模型。")
	}
	if g.Classifier != "" {
		orderedFallbacks(c, "后备分类模型", g.Classifier, &g.ClassifierMore, e.classifiers)
		if !needsClassifier(*g) && !e.rawRules {
			providerHint(c, "没有意图规则且未启用按轮推理时，保存将移除分类模型。")
		}
	}
	providerHint(c, "默认只告知图片数量。开启后，支持图片的聊天分类模型还会收到首张图片的缩略图。")
	widgets.SheetSwitch(c, "向分类模型发送首张缩略图", g.ClassifyImage, false, func(on bool) { g.ClassifyImage = on })
}

func (e *groupEditor) intentSettings(c *ui.Context) {
	v := &e.options
	widgets.Input(c, "意图置信度下限（决策模型）", "0 至 1，留空使用 0.4", &v.confidence)
	widgets.FormSection(c, "意图分类说明", "用自己的说明替换默认提示，帮助聊天分类模型区分规则中的意图。留空使用默认说明。")
	widgets.Area(c, "意图分类说明", &v.prompt, 88)
	providerHint(c, fmt.Sprintf("%d / %d 个字符", utf8.RuneCountInString(strings.TrimSpace(v.prompt)), provider.MaxClassifyPrompt))
}
