package connections

import (
	"context"
	"errors"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

// Ask Magpie which region follows this provider. The comparison takes
// mirrored endpoints and shared paths into account, just as SetKeyPlan does.
func keyPlanChoices(p *provider.Provider, current string) []widgets.NamedValue {
	choices := []widgets.NamedValue{{Name: "跟随供应商"}}
	preset := provider.Preset(p.Preset)
	if preset != nil && preset.KeyPlans && len(preset.Regions) > 1 {
		one := *p
		if one.Key == "" && len(one.Keys) != 0 {
			one.Key = one.Keys[0].Key
		}
		one.Keys = nil
		for _, r := range preset.Regions {
			one.KeyPlan = r.ID
			if !one.PlansMixed() {
				choices[0].Name = "跟随供应商 " + r.Name
				continue
			}
			choices = append(choices, widgets.NamedValue{Value: r.ID, Name: r.Name})
		}
	}
	// A discontinued plan or an explicit copy of the current region still
	// exists on disk. Only an explicit choice should clear it.
	if !slices.ContainsFunc(choices, func(v widgets.NamedValue) bool { return v.Value == current }) {
		choices = append(choices, widgets.NamedValue{Value: current, Name: "保留原有套餐（当前跟随供应商）"})
	}
	return choices
}

func (t keyTarget) planSetting(choices []widgets.NamedValue, client magpieapi.Client) keySetting {
	plan := t.key.Plan
	name := t.keyName()
	s := &core.Sheet{Title: "套餐与地区", Submit: "保存套餐"}
	s.Dirty = func() bool { return plan != t.key.Plan }
	s.Dismiss = func() { plan = t.key.Plan }
	s.Body = func(c *ui.Context) {
		t.heading(c, name)
		widgets.Rule(c)
		widgets.NamedChoice(c, "此密钥使用的套餐或地区", &plan, choices)
		providerHint(c, "套餐决定这把密钥的接口和模型。选“跟随供应商”可恢复默认设置。")
		if !t.info.off {
			providerHint(c, "更改套餐后，Magpie 可能会向供应商重新拉取模型列表。")
		}
	}
	s.Apply = func(ctx context.Context) (string, error) {
		return t.savePlan(ctx, client, plan)
	}
	return keySetting{summary: widgets.NameOf(choices, plan), sheet: s}
}

func (t keyTarget) savePlan(ctx context.Context, client magpieapi.Client, plan string) (string, error) {
	keySettingsMu.Lock()
	defer keySettingsMu.Unlock()
	live, err := t.current(ctx)
	if err != nil {
		return "", err
	}
	if plan == t.key.Plan {
		return "已保留原有套餐", nil
	}
	choices := keyPlanChoices(live, t.key.Plan)
	if !slices.ContainsFunc(choices, func(v widgets.NamedValue) bool { return v.Value == plan }) {
		return "", errors.New("请选择此供应商支持的套餐或地区")
	}
	next := live.WithKey(provider.KeyAccount{Plan: plan, Protocol: t.key.Protocol})
	if plan != "" && t.key.Protocol != "" && next.Chat == "" && next.Anthropic == "" && next.Responses == "" && next.Gemini == "" {
		return "", errors.New("所选套餐缺少此密钥指定的协议，请先调整协议")
	}
	// The handler also refreshes the key's own model list.
	err = client.Call(ctx, "keys/plan", nil, map[string]string{"id": t.info.ID, "ref": t.ref, "plan": plan}, nil)
	t.key.Plan = plan
	return t.result(err)
}
