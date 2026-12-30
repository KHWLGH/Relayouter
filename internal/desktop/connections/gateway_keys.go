package connections

import (
	"context"
	"fmt"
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
	widgets.Tip(c, widgets.Switch(c.Key(k.ID), &on).Label("启用 "+k.Name), tip).Disabled(d.Saving || d.Gate.Busy).OnChange(func() {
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
	widgets.TitleRow(c, k.Name, k.status()+" · "+k.Masked, func() { d.gatewayKeyControls(c, k) })
	gatewayKeyValue(c, k, nil)
	widgets.Rule(c)
	widgets.ScrollPage(c, k.ID, func() {
		widgets.Row(c, 94).Gap(14).Children(func() {
			for _, v := range []struct {
				label string
				spend budget.Spend
			}{
				{"今日", k.Spend.Today}, {"本月", k.Spend.Month}, {"累计", k.Spend.Total},
			} {
				widgets.Flex(ui.Column(c)).Gap(6).Children(func() {
					widgets.Label(c, v.label+"   /   "+widgets.Number(v.spend.Calls)+" 次", 14, widgets.Body)
					widgets.Label(c, fmt.Sprintf("$%.2f", v.spend.Cost), 23, widgets.Ink).FontWeight(600)
					widgets.Label(c, fmt.Sprintf("%d Token", v.spend.Tokens), 13, widgets.Body)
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
	d.Host.Confirm("删除网关密钥", "删除 "+k.Name+" 的密钥 "+k.Masked+" 并终止其访问权限。", "删除", func() error {
		_, err := k.update("remove-key", access.Change{})
		return err
	})
}

var limitPeriods = []widgets.NamedValue{
	{Value: "day", Name: "每日"}, {Value: "week", Name: "每周"}, {Value: "month", Name: "每月"}, {Value: "total", Name: "累计"},
	{Value: "days", Name: "按天循环"}, {Value: "hours", Name: "按小时循环"}, {Value: "account", Name: "跟随账号窗口"},
}

func (d *Manager) budgetLine(c *ui.Context, k Caller, st budget.Status, i int) {
	widgets.Row(c, 54).Gap(12).Children(func() {
		widgets.Label(c, widgets.NameOf(limitPeriods, st.Period), 16, widgets.Ink).FontWeight(650)
		if !st.Reset.IsZero() {
			widgets.Flex(widgets.Label(c, "下次重置   "+st.Reset.Local().Format("01/02 15:04"), 13, widgets.Body))
		} else {
			ui.Spacer(c)
		}
		widgets.Button(c.Key(i), "调整限额", false, func() { d.editLimit(k, i) })
	})
	if st.Unread != "" {
		widgets.Paragraph(c, "此限额的用量暂时无法读取")
	}
	bar := func(s string, ratio float64) {
		widgets.Row(c, 39).Children(func() {
			widgets.Label(c, s, 18, widgets.Ink)
			ui.Spacer(c)
			widgets.Label(c, widgets.Pct(ratio), 14, widgets.Body)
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

func (d *Manager) editLimit(k Caller, i int) {
	limits := k.Limits()
	before := access.Limit{Period: "month"}
	if i < len(limits) {
		before = *limits[i]
	}
	limit := before
	cost := strconv.FormatFloat(limit.Cost, 'f', -1, 64)
	tokens := strconv.FormatInt(limit.Tokens, 10)
	models := strings.Join(limit.Models, "\n")
	cycle := strconv.Itoa(max(1, limit.Days, limit.Hours))
	used := strconv.Itoa(limit.UsedPct)
	remove := false
	d.Host.PromptSheet(&core.Sheet{Title: "调整限额   /   " + k.Name, Body: func(c *ui.Context) {
		k.sharedNote(c)
		if i < len(limits) {
			widgets.Checked(c, "移除此限额", &remove)
		}
		if remove {
			return
		}
		widgets.NamedChoice(c, "重置周期", &limit.Period, limitPeriods)
		switch limit.Period {
		case "hours", "days":
			widgets.Input(c, "循环间隔", "正整数", &cycle)
		case "account":
			widgets.Input(c, "账号", "供应商/账号", &limit.Account)
			widgets.Input(c, "账号窗口", "例如 5h", &limit.AccountWindow)
			widgets.Input(c, "使用百分比上限", "1 至 100，0 为不限制", &used)
		}
		widgets.Input(c, "金额上限（USD）", "0 为不限", &cost)
		widgets.Input(c, "Token 上限", "0 为不限", &tokens)
		widgets.Checked(c, "计入缓存读取", &limit.CacheReads)
		widgets.Area(c, "模型范围   /   留空为全部", &models, 98)
	}, Apply: func(context.Context) (string, error) {
		change := access.Change{Index: &i}
		if remove {
			return k.update("limit-key", change)
		}
		var err error
		v := limit
		v.Cost, err = strconv.ParseFloat(strings.TrimSpace(cost), 64)
		if err != nil {
			return "", fmt.Errorf("金额格式有误")
		}
		v.Tokens, err = strconv.ParseInt(strings.TrimSpace(tokens), 10, 64)
		if err != nil {
			return "", fmt.Errorf("Token 上限需要填写整数")
		}
		v.Models = widgets.SplitList(models)
		if v.Period != "month" {
			v.Monthly = nil
		}
		v.UsedPct = 0
		switch v.Period {
		case "hours":
			v.Hours, err = strconv.Atoi(cycle)
		case "days":
			v.Days, err = strconv.Atoi(cycle)
		case "account":
			v.UsedPct, err = strconv.Atoi(used)
		}
		if err != nil || !v.Limited() {
			return "", fmt.Errorf("请填写有效的周期和至少一项正数上限")
		}
		change.Limit = &v
		return k.update("limit-key", change)
	}})
}
