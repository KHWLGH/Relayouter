package connections

import (
	"context"
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (d *Manager) editBalanceAuth(p ProviderInfo, key provider.KeyInfo) {
	d.Host.Prepare("独立余额账号", func(ctx context.Context) (*core.Sheet, error) {
		live, err := currentKey(p, key)
		if err != nil {
			return nil, err
		}
		return d.balanceAuthSheet(p, key, live), ctx.Err()
	})
}

// Magpie uses an account-specific token and optional New-Api-User for
// this key's balance reads only. Routing keeps the regular API key.
func (d *Manager) balanceAuthSheet(p ProviderInfo, key provider.KeyInfo, before *provider.Provider) *core.Sheet {
	was := before.KeyBalanceAuth[key.ID]
	user := was.User
	var v balanceDraft
	dest := balanceDestination(before, before.BalanceURL)
	s := &core.Sheet{Title: "独立余额账号", Submit: "保存并刷新", Transient: true, Back: true}
	s.Dirty = func() bool {
		token := strings.TrimSpace(v.token)
		return v.clear || strings.TrimSpace(user) != was.User || token != "" && token != was.Token
	}
	s.Dismiss = func() { v, user = balanceDraft{}, was.User }
	if before.Off || !key.On {
		s.Submit = "保存"
	}
	s.Body = func(c *ui.Context) {
		widgets.KeyValue(c, p.Name, key.Shown())
		widgets.KeyValue(c, "余额查询站点", dest)
		widgets.Rule(c)
		v.tokenInput(c, was.Token != "", "填写所属账号的访问令牌")
		widgets.Input(c, "New API 用户 ID", "选填，填写个人设置中的数字编号", &user).Label(i18n.T("输入用户编号")).Disabled(v.clear).MarginBottom(10)
		widgets.Paragraph(c, "此令牌仅用于查询这把密钥所属账号的余额。同一账号下的多把密钥共用一张余额卡。")
	}
	s.Apply = func(ctx context.Context) (string, error) {
		live, err := currentKey(p, key)
		if err != nil {
			return "", err
		}
		if live.KeyBalanceAuth[key.ID] != was || live.BalanceURL != before.BalanceURL ||
			addresses(live) != addresses(before) || live.Off != before.Off ||
			!v.clear && !provider.TakesKeyBalanceAuth(*live) {
			return "", core.ErrChanged
		}
		token, number := strings.TrimSpace(v.token), strings.TrimSpace(user)
		if !v.clear {
			if token == "" && was.Token == "" || strings.ContainsAny(token, "\r\n") {
				return "", errors.New("请输入该账号的余额令牌")
			}
			if strings.Trim(number, "0123456789") != "" {
				return "", errors.New("用户 ID 只能包含数字")
			}
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if err := provider.SetKeyBalanceAuth(p.ID, key.ID, token, number, v.clear); err != nil {
			return "", errors.New("保存独立余额账号失败，请刷新后重试")
		}
		return "已更新独立余额账号", nil
	}
	s.Success = d.balanceSaved(p.ID, !before.Off && key.On)
	return s
}
