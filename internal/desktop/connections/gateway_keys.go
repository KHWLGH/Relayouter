package connections

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *Manager) CreateKey() {
	var name string
	readOnly := false
	d.Host.PromptSheet(&core.Sheet{Title: "新建网关密钥", Submit: "生成密钥", Body: func(c *ui.Context) {
		widgets.Input(c, "应用名称", "例如 CI Runner", &name)
		widgets.Checked(c, "只读访问，禁止调用模型", &readOnly)
		widgets.Paragraph(c, "创建后复制密钥，并在密钥详情中配置模型范围和限额。")
	}, Apply: func(context.Context) (string, error) {
		return access.Update("add-key", access.Change{Name: name, ReadOnly: readOnly})
	}, Success: func(value string) {
		d.keyMenu = core.Collection{Search: access.Masked(value)}
		if d.Sub != "网关密钥" {
			d.Host.Visit("Gateway", "网关密钥")
		}
		d.showSecret(name, value)
	}})
}

func (d *Manager) showSecret(name, secret string) {
	d.Host.PromptSheet(&core.Sheet{Title: "保存网关密钥", Body: func(c *ui.Context) {
		widgets.KeyValue(c, "应用", name)
		widgets.KeyValue(c, "密钥", access.Masked(secret))
		widgets.Rule(c)
		widgets.Paragraph(c, "可随时在网关密钥页重新复制。")
		widgets.Button(c, "复制完整密钥", true, func() { d.CopyText(secret) })
	}})
}

func (k Caller) update(action string, in access.Change) (string, error) {
	list, err := access.List()
	if err != nil {
		return "", err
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
	copyKey := func() {
		if d.Win == nil {
			return
		}
		go func() {
			key, err := k.update("copy-key", access.Change{})
			if d.Ctx.Err() != nil {
				return
			}
			d.Win.Update(func() {
				if err != nil {
					d.Tell(core.ErrorText(err))
					return
				}
				d.CopyText(key)
			})
		}()
	}
	requests := func() {
		d.Host.Requests(stats.Query{Period: usage.All, Caller: stats.SessionID("caller", k.ID)})
	}
	if d.Sub == "网关密钥" {
		widgets.IconButton(c, "copy", "复制密钥", false, copyKey).Disabled(d.Gate.Busy)
		widgets.Quick(c, "02-Requests", "请求记录", requests)
		widgets.Quick(c, "trash", "删除网关密钥 "+k.Name, func() { d.confirmGatewayKeyRemoval(k) }).Disabled(d.Saving || d.Gate.Busy)
	} else {
		widgets.Quick(c, "copy", "复制密钥 "+k.Name, copyKey).Disabled(d.Gate.Busy)
		widgets.Quick(c, "02-Requests", "请求记录 "+k.Name, requests)
	}
	on := !k.Off
	widgets.Tip(c, ui.Switch(c.Key(k.ID), &on).Label("启用 "+k.Name), widgets.SwitchText(!k.Off)+"密钥").Disabled(d.Saving || d.Gate.Busy).OnChange(func() {
		d.Host.Change("已"+widgets.SwitchText(!k.Off)+k.Name, func() error {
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
	widgets.TitleRow(c, k.Name, k.Masked+"    /    "+widgets.EnabledText(!k.Off), func() { d.gatewayKeyControls(c, k) })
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
		widgets.Row(c, 52).Children(func() {
			widgets.Heading(c, "限额")
			ui.Spacer(c)
			widgets.Button(c, "＋  添加限额", false, func() { d.editLimit(k, len(k.Limits())) })
		})
		if len(k.Used) == 0 {
			widgets.KeyValue(c, "金额与 Token", "无限额")
		}
		for i, st := range k.Used {
			d.budgetLine(c, k, st, i)
		}
		widgets.SectionLabel(c, "访问权限")
		if !k.Expires.IsZero() {
			widgets.KeyValue(c, "有效期", k.Expires.Local().Format("2006-01-02 15:04"))
		}
		d.keyPermissions(c, k)
	})
}

func (d *Manager) keyPermissions(c *ui.Context, k Caller) {
	if k.Group != "" {
		widgets.KeyValue(c, "共享规则的密钥组", k.Group)
	}
	widgets.LinkRow(c, "应用名称", k.Name, func() {
		d.Host.EditText("重命名网关密钥", "应用名称", k.Name, false, func(v string) error {
			_, err := k.update("rename-key", access.Change{Key: k.ID, Name: v})
			return err
		})
	})
	widgets.LinkRow(c, "模型范围", modelScopeSummary(k), func() { d.editKeyScope(k, false) })
	widgets.LinkRow(c, "账号范围", accountScopeSummary(k.Accounts), func() { d.editKeyScope(k, true) })
	names := "使用原模型 ID"
	if len(k.Aliases) != 0 {
		names = fmt.Sprintf("已设置 %d 个", len(k.Aliases))
	}
	widgets.LinkRow(c, "模型别名", names, func() { d.editKeyAliases(k) })
	widgets.LinkRow(c, "MCP 工具", widgets.Fallback(strings.Join(k.MCP, "、"), "默认"), func() {
		value := strings.Join(k.MCP, "\n")
		d.Host.PromptSheet(&core.Sheet{Title: "MCP 工具", Body: func(c *ui.Context) {
			widgets.Paragraph(c, "每行一个服务或工具。留空允许全部，单独填写 - 禁用全部 MCP 工具。")
			widgets.Area(c, "授权列表", &value, 266)
		}, Apply: func(context.Context) (string, error) {
			return k.update("mcp-key", access.Change{MCP: widgets.SplitList(value)})
		}})
	})
	widgets.LinkRow(c, "并发限制", strconv.Itoa(k.MaxConcurrency), func() {
		count, skip := strconv.Itoa(k.MaxConcurrency), k.NoQueue
		d.Host.PromptSheet(&core.Sheet{Title: "并发限制", Body: func(c *ui.Context) {
			widgets.Input(c, "同时进行的请求数", "0 为不限", &count)
			widgets.Checked(c, "超过限制时直接拒绝", &skip)
		}, Apply: func(context.Context) (string, error) {
			n, err := strconv.Atoi(strings.TrimSpace(count))
			if err != nil {
				return "", fmt.Errorf("请输入并发请求数")
			}
			return k.update("concurrency-key", access.Change{Key: k.ID, MaxConcurrency: n, NoQueue: &skip})
		}})
	})
	modes := []widgets.NamedValue{{Value: "", Name: "跟随网关"}, {Value: "on", Name: "开启"}, {Value: "off", Name: "关闭"}}
	widgets.Row(c, 46).PaddingX(6).Children(func() {
		widgets.Flex(widgets.Label(c, "请求脱敏", 14, widgets.Ink))
		widgets.ChoiceBar(c, "请求脱敏", k.Redact, modes, d.Saving || d.Gate.Busy, func(mode string) {
			d.Host.Change("已更新脱敏模式", func() error {
				_, err := k.update("redact-key", access.Change{Redact: mode})
				return err
			})
		})
	})
	widgets.Rule(c)
	for _, flag := range []struct {
		title, verb string
		enabled     bool
	}{
		{"只读访问", "access-key", k.ReadOnly}, {"查看订阅额度", "quotas-key", k.Quotas}, {"查看本机全部请求与用量", "usage-key", k.Usage},
	} {
		d.Host.Toggle(c, flag.title, flag.enabled, func() error {
			in := access.Change{ReadOnly: k.ReadOnly, Quotas: k.Quotas, Usage: k.Usage, Browser: k.Browser}
			switch flag.verb {
			case "access-key":
				in.ReadOnly = !k.ReadOnly
			case "quotas-key":
				in.Quotas = !k.Quotas
			case "usage-key":
				in.Usage = !k.Usage
			}
			_, err := k.update(flag.verb, in)
			return err
		})
	}
	widgets.LinkRow(c, "轮换密钥", "重新生成，旧密钥随即失效", func() {
		d.Host.PromptSheet(&core.Sheet{Title: "轮换密钥", Submit: "生成新密钥", Body: func(c *ui.Context) {
			widgets.Paragraph(c, k.Name+" 的旧密钥将失效，所有使用它的客户端都需要更新。")
		}, Apply: func(context.Context) (string, error) {
			return k.update("rotate-key", access.Change{Key: k.ID})
		}, Success: func(s string) { d.keyMenu = core.Collection{Selected: k.ID}; d.showSecret(k.Name, s) }})
	})
	widgets.LinkRow(c, "删除密钥", k.Masked, func() { d.confirmGatewayKeyRemoval(k) })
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
		latest, err := access.List()
		if err != nil {
			return "", err
		}
		pos := slices.IndexFunc(latest, func(v access.Key) bool { return v.ID == k.ID })
		if pos < 0 || !reflect.DeepEqual(latest[pos].Limits(), limits) {
			return "", core.ErrChanged
		}
		change := access.Change{Key: k.ID, Index: &i}
		if remove {
			return access.Update("limit-key", change)
		}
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
		return access.Update("limit-key", change)
	}})
}
