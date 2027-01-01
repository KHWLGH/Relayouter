package connections

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type credentialRouting struct {
	lane, scope, extra, weight string
}

func routingOfCredential(p *provider.Provider, ref string, inherited int) credentialRouting {
	key := strings.ToLower(strings.TrimSpace(ref))
	r := credentialRouting{lane: laneLabel(p, key, inherited), scope: "全部模型", extra: "添加模型 ID"}
	if n := len(p.AccountModels[key]); n != 0 {
		r.scope = fmt.Sprintf("自选 %d 个", n)
	}
	if n := len(p.AccountAdded[key]); n != 0 {
		r.extra = fmt.Sprintf("已添加 %d 个", n)
	}
	if p.Account != nil {
		r.weight = weightText(p.AccountWeight(key))
	}
	return r
}

func (d *Manager) credentialRoutingLinks(c *ui.Context, t keyTarget, name string, r credentialRouting, leave func() bool) {
	widgets.LinkRow(c, "并发上限", r.lane, func() {
		if leave == nil || leave() {
			d.editLane(t, name)
		}
	})
	for _, extra := range []bool{false, true} {
		title, summary := "模型范围", r.scope
		if extra {
			title, summary = "额外模型", r.extra
		}
		widgets.LinkRow(c, title, summary, func() {
			if leave != nil && !leave() {
				return
			}
			d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
				return credentialModelSheet(ctx, t, name, extra, agent.DetectedKnown)
			})
		})
	}
	if t.account != nil {
		widgets.LinkRow(c, "路由权重", r.weight, func() { d.accountWeight(t, name) })
	}
}

// Resolve only the original fingerprint or login. An alias that happens to
// match a deleted credential must never inherit the edit.
func (t *keyTarget) prepareRouting(ctx context.Context) (*provider.Provider, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := provider.FileError(); err != nil {
		return nil, err
	}
	p, err := t.read()
	if err != nil {
		return nil, err
	}
	if id, ok := p.AccountRefOf(t.ref); !ok || !strings.EqualFold(id, t.ref) {
		return nil, core.ErrChanged
	}
	t.snapshot(p)
	return p, ctx.Err()
}

func weightText(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }

type accountShare struct {
	weight float64
	others int
	on     bool
	route  string
}

func shareOf(p *provider.Provider, ref string) accountShare {
	share := accountShare{weight: p.AccountWeight(ref), route: p.Routing}
	for _, a := range p.AccountsOn() {
		if strings.EqualFold(a.Account.User, ref) {
			share.on = true
		} else {
			share.others += provider.WeightTenths(p.AccountWeight(a.Account.User))
		}
	}
	return share
}

func (d *Manager) accountWeight(t keyTarget, name string) {
	const title = "路由权重"
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		live, err := t.prepareRouting(ctx)
		if err != nil {
			return nil, err
		}
		if live.Account == nil {
			return nil, core.ErrChanged
		}
		initial := shareOf(live, t.ref)
		amount := weightText(initial.weight)
		validate := func() string {
			if _, err := provider.ParseWeight(amount); err != nil {
				return fmt.Sprintf("请输入 %v 到 %d 之间的数字，最多一位小数", provider.MinWeight, provider.MaxKeyWeight)
			}
			return ""
		}
		return &core.Sheet{Title: title, Back: true, Saved: "已更新订阅账号权重", Validate: validate, Dirty: func() bool {
			n, err := provider.ParseWeight(amount)
			return err != nil || n != initial.weight
		}, Body: func(c *ui.Context) {
			t.heading(c, name)
			widgets.Rule(c)
			widgets.KeyValue(c, "供应商路由策略", widgets.NameOf(widgets.Routes, initial.route))
			if initial.route != provider.Weighted {
				providerHint(c, "当前策略不使用权重。可在供应商的「路由与权限」切换为「加权分配」，保存此处的设置不会切换策略。")
			}
			providerField(c, "账号权重", "默认 1", &amount)
			providerHint(c, "可填 0.1 到 1000，最多一位小数。填 0 恢复默认权重 1。权重为 2 的账号分到的请求约为默认账号的两倍。")
			if n, err := provider.ParseWeight(amount); err == nil {
				if initial.on {
					ratio := 100 * float64(provider.WeightTenths(n)) / float64(provider.WeightTenths(n)+initial.others)
					widgets.KeyValue(c, "加权分配预估占比", fmt.Sprintf("%.1f%%", ratio))
					providerHint(c, "按所有已启用账号均可用估算。模型范围、剩余额度和账号分配会影响实际占比。")
				} else {
					providerHint(c, "此账号当前未参与路由，重新启用后可参与加权分配。")
				}
			}
			widgets.Button(c, "恢复默认权重", false, func() { amount = "1" }).MarginTop(14)
		}, Apply: func(ctx context.Context) (string, error) {
			if issue := validate(); issue != "" {
				return "", errors.New(issue)
			}
			n, _ := provider.ParseWeight(amount)
			keySettingsMu.Lock()
			defer keySettingsMu.Unlock()
			current, err := t.current(ctx)
			if err != nil {
				return "", err
			}
			if shareOf(current, t.ref) != initial {
				return "", core.ErrChanged
			}
			if err := ctx.Err(); err != nil {
				return "", err
			}
			return "", providerSaveError(provider.SetAccountWeight(current.ID, t.ref, n))
		}}, ctx.Err()
	})
}
