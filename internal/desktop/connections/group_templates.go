package connections

import (
	"context"
	"errors"
	"reflect"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type routeTemplate struct{ title, description string }

var routeTemplates = map[string]routeTemplate{
	provider.TemplateSmart:   {"按难度分配", "由分类模型区分难度，简单任务和压缩优先用低价模型。"},
	provider.TemplateThrifty: {"低价模型优先", "先用低价模型，需要高强度推理或调用失败时再切换。"},
	provider.TemplateSteady:  {"跨供应商备用", "按顺序尝试来自不同供应商的模型。"},
	provider.TemplatePlan:    {"套餐优先", "优先消耗已购买的套餐额度，再尝试按量付费的模型。"},
	provider.TemplateFast:    {"响应速度优先", "从不同供应商中优先选择近期响应较快的模型。"},
	provider.TemplateEven:    {"同一模型轮询", "在提供同一款模型的来源间轮换。"},
	provider.TemplateDynamic: {"动态路由", "自动匹配所有聊天模型，每轮按任务选择模型和推理强度。"},
}

func templateUnavailable(t provider.Template) string {
	switch t.Need {
	case provider.NeedProvider:
		return "请先在供应商中启用聊天模型"
	case provider.NeedProviders:
		return "需要至少两家可用供应商"
	case provider.NeedCheap:
		return "还需要一个成本较低的模型"
	case provider.NeedPlan:
		return "需要订阅或 Token 套餐"
	}
	if t.Why != "" || len(t.Group.Members) == 0 && len(t.Group.Match) == 0 {
		return "当前模型无法组成此模板"
	}
	return ""
}

// A template can pick new models since the last write. Start the editor
// with the current picks but keep the exact disk value for conflict checks.
// Pattern matches remain implicit, including the whole dynamic pool.
func groupEditSeed(stored, live provider.Group) provider.Group {
	if stored.Template == "" || live.ID != stored.ID {
		return stored
	}
	if len(live.Matched) > 0 {
		implicit := make(map[string]bool, len(live.Matched))
		for _, ref := range live.Matched {
			implicit[ref] = true
		}
		live.Members = slices.DeleteFunc(slices.Clone(live.Members), func(m string) bool { return implicit[m] })
		live.Matched = nil
	}
	return live
}

func (d *Manager) OpenGroupTemplates() {
	d.Host.Prepare("从模板新建", func(ctx context.Context) (*core.Sheet, error) {
		defer provider.Hold()()
		templates := provider.Templates()
		return &core.Sheet{Title: "从模板新建", Back: true, Body: func(c *ui.Context) {
			providerHint(c, "Magpie 根据本机可用的模型生成方案。选择模板后可复核成员和规则，确认前不会保存或调用模型。")
			for _, t := range templates {
				item := routeTemplates[t.Kind]
				missing := templateUnavailable(t)
				widgets.Action(c, "预览模板 "+item.title, func() {
					d.Host.PromptSheet(d.reviewTemplate(t))
				}).FillWidth().MinHeight(64).Padding(9, 6).Shrink(0).Gap(10).AlignItems(ui.Center).Disabled(missing != "").Children(func() {
					widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
						widgets.Label(c, item.title, 14, widgets.Ink).FontWeight(600)
						ui.Text(c, i18n.T(widgets.Fallback(missing, item.description))).FillWidth().FontSize(13).TextColor(widgets.Body).LineHeight(1.45)
					})
					if missing == "" {
						widgets.Icon(c, "next", 15, widgets.Body)
					}
				})
				widgets.Rule(c)
			}
		}}, ctx.Err()
	})
}

func (d *Manager) reviewTemplate(t provider.Template) *core.Sheet {
	g := t.Group
	item := routeTemplates[t.Kind]
	return &core.Sheet{Title: "复核路由模板", Back: true, Submit: "创建路由组", Body: func(c *ui.Context) {
		widgets.DetailHeader(c, "路由组", item.title, g.ID, widgets.RouteLabel(g.Routing))
		providerHint(c, item.description)
		if g.Classifier != "" {
			widgets.FormSection(c, "分类模型", "使用此组时，消息内容会发送给分类模型，可能产生额外费用。")
			widgets.KeyValue(c, "分类模型", g.Classifier)
		}
		if g.Routing == provider.Dynamic {
			widgets.KeyValue(c, "匹配范围", "所有聊天模型（*）")
		}
		for _, m := range g.Members {
			widgets.KeyValue(c, "成员", m)
		}
		for _, r := range g.Rules {
			providerHint(c, ruleSummary(r)+" → "+r.Use)
		}
		widgets.SheetLink(c, "预览草稿路由", "本地试算", func() { d.previewGroup(g, "", false) })
		widgets.FormSection(c, "创建后跟随模板", "可用模型变化时，Magpie 会重新选择成员。手动调整成员、规则、策略或分类模型后停止跟随。重名时自动编号，保留已有组。")
	}, Apply: func(ctx context.Context) (string, error) {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		current, err := provider.MakeTemplate(t.Kind)
		if err != nil || !reflect.DeepEqual(current.Group, g) {
			return "", errors.New("可用模型已变化，请重新打开模板列表确认成员")
		}
		added, err := provider.AddTemplate(t.Kind, item.title)
		return added.ID, err
	}, Success: func(id string) {
		d.GroupMenu = core.Collection{Selected: id}
		d.SavedNotice("已从模板创建路由组")
	}}
}
