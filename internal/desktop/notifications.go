package desktop

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *desktop) AccessRestored() {
	d.Win.Update(func() {
		if d.Ctx.Err() != nil {
			return
		}
		d.Agents.Stale, d.Providers.Stale = true, true
		if d.Section == "03-Providers" || d.Section == "Agents" {
			d.FetchSection(true)
		}
	})
	d.QuotaUpdatedInCache()
}

func (d *desktop) usesQuota() bool {
	return d.Section == "01-Usage" && (d.Tab == "额度" || d.Tab == "概览") || d.Section == "02-Requests" && d.Sub == ""
}

func (d *desktop) QuotaUpdatedInCache() {
	d.Win.Update(d.quotaCacheChanged)
}

func (d *desktop) quotaCacheChanged() {
	if d.Ctx.Err() != nil {
		return
	}
	d.QuotaReadAt = time.Time{}
	d.QuotaHistory.Stale = true
	if d.trayPanel == nil && len(d.TrayPrefs.Picks) == 0 {
		if !d.usesQuota() {
			return
		}
		if d.viewWork.hidden {
			d.viewWork.quota = true
			return
		}
	}
	d.viewWork.quota = false
	d.RefreshQuotaCache()
}

// Keep only a bounded set of click handlers. Windows may leave a balloon in
// Notification Center indefinitely without sending a dismissal event.
func (d *desktop) notify(title, body string, open func()) {
	if d.Ctx.Err() != nil {
		return
	}
	d.Win.Update(func() {
		if d.quitting || d.Ctx.Err() != nil {
			return
		}
		d.noticeSlot = (d.noticeSlot + 1) % 32
		title = i18n.T(title)
		n := mygo.NewNotification(mygo.NotificationOptions{
			ID: fmt.Sprintf("relayouter-%d", d.noticeSlot), Title: title, Body: body,
		})
		n.OnClick(d.fromTray(open))
		if err := n.ShowContext(d.Ctx); err != nil {
			d.Tell(title + "  " + body + "  " + core.ErrorText(err))
		}
	})
}

func quotaNotice(a provider.QuotaAlert) (title, body string) {
	name := widgets.Fallback(a.Name, a.Provider)
	window := strings.TrimSpace(name + " " + i18n.T(a.Window))
	when := ""
	if a.ResetsAt != nil {
		when = i18n.F("（%s）", a.ResetsAt.Local().Format("01/02 15:04"))
	}
	switch a.Kind {
	case "renews":
		return "额度即将重置", i18n.F("%s 剩余 %.1f%%%s", window, max(0, 100-a.Used), when)
	case "expires":
		return "重置次数即将到期", i18n.F("%s 还有 %d 次未使用%s", name, a.Credits, when)
	case "lapses":
		return "额度即将到期", i18n.F("%s 剩余 %g %s%s", window, a.Amount, a.Unit, when)
	}
	if a.Balance != "" {
		return "余额偏低", i18n.F("%s 当前余额 %s", name, a.Balance)
	}
	body = i18n.F("%s 已用 %.1f%%", window, a.Used)
	if when != "" {
		body += i18n.F("，重置时间%s", when)
	}
	return "用量达到提醒阈值", body
}

func (d *desktop) OpenQuotaAccount(id, user string) {
	for _, q := range d.Quotas {
		if q.From == "" && q.Provider == id && strings.EqualFold(q.User, user) {
			d.OpenCard(q)
			return
		}
	}
	d.OpenProviderQuota(id)
}

func (d *desktop) QuotaAlert(a provider.QuotaAlert) {
	title, body := quotaNotice(a)
	d.notify(title, body, func() { d.OpenQuotaAccount(a.Provider, a.User) })
}

func (d *desktop) SignInAlert(a provider.SignInAlert) {
	title, body := "需要重新登录", widgets.Fallback(a.Name, a.Provider)
	if a.Kind == "ending" && a.EndsAt != nil {
		title = "授权即将到期"
		body = i18n.F("%s 将于 %s 到期", body, a.EndsAt.Local().Format("01/02 15:04"))
	}
	d.notify(title, body, func() {
		d.Providers.Stale = true
		d.OpenProviderAccount(a.Provider, a.User)
	})
}

func (d *desktop) CheckinAlert(accounts []provider.CheckinAlert) {
	if len(accounts) == 0 {
		return
	}
	a := accounts[0]
	if len(accounts) == 1 {
		d.notify("签到需要处理", widgets.Fallback(a.Name, a.Provider), func() { d.OpenQuotaAccount(a.Provider, a.User) })
		return
	}
	d.notify("签到需要处理", i18n.F("%d 个账号尚未完成签到", len(accounts)), func() { d.OpenProviderQuota("") })
}

func (d *desktop) TurnFinished(t gateway.TurnEnd) {
	id := stats.SessionID(t.Agent, t.Session)
	body := i18n.F("%s 用时 %s", widgets.Fallback(t.Agent, "Agent"), t.Took.Round(time.Second))
	d.notify("回复已完成", body, func() {
		if id == "" {
			d.OpenAgentHistory(t.Agent)
			return
		}
		d.Books.Stale = true
		d.OpenConversation(id)
	})
}

func (d *desktop) MaskedValues(key int64, count int) {
	d.notify("已处理敏感信息", i18n.F("首次检测到 %d 个敏感值，点击查看脱敏记录", count), func() {
		d.OpenMaskedRecord(key)
	})
}
