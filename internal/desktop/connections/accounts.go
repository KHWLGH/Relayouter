package connections

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (p *ProviderInfo) readAccounts(source *provider.Provider) {
	p.login = source.Account.Agent
	p.plugin = source.IsPlugin()
	if p.plugin {
		p.login = source.ID
	}
	p.accounts = provider.Logins(p.login)
	user := source.Account.User
	if user != "" && !slices.ContainsFunc(p.accounts, func(l provider.Login) bool { return strings.EqualFold(l.User, user) }) {
		p.accounts = append(p.accounts, provider.Login{
			Agent: p.login, User: user, Plan: source.Account.Plan, Active: true, Own: true, On: true, Paused: source.OwnPaused(),
		})
	}
	p.aliases = make(map[string]string, len(p.accounts))
	p.accountRouting = make(map[string]credentialRouting, len(p.accounts))
	inherited := source.Concurrency()
	for _, a := range p.accounts {
		p.aliases[a.User] = source.AccountName(a.User)
		p.accountRouting[a.User] = routingOfCredential(source, a.User, inherited)
	}
}

func (p ProviderInfo) signIn(user string) signInTarget {
	return signInTarget{id: p.login, name: p.Name, plugin: p.plugin, user: user}
}

func (p ProviderInfo) activeUser() string {
	for _, a := range p.accounts {
		if a.Active {
			return a.User
		}
	}
	return ""
}

// Re-read both sides of a switch. A different current login or an expired
// timed pause can turn the same toggle into a different operation.
func (p ProviderInfo) checkAccount(old provider.Login) error {
	live, err := provider.Find(p.ID)
	if err != nil {
		return err
	}
	if live.ID != p.ID || live.Account == nil {
		return core.ErrChanged
	}
	fresh := ProviderInfo{ID: live.ID}
	fresh.readAccounts(live)
	if p.login != fresh.login || p.plugin != fresh.plugin || p.activeUser() != fresh.activeUser() || p.aliases[old.User] != fresh.aliases[old.User] {
		return core.ErrChanged
	}
	for _, a := range fresh.accounts {
		if a.User == old.User && a.On == old.On && a.Active == old.Active && a.Paused == old.Paused &&
			a.Lapsed == old.Lapsed && a.Pi == old.Pi && a.AccessOnly == old.AccessOnly && a.Own == old.Own &&
			a.Token == old.Token && sameExpiry(a.OffUntil, old.OffUntil) {
			return nil
		}
	}
	return core.ErrChanged
}

func (p ProviderInfo) setAccount(a provider.Login, on bool, pause time.Duration) error {
	if err := p.checkAccount(a); err != nil {
		return err
	}
	if pause > 0 {
		return provider.SetLoginOffFor(p.login, a.User, time.Now().Add(pause))
	}
	return provider.SetLoginOn(p.login, a.User, on)
}

func (p ProviderInfo) switchAccount(a provider.Login) (*provider.AgyPick, error) {
	if err := p.checkAccount(a); err != nil {
		return nil, err
	}
	return provider.SwitchLoginHow(p.login, a.User)
}

func (d *Manager) accountName(id, user, alias string) string {
	return accountLabel(id, user, alias, d.Options.RevealAccounts)
}

func accountLabel(id, user, alias string, reveal bool) string {
	if alias != "" {
		return alias
	}
	if reveal {
		return user
	}
	q := provider.SubscriptionQuota{Provider: id, User: user, Kind: "subscription"}
	return widgets.OpaqueName(allowance.CardID(q))
}

func accountStatus(a provider.Login) string {
	switch {
	case a.Lapsed != "":
		return "授权异常"
	case a.OffUntil != nil:
		return pauseStatus(a.OffUntil)
	case a.Paused:
		return "网关已暂停使用"
	case !a.On:
		return "已停用"
	case a.SignInEnds != nil:
		return "授权到期 " + a.SignInEnds.Local().Format("01/02 15:04")
	case a.Pi:
		return "Pi 正在使用"
	case a.AccessOnly:
		return "仅限访问令牌"
	case a.Uses:
		return "正在使用设置令牌"
	case a.Token:
		return "设置令牌"
	case a.Returns:
		return "额度恢复后切回"
	case a.Own:
		return "客户端登录"
	case a.Active:
		return "当前账号"
	}
	return "已启用"
}

func (d *Manager) matchesAccount(query, name string, a provider.Login) bool {
	return widgets.Matches(query, name, a.Plan, accountStatus(a)) ||
		d.Options.RevealAccounts && widgets.Matches(query, a.User)
}

// Match only fields the user can see. The underlying login is a navigation
// target and is never used as a palette label while names are hidden.
func (d *Manager) FindAccounts(p ProviderInfo, query string, limit int) []widgets.Item {
	var out []widgets.Item
	for _, a := range p.accounts {
		if len(out) >= limit {
			break
		}
		name := d.accountName(p.ID, a.User, p.aliases[a.User])
		if d.matchesAccount(query, name, a) {
			out = append(out, widgets.Item{ID: a.User, Name: name, Note: a.Plan})
		}
	}
	return out
}

func (d *Manager) accountRows(c *ui.Context, p ProviderInfo) {
	shown := 0
	for _, a := range p.accounts {
		name := d.accountName(p.ID, a.User, p.aliases[a.User])
		if len(p.accounts) > 4 && !d.matchesAccount(d.accountQuery, name, a) {
			continue
		}
		d.accountRow(c.Key(a.User), p, a, name)
		shown++
	}
	if shown == 0 && len(p.accounts) > 0 {
		widgets.Empty(c, "没有匹配的订阅账号")
	}
}

func (d *Manager) accountRow(c *ui.Context, p ProviderInfo, a provider.Login, name string) {
	busy := d.Saving || d.Providers.Busy
	enabled := a.On && !a.Paused
	detail := func() { d.accountDetails(p, a) }
	row := ui.Row(c).FillWidth().MinHeight(58).Shrink(0).AlignItems(ui.Center).PaddingY(4).Gap(6)
	if d.accountJump != "" && !d.Providers.Busy && d.accountJump == stats.AccountID(p.ID, a.User) {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollNearest})
		d.accountJump = ""
	}
	row.Children(func() {
		menu := func(m *ui.Menu) {
			if m.Item(i18n.T("设置账号别名")).Disabled(busy).Chosen() {
				d.renameAccount(p, a)
			}
			if m.Item(i18n.T("移除账号")).Disabled(busy).Chosen() {
				d.confirmAccountRemoval(p, a, name)
			}
		}
		widgets.Flex(widgets.Action(c, "查看账号 "+name, detail)).PopoverMenu(menu).Padding(5, 7).Justify(ui.Start).Children(func() {
			widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
				providerText(c, name, 14, 620, widgets.Ink)
				ui.Row(c).FillWidth().Wrap().Gap(7).Children(func() {
					if a.Plan != "" {
						widgets.Tip(c, widgets.Label(c, a.Plan, 12, widgets.Body).FontWeight(600), a.Plan)
					}
					ui.Text(c, i18n.T(accountStatus(a))).FontSize(12).TextColor(widgets.Body)
				})
			})
		})
		switch {
		case a.Lapsed != "" || a.SignInEnds != nil:
			widgets.Button(c, "重新登录", false, func() { d.startSignIn(p.signIn(a.User)) }).Disabled(busy)
		case a.Active && enabled:
			widgets.Icon(c, "ok", 16, widgets.Ink)
		case enabled && !a.AccessOnly && !a.Pi && !a.Token:
			widgets.Button(c, "切换", false, func() {
				var pick *provider.AgyPick
				d.Host.ChangeAfter("已切换账号", func() error {
					var err error
					pick, err = p.switchAccount(a)
					return err
				}, func() {
					if pick != nil && pick.Waiting {
						d.Tell("正在等待 Antigravity 空闲后切换账号")
					}
				})
			}).Disabled(busy)
		}
		widgets.MoreMenu(c, "账号管理 "+name, menu)
		on := enabled
		widgets.Tip(c, widgets.Switch(c.Key("登录"), &on).Label(i18n.T("启用账号")+" "+name), widgets.SwitchText(enabled)+"账号").Disabled(busy).OnChange(func() {
			d.Host.Change("已"+widgets.SwitchText(enabled)+"账号", func() error { return p.setAccount(a, !enabled, 0) })
		})
	})
	widgets.Rule(c)
}

func (d *Manager) renameAccount(p ProviderInfo, a provider.Login) {
	d.Host.EditText("账号别名", "显示名称", p.aliases[a.User], false, func(v string) error {
		if err := p.checkAccount(a); err != nil {
			return err
		}
		return provider.SetAccountName(p.ID, a.User, v)
	})
}

func (d *Manager) OpenAccountDetails(id, user string) {
	d.OpenProviderAccount(id, user)
	if d.Providers.Data == nil {
		return
	}
	p := d.Providers.Data.Sources[id]
	for _, a := range p.accounts {
		if a.User == user {
			d.accountDetails(p, a)
			return
		}
	}
}

func (d *Manager) accountDetails(p ProviderInfo, a provider.Login) {
	name := d.accountName(p.ID, a.User, p.aliases[a.User])
	d.Host.PromptSheet(&core.Sheet{Title: "订阅账号", Body: func(c *ui.Context) {
		widgets.KeyValue(c, p.Name, name)
		if d.Options.RevealAccounts && name != a.User {
			widgets.KeyValue(c, "账号", a.User)
		}
		widgets.KeyValue(c, "状态", accountStatus(a))
		if a.Plan != "" {
			widgets.KeyValue(c, "套餐", a.Plan)
		}
		if a.Until != nil {
			widgets.KeyValue(c, "套餐到期", a.Until.Local().Format(time.DateTime))
		}
		if a.Lapsed != "" && d.Options.RevealAccounts {
			widgets.Paragraph(c, core.ErrorText(errors.New(a.Lapsed)))
		}
		widgets.Row(c, 54).Gap(8).Children(func() {
			widgets.Button(c, "重新登录", a.Lapsed != "" || a.SignInEnds != nil, func() { d.startSignIn(p.signIn(a.User)) })
			widgets.Button(c, "查看额度", false, func() {
				d.Host.PromptSheet(nil)
				d.Host.OpenQuotaAccount(p.ID, a.User)
			})
			widgets.Button(c, "请求记录", false, func() {
				d.Host.PromptSheet(nil)
				d.Host.Requests(stats.Query{Period: d.Query.Period, Provider: p.ID, Account: stats.AccountID(p.ID, a.User)})
			})
		})
		if a.On && !a.Paused {
			d.pauseButtons(c, "账号", func(pause time.Duration) error {
				return p.setAccount(a, false, pause)
			})
		}
		d.accountProxyLink(c, p, a)
		if ref := strings.ToLower(strings.TrimSpace(a.User)); ref != "" {
			target := keyTarget{info: p, account: &a, ref: ref}
			d.credentialRoutingLinks(c, target, name, p.accountRouting[a.User], nil)
		}
		widgets.LinkRow(c, "账号别名", widgets.Fallback(p.aliases[a.User], "设置显示名称"), func() { d.renameAccount(p, a) })
		widgets.LinkRow(c, "移除账号", name, func() { d.confirmAccountRemoval(p, a, name) })
	}})
}

func (d *Manager) confirmAccountRemoval(p ProviderInfo, a provider.Login, name string) {
	consequence := "此账号将退出网关路由，并清除本地保存的登录凭据。"
	if a.Own {
		consequence = "此账号将从网关路由和订阅列表中隐藏。"
	} else if p.login == provider.ChatGPTAPIID {
		consequence = "将清除本机的登录凭据，并向供应商申请撤销该授权。"
	}
	d.Host.Confirm("移除账号", "从 "+p.Name+" 移除 "+name+"。"+consequence, "移除", func() error {
		if err := p.checkAccount(a); err != nil {
			return err
		}
		return provider.ForgetLogin(p.login, a.User)
	})
}
