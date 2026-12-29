package quota

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func checkinDue(q provider.SubscriptionQuota, day string) bool {
	if !q.Checkins || q.From != "" || q.CheckinKey == "" {
		return false
	}
	r := q.Checkin
	if r == nil || r.Day != day || r.Again {
		return true
	}
	switch r.Outcome {
	case provider.CheckinFailed, provider.CheckinActionRequired:
		return true
	case provider.CheckinInactive:
		by := strings.TrimPrefix(q.CheckinBy, "plugin:")
		return by == "qoder" || by == "qoder-cn" || strings.HasPrefix(q.CheckinBy, "plugin:") && !r.ValidUntil.IsZero()
	}
	return false
}

// Like Magpie's explicit "Check in all", this includes switched-off
// providers. Its exclusions are independent of automatic check-in.
func (d *Dashboard) dueAccounts(day string) []provider.SubscriptionQuota {
	seen := map[string]bool{}
	var due []provider.SubscriptionQuota
	for _, list := range [][]provider.SubscriptionQuota{d.Quotas, d.offCheckins} {
		for _, q := range list {
			by := settings.CheckinKey(q.CheckinBy)
			id := by + "\x00" + q.CheckinKey
			if seen[id] || !checkinDue(q, day) {
				continue
			}
			seen[id] = true
			if !slices.Contains(d.quotaExcluded, q.CheckinKey) && !slices.Contains(d.quotaExcludedBy, by) {
				due = append(due, q)
			}
		}
	}
	return due
}

func checkinStatus(r provider.WorkBuddyCheckin) string {
	if r.Again {
		return "暂不可领"
	}
	switch r.Outcome {
	case provider.CheckinClaimed:
		return "已领取"
	case provider.CheckinDone:
		return "已签到"
	case provider.CheckinInactive, provider.CheckinIneligible:
		return "暂不可领"
	case provider.CheckinCaptcha, provider.CheckinOwnApp:
		return "需在官方应用签到"
	case provider.CheckinActionRequired:
		return "需在官网确认"
	}
	return "签到失败"
}

type checkinResult struct {
	index  int
	card   provider.SubscriptionQuota
	result provider.WorkBuddyCheckin
}

func (d *Dashboard) showCheckinResults() {
	results := d.checkResults
	d.Host.PromptSheet(&core.Sheet{Title: "本次签到", Body: func(c *ui.Context) {
		for _, entry := range results {
			r := entry.result
			name := d.CardName(entry.card)
			widgets.Row(c, 46).Gap(12).Children(func() {
				widgets.Tip(c, widgets.Flex(widgets.Label(c, name, 15, widgets.Ink)), name)
				if r.Credit > 0 && r.Asked && r.Outcome == provider.CheckinClaimed {
					widgets.Label(c, fmt.Sprintf("+%g 积分", r.Credit), 14, widgets.Body)
				}
				widgets.Label(c, checkinStatus(r), 14, widgets.Ink)
			})
			if r.Msg != "" {
				msg := "显示账号后可查看供应商返回的信息"
				if d.Options.RevealAccounts {
					msg = r.Msg
				}
				widgets.Paragraph(c, msg)
			}
			widgets.Rule(c)
		}
	}})
}

func (d *Dashboard) quotaCheckins(c *ui.Context) {
	due := d.dueAccounts(provider.CheckinDay(time.Now()))
	if len(due) == 0 && len(d.offCheckins) == 0 && len(d.checkResults) == 0 && !d.checking {
		return
	}
	widgets.Row(c, 46).Gap(12).Children(func() {
		if len(d.offCheckins) > 0 {
			name := fmt.Sprintf("已停用的供应商 · %d 个账号", len(d.offCheckins))
			widgets.Flex(widgets.Action(c, "停用账号签到", func() { d.showOffCheckins = !d.showOffCheckins })).Gap(5).Height(34).Children(func() {
				if d.showOffCheckins {
					ui.Icon(c, widgets.DownIcon).Size(15, 15).TextColor(widgets.Body)
				} else {
					widgets.Icon(c, "next", 15, widgets.Body)
				}
				widgets.Tip(c, widgets.Flex(widgets.Label(c, name, 14, widgets.Body)), name)
			})
		} else {
			ui.Spacer(c)
		}
		if d.checking {
			widgets.Label(c, d.checkProgress, 14, widgets.Body)
			return
		}
		if len(d.checkResults) > 0 {
			widgets.Button(c, "签到结果", false, d.showCheckinResults)
		}
		if len(due) > 0 {
			widgets.Tip(c, widgets.Button(c, fmt.Sprintf("一键签到 (%d)", len(due)), false, func() { d.runCheckins(due) }).Disabled(d.QuotaLoading), "包含停用供应商中参与一键签到的账号")
		}
	})
	if d.showOffCheckins {
		for _, q := range d.offCheckins {
			widgets.Row(c, 46).Gap(10).Children(func() {
				widgets.Tip(c, widgets.Flex(widgets.Label(c, d.CardName(q), 14, widgets.Ink)), d.CardName(q))
				d.quotaCheckin(c, q)
			})
			widgets.Rule(c)
		}
	}
}

func (d *Dashboard) quotaCheckin(c *ui.Context, q provider.SubscriptionQuota) {
	if !q.Checkins || q.From != "" || q.CheckinKey == "" {
		return
	}
	day := provider.CheckinDay(time.Now())
	say := "今日未签到"
	if r := q.Checkin; r != nil && r.Day == day {
		say = checkinStatus(*r)
		if r.Credit > 0 {
			say += fmt.Sprintf("  +%g", r.Credit)
		}
		if r.Streak > 0 {
			say += fmt.Sprintf("  ·  连续 %d 天", r.Streak)
		}
	} else if q.CheckinOff || !d.checkinAuto[q.CheckinBy] {
		say = "已关闭自动签到"
	}
	ui.Row(c.Key("签到 " + allowance.CardID(q))).Height(40).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
		tip := say
		if r := q.Checkin; r != nil && r.Msg != "" && d.Options.RevealAccounts {
			tip += "\n" + r.Msg
		}
		widgets.Tip(c, widgets.Flex(widgets.Label(c, say, 13, widgets.Body)), tip)
		if checkinDue(q, day) {
			widgets.Button(c, "签到", false, func() { d.runCheckins([]provider.SubscriptionQuota{q}) }).Disabled(d.checking || d.QuotaLoading)
		}
	})
}

func (d *Dashboard) checkinOptions(m *ui.Menu, q provider.SubscriptionQuota) {
	if q.From != "" || !q.Checkins || q.CheckinKey == "" {
		return
	}
	m.Separator()
	by := settings.CheckinKey(q.CheckinBy)
	on := d.checkinAuto[q.CheckinBy]
	if m.Item("此供应商自动签到").Checked(on).Disabled(d.Saving || d.checking).Chosen() {
		d.Host.Change("已更新供应商签到设置", func() error {
			kind, id, _ := strings.Cut(by, ":")
			return d.AccountAPI.Call(d.Ctx, "settings/"+kind+"-checkin", nil, map[string]any{"on": !on, "provider": id}, nil)
		})
	}
	if m.Item("此账号参与自动签到").Checked(!q.CheckinOff).Disabled(d.Saving || d.checking || !on).Chosen() {
		d.Host.Change("已更新账号签到设置", func() error {
			return d.AccountAPI.Call(d.Ctx, "settings/checkin-account", nil, map[string]any{"key": q.CheckinKey, "on": q.CheckinOff}, nil)
		})
	}
	skipVendor := slices.Contains(d.quotaExcludedBy, by)
	skipAccount := slices.Contains(d.quotaExcluded, q.CheckinKey)
	if m.Item("此供应商参与一键签到").Checked(!skipVendor).Disabled(d.Saving || d.checking).Chosen() {
		d.Host.Change("已更新一键签到范围", func() error {
			return provider.SetCheckinAll(q.CheckinBy, !skipVendor, nil)
		})
	}
	if m.Item("此账号参与一键签到").Checked(!skipVendor && !skipAccount).Disabled(d.Saving || d.checking || skipVendor).Chosen() {
		d.Host.Change("已更新一键签到范围", func() error {
			return settings.Edit(func(s *settings.Settings) error {
				off := slices.DeleteFunc(slices.Clone(s.CheckinAllOff), func(key string) bool { return key == q.CheckinKey })
				if !skipAccount {
					off = append(off, q.CheckinKey)
				}
				s.CheckinAllOff = off
				return nil
			})
		})
	}
}

func translated(values map[string]string, plain string) string {
	return widgets.Fallback(values["zh-CN"], widgets.Fallback(values["zh"], plain))
}

func (d *Dashboard) pluginActions(c *ui.Context, q provider.SubscriptionQuota) {
	if q.From != "" || q.Error != "" || q.ReadError != "" {
		return
	}
	for _, act := range q.Actions {
		if act.ID == "" {
			continue
		}
		name := translated(act.Labels, act.Label)
		confirm := translated(act.Confirms, act.Confirm)
		widgets.Button(c, name, false, func() {
			var result plugin.ActionResult
			apply := func() error {
				return d.AccountAPI.Call(d.Ctx, "usage/plugin-action", nil, map[string]string{"provider": q.Provider, "user": q.User, "id": act.ID}, &result)
			}
			done := func() {
				d.Tell(translated(result.Messages, widgets.Fallback(result.Message, "已执行 "+name)))
				if u, err := url.Parse(result.URL); err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil {
					if err := mygo.Shell.OpenExternal(u.String()); err != nil {
						d.Tell("无法打开供应商页面")
					}
				}
			}
			if confirm == "" {
				d.Host.ChangeAfter(name, apply, done)
				return
			}
			sheet := core.Confirmation(name, d.CardName(q)+"\n"+confirm, name, apply)
			sheet.Success = func(string) { done() }
			d.Host.PromptSheet(sheet)
		}).FillWidth().MarginY(5).Disabled(d.Saving || d.QuotaLoading || d.checking)
	}
}

func (d *Dashboard) runCheckins(cards []provider.SubscriptionQuota) {
	if d.Win == nil || d.checking || d.QuotaLoading || len(cards) == 0 {
		return
	}
	d.checking = true
	d.checkProgress = fmt.Sprintf("签到中 0/%d", len(cards))
	go func() {
		jobs := make(chan int, len(cards))
		results := make(chan checkinResult, len(cards))
		for i := range cards {
			jobs <- i
		}
		close(jobs)
		for range min(3, len(cards)) {
			go func() {
				for i := range jobs {
					q := cards[i]
					var out provider.WorkBuddyCheckin
					if err := d.AccountAPI.Call(d.Ctx, "usage/checkin-account", nil, map[string]string{"by": q.CheckinBy, "key": q.CheckinKey}, &out); err != nil {
						out.Outcome = provider.CheckinFailed
						out.Msg = core.ErrorText(err)
					}
					results <- checkinResult{index: i, card: q, result: out}
				}
			}()
		}
		var order []string
		counts := map[string]int{}
		credit := 0.0
		completed := make([]checkinResult, len(cards))
		for i := 1; i <= len(cards); i++ {
			entry := <-results
			completed[entry.index] = entry
			result := entry.result
			if d.Ctx.Err() != nil {
				return
			}
			say := checkinStatus(result)
			if result.Outcome == provider.CheckinClaimed && result.Asked {
				credit += result.Credit
			}
			if counts[say] == 0 {
				order = append(order, say)
			}
			counts[say]++
			if i < len(cards) {
				d.Win.Update(func() { d.checkProgress = fmt.Sprintf("签到中 %d/%d", i, len(cards)) })
			}
		}
		var summary []string
		for _, say := range order {
			summary = append(summary, fmt.Sprintf("%s %d", say, counts[say]))
		}
		if credit > 0 {
			summary = append(summary, fmt.Sprintf("+%g 积分", credit))
		}
		d.Win.Update(func() {
			d.checking = false
			d.checkProgress = ""
			d.checkResults = completed
			d.Tell(strings.Join(summary, " · "))
			if len(d.pending) > 0 || d.queuedAll {
				d.DrainQuotaRefresh()
			} else {
				d.FetchQuota(false, nil)
			}
		})
	}()
}

const warmSlack = 10 * time.Minute

func (d *Dashboard) canWarm(q provider.SubscriptionQuota, now time.Time) bool {
	if q.From != "" || q.User == "" || q.Error != "" || q.ReadError != "" || (q.Provider != "codex" && q.Provider != "claude") {
		return false
	}
	if now.Sub(d.warmed[resetAccount(q)]) < warmSlack || !slices.ContainsFunc(d.warmAccounts[q.Provider], func(user string) bool {
		return strings.EqualFold(user, q.User)
	}) {
		return false
	}
	for _, w := range q.Windows {
		if w.Name != "5 hours" || w.Text || w.Unlimited {
			continue
		}
		if w.ResetsAt != nil && !w.ResetsAt.After(now) {
			return true
		}
		return w.Used == 0 && (w.ResetsAt == nil || w.ResetsAt.Sub(now) >= 5*time.Hour-warmSlack)
	}
	return q.Provider == "claude" && len(q.Windows) == 0
}

func (d *Dashboard) warmAccount(q provider.SubscriptionQuota) {
	if !d.canWarm(q, time.Now()) {
		d.Tell("账号状态已更新，请刷新额度")
		return
	}
	key := resetAccount(q)
	d.Host.PromptSheet(&core.Sheet{Title: "立即预热", Submit: "预热", Transient: true, Body: func(c *ui.Context) {
		widgets.Paragraph(c, "向「"+d.CardName(q)+"」发送一次小请求，启动此账号的 5 小时额度窗口。")
	}, Apply: func(ctx context.Context) (string, error) {
		return "", d.AccountAPI.Call(ctx, "warm-now", nil, map[string]string{"agent": q.Provider, "user": q.User}, nil)
	}, Success: func(string) {
		if d.warmed == nil {
			d.warmed = make(map[quotaAccount]time.Time)
		}
		d.warmed[key] = time.Now()
		d.Tell("账号已预热")
		d.FetchQuota(true, &q)
	}})
}

func canReset(q provider.SubscriptionQuota) bool {
	return q.Resets != nil && q.Resets.Count > 0 && !q.Resets.ByWindow && (q.Provider == "codex" || q.From != "" && strings.HasSuffix(q.Provider, "/codex"))
}

func resetAccount(q provider.SubscriptionQuota) quotaAccount {
	return quotaAccount{q.Provider, strings.ToLower(q.User)}
}

func (d *Dashboard) AwaitingReset(q provider.SubscriptionQuota) bool {
	_, ok := d.resetSince[resetAccount(q)]
	return ok
}

func (d *Dashboard) resetBlocked(q provider.SubscriptionQuota) bool {
	return d.Saving || d.QuotaLoading || d.checking || d.AwaitingReset(q) || q.Error != "" || q.ReadError != ""
}

func (d *Dashboard) ReconcileResets(cards []provider.SubscriptionQuota) {
	if len(d.resetSince) == 0 {
		return
	}
	for _, q := range cards {
		key := resetAccount(q)
		since, ok := d.resetSince[key]
		if !ok || q.Error != "" || q.ReadError != "" || q.ReadDeferred {
			continue
		}
		at := q.ReadAt
		if q.AsOf != nil {
			at = q.AsOf
		}
		if at == nil || at.Before(since) {
			continue
		}
		delete(d.resetSince, key)
	}
}

func (d *Dashboard) resetAction(c *ui.Context, q provider.SubscriptionQuota) {
	if d.AwaitingReset(q) {
		widgets.Row(c, 42).Gap(8).Children(func() {
			widgets.Flex(widgets.Label(c, "重置次数待核实", 14, widgets.Body))
			widgets.Button(c, "重新查询", false, func() { d.FetchQuota(true, &q) }).Disabled(d.RefreshStatus(&q) != "")
		})
		return
	}
	if !canReset(q) {
		return
	}
	widgets.Row(c, 42).Gap(8).Children(func() {
		b := widgets.Flex(widgets.Label(c, fmt.Sprintf("重置卡  %d 张", q.Resets.Count), 14, widgets.Body))
		if q.Resets.Until != nil {
			widgets.Tip(c, b, "最早到期 "+q.Resets.Until.Local().Format("2006/01/02 15:04"))
		}
		widgets.Button(c, "使用重置卡…", false, func() { d.ConfirmReset(q) }).Disabled(d.resetBlocked(q))
	})
}

func (d *Dashboard) ConfirmReset(q provider.SubscriptionQuota) {
	if !canReset(q) || d.resetBlocked(q) {
		return
	}
	var choices []widgets.NamedValue
	for i, card := range q.Resets.Each {
		if card.ID == "" || card.Until != nil && !card.Until.After(time.Now()) {
			continue
		}
		until := "长期有效"
		if card.Until != nil {
			until = card.Until.Local().Format("2006/01/02 15:04") + " 到期"
		}
		choices = append(choices, widgets.NamedValue{Value: card.ID, Name: fmt.Sprintf("第 %d 张  ·  %s", i+1, until)})
	}
	if len(choices) == 0 && len(q.Resets.Each) > 0 {
		d.Tell("请先刷新该账号的重置卡")
		return
	}
	if len(choices) == 0 {
		label := "最先到期的一张"
		if q.Resets.Until != nil {
			label += "  ·  " + q.Resets.Until.Local().Format("2006/01/02 15:04") + " 到期"
		}
		choices = []widgets.NamedValue{{Value: "", Name: label}}
	}
	credit := choices[0].Value
	d.Host.PromptSheet(&core.Sheet{
		Title: "使用 Codex 重置卡", Submit: "确认消耗 1 张", Transient: true,
		Body: func(c *ui.Context) {
			widgets.KeyValue(c, "账号", d.CardName(q))
			widgets.KeyValue(c, "可用重置卡", fmt.Sprintf("%d 张", q.Resets.Count))
			widgets.Paragraph(c, "使用后立即重新开始当前限额周期，消耗的重置卡无法退回。")
			widgets.SelectValue(c, "选择重置卡", credit, choices, func(v string) { credit = v }).FillWidth()
		},
		Apply: func(ctx context.Context) (string, error) {
			out, err := d.AccountAPI.ResetQuota(ctx, q.Provider, q.User, credit)
			if err != nil {
				// A timeout can follow a successful redemption. Close the form
				// and require a newer reading before offering another credit.
				return "重置结果未确认，正在核实剩余次数", nil
			}
			switch out.Code {
			case "reset":
				return fmt.Sprintf("已重置 %d 个额度窗口", out.Windows), nil
			case "nothing_to_reset":
				return "额度尚未使用，重置卡已保留", nil
			case "no_credit", "already_used", "already_redeemed":
				return "所选重置卡已失效或已使用", nil
			default:
				return "重置结果未确认，正在核实剩余次数", nil
			}
		},
		Success: func(message string) {
			if d.resetSince == nil {
				d.resetSince = make(map[quotaAccount]time.Time)
			}
			d.resetSince[resetAccount(q)] = time.Now()
			d.Tell(message)
			d.FetchQuota(true, &q)
		},
	})
}
