package connections

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/modelchoices"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

// The same model selection as Magpie's groups/draft handler. Resolve it
// before asking for consent, and again immediately before sending anything.
type draftTarget struct {
	picked, model string
	redactNew     bool
}

func groupDraftTarget() (draftTarget, error) {
	s, err := settings.LoadChecked()
	if err != nil {
		return draftTarget{}, err
	}
	defer provider.Hold()()
	target := draftTarget{picked: s.GroupDraft, model: s.GroupDraft, redactNew: s.RedactNewGroups}
	if _, _, found := provider.Resolve(target.picked); target.picked == "" || !found {
		target.model, err = modelchoices.AutoTextModel(s)
	}
	return target, err
}

type groupDraftReply struct {
	provider.Draft
	Model, Picked string
	Missing       bool
}

func (d *Manager) openGroupDraft(cat *ProviderCatalog, id string) {
	title := "智能新建路由组"
	if id != "" {
		title = "智能编辑路由组"
	}
	if d.Running == nil || d.Running.Server == nil {
		d.Host.PromptSheet(&core.Sheet{Title: title, Body: func(c *ui.Context) {
			widgets.Paragraph(c, "智能草拟需要运行中的内置网关。也可以返回路由组页面手动设置。")
			widgets.Button(c, "前往网关", false, func() {
				d.Host.PromptSheet(nil)
				d.Host.Visit("Gateway", "")
			})
		}})
		return
	}
	server := d.Running.Server
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		target, err := groupDraftTarget()
		if err != nil {
			return nil, err
		}
		if target.model == "" {
			return &core.Sheet{Title: title, Body: func(c *ui.Context) {
				widgets.Paragraph(c, "没有可用的草拟模型。请启用供应商，并在「设置 → 模型与路由」中选择「路由组草拟模型」。")
				if h, ok := d.Host.(interface{ FindSetting(string, string) }); ok {
					widgets.Button(c, "选择草拟模型", false, func() {
						d.Host.PromptSheet(nil)
						h.FindSetting("模型与路由", "路由组草拟模型")
					})
				}
			}}, nil
		}
		return d.groupDraftSheet(cat, id, title, target, server, magpieapi.Local), ctx.Err()
	})
}

func (d *Manager) groupDraftSheet(cat *ProviderCatalog, id, title string, target draftTarget, server *gateway.Server, client magpieapi.Client) *core.Sheet {
	var text string
	var result groupDraftReply
	var review *core.Sheet
	var stop atomic.Pointer[context.CancelFunc]
	before := cat.Stored[id]
	return &core.Sheet{Title: title, Submit: "生成草稿", Dirty: func() bool { return strings.TrimSpace(text) != "" }, Body: func(c *ui.Context) {
		if id != "" {
			widgets.KeyValue(c, "编辑对象", cmp.Or(before.Name, id))
		}
		widgets.KeyValue(c, "草拟模型", target.model)
		if target.picked != "" && target.picked != target.model {
			providerHint(c, target.picked+" 已不可用，将自动改用上方模型。")
		}
		info := "生成时会发送需求、可用模型及其价格与能力、供应商名称、路由组和客户端列表、时区。"
		if id != "" {
			info += "另会发送本组名称、成员、权重和路由规则，规则中可能有目录路径。"
		}
		providerHint(c, info+fmt.Sprintf("最多请求 %d 次，可能产生费用。复核并保存后才会生效。", provider.DraftTries))
		widgets.Area(c, "路由需求", &text, 112)
		providerHint(c, "例如，日常请求优先使用成本较低的模型，带图片时优先使用支持图片输入的成员。")
	}, Progress: func(c *ui.Context) {
		widgets.Paragraph(c, "正在通过 "+target.model+" 生成并校验路由组草稿…")
		if cancel := stop.Load(); cancel != nil {
			widgets.Button(c, "取消生成", false, *cancel)
		} else {
			c.After(100 * time.Millisecond)
		}
	}, Apply: func(ctx context.Context) (string, error) {
		ask := provider.DraftAsk{Text: strings.TrimSpace(text), Lang: i18n.Lang(), Zone: provider.LocalZone()}
		if ask.Text == "" {
			return "", errors.New("请描述使用场景、成员偏好或需要修改的规则")
		}
		if id != "" {
			groups, err := provider.StoredGroups()
			if err != nil {
				return "", err
			}
			if before.ID != id || !reflect.DeepEqual(groupByID(groups, id), before) {
				return "", core.ErrChanged
			}
			current := groupEditSeed(before, cat.Groups[id])
			ask.Before = &current
		}
		current, err := groupDraftTarget()
		if err != nil {
			return "", err
		}
		if current != target {
			return "", core.ErrChanged
		}
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		stop.Store(&cancel)
		defer stop.Store(nil)
		result = groupDraftReply{}
		err = client.ModelJob(ctx, server, "groups/draft", ask, &result)
		if ctx.Err() != nil {
			return "", errors.New("已取消生成。需求已保留，路由组未更改。")
		}
		if err != nil {
			return "", fmt.Errorf("未能生成草稿，可调整需求或手动设置。%w", err)
		}
		if result.Group.ID == "" || id != "" && result.Group.ID != id {
			return "", errors.New("草稿的路由组 ID 无效，请重新生成")
		}
		review = d.groupForm(cat, id, target.redactNew, &result, nil)
		return "", ctx.Err()
	}, Next: func() *core.Sheet {
		return review
	}}
}

// Only the fields in Magpie's DraftAnswer are model-controlled. Retain
// existing privacy settings, account constraints, affinity, notes and state.
func (r *groupDraftReply) proposal(base provider.Group) provider.Group {
	g := r.Group
	base.ID, base.Name, base.Members = g.ID, g.Name, g.Members
	base.Routing, base.Weights, base.WeightTenths = g.Routing, g.Weights, g.WeightTenths
	base.Rules, base.Classifier = g.Rules, g.Classifier
	if !slices.Contains(g.Members, base.Pick) {
		base.Pick = ""
	}
	return base
}

func (r *groupDraftReply) review(c *ui.Context, before provider.Group) {
	widgets.KeyValue(c, "草拟模型", r.Model)
	if r.Missing {
		providerHint(c, r.Picked+" 已失效，此次使用自动选择的模型。")
	}
	if r.Summary != "" {
		providerHint(c, r.Summary)
	}
	for _, unmet := range r.Unmet {
		providerHint(c, "尚未满足的需求为「"+unmet+"」")
	}
	if before.ID != "" {
		providerHint(c, fmt.Sprintf("成员 %d → %d，规则 %d → %d。保存后将更新这个路由组。", len(before.Members), len(r.Group.Members), len(before.Rules), len(r.Group.Rules)))
	} else {
		providerHint(c, "草稿尚未保存。可以调整下方配置，或返回修改需求。")
	}
	for _, ref := range r.Group.Members {
		if role := r.Roles[ref]; role != "" {
			widgets.Row(c, 34).Gap(12).Children(func() {
				widgets.Tip(c, widgets.Flex(widgets.Label(c, ref, 13, widgets.Ink)).TruncateMiddle(), ref)
				widgets.Tip(c, widgets.Label(c, role, 13, widgets.Body).MaxWidthPercent(48), role)
			})
		}
	}
	for _, rule := range r.Group.Rules {
		providerHint(c, ruleSummary(rule)+" → "+strings.Join(rule.Uses(), "、"))
	}
	widgets.Rule(c)
}
