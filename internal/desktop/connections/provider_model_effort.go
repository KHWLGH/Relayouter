package connections

import (
	"context"
	"errors"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func effortUnavailable(p *provider.Provider, model string, cfg *settings.Settings) string {
	if cfg.ModelReasonless[p.ID+"/"+model] {
		return "当前模型已禁用推理。请先在「推理等级」中启用推理。"
	}
	if p.DecideOnly() || provider.MakesOnly(*p, model, nil) != "" || provider.ServesOnly(*p, model, false) != "" {
		return "按轮选择推理强度仅适用于对话模型。"
	}
	return ""
}

func (d *Manager) modelEffortBy(p ProviderInfo, m widgets.Item) {
	const title = "按轮选择推理强度"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		live, err := p.selectedModel(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		cfg, err := settings.RefChecked()
		if err != nil {
			return nil, err
		}
		ref := p.ID + "/" + m.ID
		before := cfg.ModelEffortDeciders[ref]
		blocked := effortUnavailable(live, m.ID, cfg)
		if blocked != "" && before == "" {
			return nil, errors.New(blocked)
		}
		options := []widgets.NamedValue{{Name: "跟随客户端"}}
		if blocked == "" {
			options = append(options, classifierChoices("")...)
		}
		names := make(map[string]string, len(options))
		for _, option := range options {
			names[option.Value] = option.Name
		}
		chosen := before
		validate := func() string {
			if chosen != "" && names[chosen] == "" {
				return "请更换决策模型，或恢复跟随客户端。"
			}
			return ""
		}
		return &core.Sheet{Title: title, Back: true, Saved: "已更新推理强度选择方式", Validate: validate, Dirty: func() bool { return chosen != before }, Body: func(c *ui.Context) {
			widgets.KeyValue(c, "当前模型", ref)
			widgets.Rule(c)
			providerHint(c, "客户端直接请求此模型并启用推理时，决策模型为每轮对话选择强度，回答仍由当前模型生成。通过路由组发起的请求沿用组内设置。")
			if blocked != "" {
				widgets.Paragraph(c, blocked)
			} else {
				widgets.Label(c, "决策模型或路由组", 14, widgets.Ink).FontWeight(600).MarginTop(14)
				widgets.PickValue(c, "推理决策模型", "model", widgets.Fallback(names[chosen], "原选择已不可用"), chosen, options, func(v string) { chosen = v }).FillWidth().MarginTop(6)
			}
			if chosen != "" {
				widgets.KeyValue(c, "当前选择", chosen)
				widgets.Paragraph(c, "对话内容会发送给所选模型或路由组，可能额外计费。决策失败时跟随客户端的推理设置。")
				widgets.Button(c, "恢复跟随客户端", false, func() { chosen = "" }).MarginTop(10)
			} else {
				providerHint(c, "跟随客户端时不发起额外的推理决策请求。")
			}
		}, Apply: func(ctx context.Context) (string, error) {
			if issue := validate(); issue != "" {
				return "", errors.New(issue)
			}
			current, err := p.selectedModel(ctx, m.ID)
			if err != nil {
				return "", err
			}
			now, err := settings.RefChecked()
			if err != nil {
				return "", err
			}
			if now.ModelEffortDeciders[ref] != before || effortUnavailable(current, m.ID, now) != blocked {
				return "", core.ErrChanged
			}
			if chosen != "" {
				found := false
				for _, option := range classifierChoices("") {
					if option.Value == chosen && option.Name == names[chosen] {
						found = true
						break
					}
				}
				if !found {
					return "", core.ErrChanged
				}
			}
			if err := ctx.Err(); err != nil {
				return "", err
			}
			return "", provider.SetModelEffortBy(ref, chosen)
		}}, ctx.Err()
	})
}
