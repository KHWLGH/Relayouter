package connections

import (
	"context"
	"fmt"
	"math"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// Both the provider picker and key details check a snapshot before
// writing. Keep a local edit from landing between those two operations.
var gatewayKeyMu sync.Mutex

// A rotation can keep both the ID and every visible character of a key.
// Use the store's write time to invalidate old forms without reading secrets.
func keyStoreModified() int64 {
	info, err := os.Stat(access.Path())
	if err != nil {
		return 0
	}
	return info.ModTime().UnixNano()
}

func (k Caller) update(action string, in access.Change) (string, error) {
	gatewayKeyMu.Lock()
	defer gatewayKeyMu.Unlock()
	if k.expired() && (action == "on-key" || action == "rotate-key") {
		return "", core.ErrChanged
	}
	list, err := access.List()
	if err != nil {
		return "", err
	}
	if k.storeModified != 0 && k.storeModified != keyStoreModified() {
		return "", core.ErrChanged
	}
	for _, latest := range list {
		if latest.ID == k.ID && reflect.DeepEqual(latest, k.Key) {
			in.Key = k.ID
			return access.Update(action, in)
		}
	}
	return "", core.ErrChanged
}

func (d *Manager) gatewayKeyControls(c *ui.Context, k Caller) {
	requests := func() {
		d.Host.Requests(stats.Query{Period: usage.All, Caller: stats.SessionID("caller", k.ID)})
	}
	d.gatewayCopyButton(c, k, nil)
	if d.Sub == "网关密钥" {
		widgets.Quick(c, "02-Requests", "请求记录", requests)
		widgets.Quick(c, "trash", "删除网关密钥 "+k.Name, func() { d.confirmGatewayKeyRemoval(k) }).Disabled(d.Saving || d.Gate.Busy)
	} else {
		widgets.Quick(c, "02-Requests", "请求记录 "+k.Name, requests)
	}
	if k.expired() {
		return
	}
	on := !k.Off
	tip := widgets.SwitchText(on) + "密钥"
	if k.issuerIssue != "" {
		tip = k.issuerIssue + "，可单独停用此密钥"
	}
	widgets.Tip(c, widgets.Switch(c.Key(k.ID), &on).Label(i18n.T("启用")+" "+k.Name), tip).Disabled(d.Saving || d.Gate.Busy).OnChange(func() {
		message := "已" + widgets.SwitchText(!k.Off) + k.Name
		if k.Off && k.Issuer != "" {
			message = "已打开密钥开关，访问权限同时受签发密钥限制"
		}
		d.Host.Change(message, func() error {
			verb := "off-key"
			if k.Off {
				verb = "on-key"
			}
			_, err := k.update(verb, access.Change{})
			return err
		})
	})
}

func (d *Manager) keyDetail(c *ui.Context, k Caller) {
	status := i18n.T(k.status()) + "  " + k.Masked
	if d.DetailWidth() < 520 {
		widgets.Row(c, 32).Gap(8).Children(func() {
			widgets.RawTip(c, widgets.Flex(widgets.RawLabel(c, k.Name, 18, widgets.Ink)).FontWeight(700), k.Name)
			d.gatewayKeyControls(c, k)
		})
		widgets.Tip(c, widgets.Label(c, status, 13, widgets.Body).FillWidth().Shrink(0).MarginBottom(4), status)
	} else {
		widgets.RawTitleRow(c, k.Name, status, func() { d.gatewayKeyControls(c, k) })
	}
	gatewayKeyValue(c, k, nil)
	widgets.Rule(c)
	widgets.ScrollPage(c, k.ID, func() {
		compact := d.DetailWidth() < 540
		height := float32(94)
		if compact {
			height = 112
		}
		widgets.Row(c, height).Gap(14).Children(func() {
			for _, v := range []struct {
				label string
				spend budget.Spend
			}{
				{"今日", k.Spend.Today}, {"本月", k.Spend.Month}, {"累计", k.Spend.Total},
			} {
				widgets.Flex(ui.Column(c)).Gap(6).Children(func() {
					calls := i18n.T(widgets.Number(v.spend.Calls) + " 次")
					if compact {
						widgets.Label(c, v.label, 14, widgets.Body)
					} else {
						calls = i18n.T(v.label) + "   /   " + calls
					}
					cost := fmt.Sprintf("$%.2f", v.spend.Cost)
					tokens := fmt.Sprintf("%d Token", v.spend.Tokens)
					widgets.Tip(c, widgets.Label(c, calls, 14, widgets.Body), calls)
					widgets.Tip(c, widgets.Label(c, cost, 23, widgets.Ink).FontWeight(600), cost)
					widgets.Tip(c, widgets.Label(c, tokens, 13, widgets.Body), tokens)
				})
			}
		})
		widgets.Rule(c)
		d.gatewayKeyIdentity(c, k)
		if !k.Browser {
			d.keyBudget(c, k)
			d.keyPermissions(c, k)
		}
		widgets.SectionLabel(c, "密钥管理")
		if !k.expired() {
			widgets.LinkRow(c, "轮换密钥", "重新生成或导入已有密钥", func() { d.gatewayKeyForm(&k) })
		}
		widgets.LinkRow(c, "删除密钥", k.Masked, func() { d.confirmGatewayKeyRemoval(k) })
	})
}

func (d *Manager) keyBudget(c *ui.Context, k Caller) {
	widgets.Row(c, 48).Children(func() {
		widgets.Heading(c, "限额")
		ui.Spacer(c)
		widgets.Button(c, "＋  添加限额", false, func() { d.editLimit(k, len(k.Limits())) }).Disabled(len(k.Limits()) >= access.MaxLimits)
	})
	if len(k.Used) == 0 {
		widgets.KeyValue(c, "金额与 Token", "无限额")
	}
	for i, st := range k.Used {
		d.budgetLine(c, k, st, i)
	}
}

func (d *Manager) confirmGatewayKeyRemoval(k Caller) {
	d.Host.PromptSheet(core.Confirmation("删除网关密钥", "删除「%s」的密钥 %s 并终止其访问权限。", "删除", func() error {
		_, err := k.update("remove-key", access.Change{})
		return err
	}, k.Name, k.Masked))
}

var limitPeriods = []widgets.NamedValue{
	{Value: "day", Name: "每日"}, {Value: "week", Name: "每周"}, {Value: "month", Name: "每月"}, {Value: "total", Name: "累计"},
	{Value: "days", Name: "按天循环"}, {Value: "hours", Name: "按小时循环"}, {Value: "account", Name: "跟随账号窗口"},
}

func (d *Manager) budgetLine(c *ui.Context, k Caller, st budget.Status, i int) {
	widgets.Row(c, 54).Gap(12).Children(func() {
		widgets.Label(c, widgets.NameOf(limitPeriods, st.Period), 16, widgets.Ink).FontWeight(650)
		if !st.Reset.IsZero() {
			reset := "下次重置   " + st.Reset.Local().Format("01/02 15:04")
			widgets.Tip(c, widgets.Flex(widgets.Label(c, reset, 13, widgets.Body)), reset)
		} else {
			ui.Spacer(c)
		}
		widgets.Button(c.Key(i), "调整限额", false, func() { d.editLimit(k, i) })
	})
	if st.Unread != "" {
		widgets.Paragraph(c, "此限额的用量暂时无法读取")
	}
	bar := func(s string, ratio float64) {
		widgets.Row(c, 39).Gap(8).Children(func() {
			widgets.Tip(c, widgets.Flex(widgets.Label(c, s, 18, widgets.Ink)), s)
			widgets.Label(c, widgets.Pct(ratio), 14, widgets.Body).Shrink(0)
		})
		ui.Box(c).FillWidth().Height(12).MarginBottom(18).Background(widgets.Line).Children(func() {
			ui.Box(c).WidthPercent(float32(100 * min(max(ratio, 0), 1))).FillHeight().Background(widgets.Ink)
		})
	}
	if st.CostLimit > 0 {
		bar(fmt.Sprintf("$%.2f   /   $%.2f", st.Cost, st.CostLimit), st.Cost/st.CostLimit)
	}
	if st.TokenLimit > 0 {
		bar(fmt.Sprintf("%d   /   %d Token", st.Tokens, st.TokenLimit), float64(st.Tokens)/float64(st.TokenLimit))
	}
	if st.UsedPct > 0 {
		widgets.KeyValue(c, "账号使用上限", fmt.Sprintf("%d%%", st.UsedPct))
	}
	widgets.Rule(c)
}

type gatewayLimitDraft struct {
	period, cost, tokens, models string
	cycle, account, window, used string
	cacheReads, remove           bool
}

func (draft gatewayLimitDraft) parse(before access.Limit) (*access.Limit, error) {
	v := before
	v.Period, v.CacheReads = draft.period, draft.cacheReads
	var err error
	v.Cost, err = strconv.ParseFloat(strings.TrimSpace(draft.cost), 64)
	// Limit.Valid rounds to four decimal places before persistence.
	if err != nil || v.Cost < 0 || math.IsNaN(v.Cost) || math.IsInf(v.Cost*1e4, 0) {
		return nil, fmt.Errorf("金额上限需为有效的非负数")
	}
	v.Tokens, err = strconv.ParseInt(strings.TrimSpace(draft.tokens), 10, 64)
	if err != nil || v.Tokens < 0 {
		return nil, fmt.Errorf("Token 上限需为非负整数")
	}
	if v.Period != "month" {
		v.Monthly = nil
	}
	v.UsedPct = 0
	switch v.Period {
	case "hours":
		v.Hours, err = strconv.Atoi(strings.TrimSpace(draft.cycle))
		if err != nil || v.Hours < 1 || v.Hours > access.MaxHours {
			return nil, fmt.Errorf("循环间隔需为 1 至 %d 的整数小时", access.MaxHours)
		}
	case "days":
		v.Days, err = strconv.Atoi(strings.TrimSpace(draft.cycle))
		if err != nil || v.Days < 1 || v.Days > access.MaxDays {
			return nil, fmt.Errorf("循环间隔需为 1 至 %d 的整数天", access.MaxDays)
		}
	case "account":
		v.Account, v.AccountWindow = strings.TrimSpace(draft.account), strings.TrimSpace(draft.window)
		provider, user, _ := strings.Cut(v.Account, "/")
		if strings.TrimSpace(provider) == "" || strings.TrimSpace(user) == "" || v.AccountWindow == "" {
			return nil, fmt.Errorf("请按供应商/账号格式填写账号，并填写账号窗口")
		}
		v.UsedPct, err = strconv.Atoi(strings.TrimSpace(draft.used))
		if err != nil || v.UsedPct < 0 || v.UsedPct > 100 {
			return nil, fmt.Errorf("使用百分比上限需为 0 至 100 的整数")
		}
	}
	if !v.Limited() {
		return nil, fmt.Errorf("请至少填写一项大于 0 的上限")
	}
	v.Models = widgets.SplitList(draft.models)
	valid, err := v.Valid()
	if err != nil {
		return nil, fmt.Errorf("请检查模型范围，最多填写 %d 项，例如 openai/* 或 openai/gpt-5", access.MaxLimitModels)
	}
	return valid, nil
}

func (d *Manager) editLimit(k Caller, i int) {
	limits := k.Limits()
	before := access.Limit{Period: "month"}
	if i < len(limits) {
		before = *limits[i]
	}
	initial := gatewayLimitDraft{
		period: before.Period, cacheReads: before.CacheReads,
		cost: strconv.FormatFloat(before.Cost, 'f', -1, 64), tokens: strconv.FormatInt(before.Tokens, 10),
		models: strings.Join(before.Models, "\n"), cycle: strconv.Itoa(max(1, before.Days, before.Hours)),
		account: before.Account, window: before.AccountWindow, used: strconv.Itoa(before.UsedPct),
	}
	draft := initial
	d.Host.PromptSheet(&core.Sheet{Title: "调整限额", Dirty: func() bool {
		return draft != initial
	}, Body: func(c *ui.Context) {
		k.formIdentity(c)
		k.sharedNote(c)
		if i < len(limits) {
			widgets.Checked(c, "移除此限额", &draft.remove)
		}
		if draft.remove {
			return
		}
		widgets.NamedChoice(c, "重置周期", &draft.period, limitPeriods)
		switch draft.period {
		case "hours", "days":
			widgets.Input(c, "循环间隔", "正整数", &draft.cycle)
		case "account":
			widgets.Input(c, "账号", "供应商/账号", &draft.account)
			widgets.Input(c, "账号窗口", "例如 5h", &draft.window)
			widgets.Input(c, "使用百分比上限", "1 至 100，0 为不限制", &draft.used)
		}
		widgets.Input(c, "金额上限（USD）", "0 为不限", &draft.cost)
		widgets.Input(c, "Token 上限", "0 为不限", &draft.tokens)
		widgets.Checked(c, "计入缓存读取", &draft.cacheReads)
		widgets.Area(c, "模型范围   /   留空为全部", &draft.models, 98)
	}, Apply: func(context.Context) (string, error) {
		change := access.Change{Index: &i}
		if !draft.remove {
			var err error
			change.Limit, err = draft.parse(before)
			if err != nil {
				return "", err
			}
		}
		return k.update("limit-key", change)
	}})
}
