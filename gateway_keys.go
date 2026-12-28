package main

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
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *desktop) createKey() {
	var name string
	readOnly := false
	d.promptSheet(&sheet{title: "新建网关密钥", submit: "生成密钥", body: func(c *ui.Context) {
		input(c, "应用名称", "例如 CI Runner", &name)
		checked(c, "只读访问，禁止调用模型", &readOnly)
		paragraph(c, "创建后复制密钥，并在密钥详情中配置模型范围和限额。")
	}, apply: func(context.Context) (string, error) {
		return access.Update("add-key", access.Change{Name: name, ReadOnly: readOnly})
	}, success: func(value string) {
		d.keyMenu = collection{search: access.Masked(value)}
		if d.sub != "网关密钥" {
			d.visit("Gateway", "网关密钥")
		}
		d.showSecret(name, value)
	}})
}
func (d *desktop) showSecret(name, secret string) {
	d.promptSheet(&sheet{title: "保存网关密钥", body: func(c *ui.Context) {
		keyValue(c, "应用", name)
		keyValue(c, "密钥", access.Masked(secret))
		rule(c)
		paragraph(c, "可随时在网关密钥页重新复制。")
		button(c, "复制完整密钥", true, func() { d.copyText(secret) })
	}})
}

func (k caller) update(action string, in access.Change) (string, error) {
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
	return "", errChanged
}

func (d *desktop) gatewayKeyControls(c *ui.Context, k caller) {
	button(c, "复制密钥", false, func() {
		if d.win == nil {
			return
		}
		go func() {
			key, err := k.update("copy-key", access.Change{})
			if d.ctx.Err() != nil {
				return
			}
			d.win.Update(func() {
				if err != nil {
					d.tell(errorText(err))
					return
				}
				d.copyText(key)
			})
		}()
	}).Disabled(d.gate.busy)
	button(c, "请求记录", false, func() {
		d.requests(stats.Query{Period: usage.All, Caller: stats.SessionID("caller", k.ID)})
	})
	on := !k.Off
	ui.Switch(c.Key(k.ID), &on).Label("启用 " + k.Name).Tooltip(switchText(!k.Off) + "密钥").Disabled(d.saving || d.gate.busy).OnChange(func() {
		d.change("已"+switchText(!k.Off)+k.Name, func() error {
			verb := "off-key"
			if k.Off {
				verb = "on-key"
			}
			_, err := k.update(verb, access.Change{})
			return err
		})
	})
}

func (d *desktop) keyDetail(c *ui.Context, k caller) {
	titleRow(c, k.Name, k.Masked+"    /    "+enabledText(!k.Off), func() { d.gatewayKeyControls(c, k) })
	rule(c)
	scrollPage(c, k.ID, func() {
		row(c, 94).Gap(14).Children(func() {
			for _, v := range []struct {
				label string
				spend budget.Spend
			}{
				{"今日", k.spend.Today}, {"本月", k.spend.Month}, {"累计", k.spend.Total},
			} {
				flex(ui.Column(c)).Gap(6).Children(func() {
					label(c, v.label+"   /   "+number(v.spend.Calls)+" 次", 14, body)
					label(c, fmt.Sprintf("$%.2f", v.spend.Cost), 23, ink).FontWeight(600)
					label(c, fmt.Sprintf("%d Token", v.spend.Tokens), 13, body)
				})
			}
		})
		rule(c)
		row(c, 52).Children(func() {
			heading(c, "限额")
			ui.Spacer(c)
			button(c, "＋  添加限额", false, func() { d.editLimit(k, len(k.Limits())) })
		})
		if len(k.used) == 0 {
			keyValue(c, "金额与 Token", "无限额")
		}
		for i, st := range k.used {
			d.budgetLine(c, k, st, i)
		}
		sectionLabel(c, "访问权限")
		if !k.Expires.IsZero() {
			keyValue(c, "有效期", k.Expires.Local().Format("2006-01-02 15:04"))
		}
		d.keyPermissions(c, k)
	})
}

func (d *desktop) keyPermissions(c *ui.Context, k caller) {
	linkRow(c, "应用名称", k.Name, func() {
		d.editText("重命名网关密钥", "应用名称", k.Name, false, func(v string) error {
			_, err := k.update("rename-key", access.Change{Key: k.ID, Name: v})
			return err
		})
	})
	for _, v := range []struct {
		title, action, description string
		values                     []string
	}{
		{"模型范围", "models-key", "每行一个模型、供应商通配符或 group/路由组。留空允许全部模型。", k.Models},
		{"账号范围", "accounts-key", "每行一个 供应商ID/账号ID。留空允许所有账号。", k.Accounts},
		{"MCP 工具", "mcp-key", "每行一个服务或工具。留空使用网关的默认范围。", k.MCP},
	} {
		linkRow(c, v.title, fallback(strings.Join(v.values, "、"), "默认"), func() {
			value := strings.Join(v.values, "\n")
			d.promptSheet(&sheet{title: v.title, body: func(c *ui.Context) {
				paragraph(c, v.description)
				area(c, "授权列表", &value, 266)
			}, apply: func(context.Context) (string, error) {
				in := access.Change{Key: k.ID}
				switch v.action {
				case "models-key":
					in.Models = splitList(value)
				case "accounts-key":
					in.Accounts = splitList(value)
				case "mcp-key":
					in.MCP = splitList(value)
				}
				return k.update(v.action, in)
			}})
		})
	}
	linkRow(c, "并发限制", strconv.Itoa(k.MaxConcurrency), func() {
		count, skip := strconv.Itoa(k.MaxConcurrency), k.NoQueue
		d.promptSheet(&sheet{title: "并发限制", body: func(c *ui.Context) {
			input(c, "同时进行的请求数", "0 为不限", &count)
			checked(c, "超过限制时直接拒绝", &skip)
		}, apply: func(context.Context) (string, error) {
			n, err := strconv.Atoi(strings.TrimSpace(count))
			if err != nil {
				return "", fmt.Errorf("请输入并发请求数")
			}
			return k.update("concurrency-key", access.Change{Key: k.ID, MaxConcurrency: n, NoQueue: &skip})
		}})
	})
	modes := []namedValue{{"", "跟随网关"}, {"on", "开启"}, {"off", "关闭"}}
	row(c, 46).PaddingX(6).Children(func() {
		flex(label(c, "请求脱敏", 14, ink))
		selectValue(c, "请求脱敏", k.Redact, modes, func(mode string) {
			d.change("已更新脱敏模式", func() error {
				_, err := k.update("redact-key", access.Change{Redact: mode})
				return err
			})
		}).Width(170).Disabled(d.saving || d.gate.busy)
	})
	rule(c)
	for _, flag := range []struct {
		title, verb string
		enabled     bool
	}{
		{"只读访问", "access-key", k.ReadOnly}, {"查看订阅额度", "quotas-key", k.Quotas}, {"查看本机全部请求与用量", "usage-key", k.Usage},
	} {
		d.toggle(c, flag.title, flag.enabled, func() error {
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
	linkRow(c, "轮换密钥", "重新生成，旧密钥随即失效", func() {
		d.promptSheet(&sheet{title: "轮换密钥", submit: "生成新密钥", body: func(c *ui.Context) {
			paragraph(c, k.Name+" 的旧密钥将失效，所有使用它的客户端都需要更新。")
		}, apply: func(context.Context) (string, error) {
			return k.update("rotate-key", access.Change{Key: k.ID})
		}, success: func(s string) { d.keyMenu = collection{selected: k.ID}; d.showSecret(k.Name, s) }})
	})
	linkRow(c, "删除密钥", k.Masked, func() {
		d.confirm("删除密钥", "移除 "+k.Name+" 的密钥并终止其访问权限。", "删除", func() error {
			_, err := k.update("remove-key", access.Change{Key: k.ID})
			return err
		})
	})
}

var limitPeriods = []namedValue{
	{"day", "每日"}, {"week", "每周"}, {"month", "每月"}, {"total", "累计"},
	{"days", "按天循环"}, {"hours", "按小时循环"}, {"account", "跟随账号窗口"},
}

func (d *desktop) budgetLine(c *ui.Context, k caller, st budget.Status, i int) {
	row(c, 54).Gap(12).Children(func() {
		label(c, nameOf(limitPeriods, st.Period), 16, ink).FontWeight(650)
		if !st.Reset.IsZero() {
			flex(label(c, "下次重置   "+st.Reset.Local().Format("01/02 15:04"), 13, body))
		} else {
			ui.Spacer(c)
		}
		button(c.Key(i), "调整限额", false, func() { d.editLimit(k, i) })
	})
	if st.Unread != "" {
		paragraph(c, "此限额的用量暂时无法读取")
	}
	bar := func(s string, ratio float64) {
		row(c, 39).Children(func() {
			label(c, s, 18, ink)
			ui.Spacer(c)
			label(c, pct(ratio), 14, body)
		})
		ui.Box(c).FillWidth().Height(12).MarginBottom(18).Background(line).Children(func() {
			ui.Box(c).WidthPercent(float32(100 * min(max(ratio, 0), 1))).FillHeight().Background(ink)
		})
	}
	if st.CostLimit > 0 {
		bar(fmt.Sprintf("$%.2f   /   $%.2f", st.Cost, st.CostLimit), st.Cost/st.CostLimit)
	}
	if st.TokenLimit > 0 {
		bar(fmt.Sprintf("%d   /   %d Token", st.Tokens, st.TokenLimit), float64(st.Tokens)/float64(st.TokenLimit))
	}
	if st.UsedPct > 0 {
		keyValue(c, "账号使用上限", fmt.Sprintf("%d%%", st.UsedPct))
	}
	rule(c)
}

func (d *desktop) editLimit(k caller, i int) {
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
	d.promptSheet(&sheet{title: "调整限额   /   " + k.Name, body: func(c *ui.Context) {
		if i < len(limits) {
			checked(c, "移除此限额", &remove)
		}
		if remove {
			return
		}
		namedChoice(c, "重置周期", &limit.Period, limitPeriods)
		switch limit.Period {
		case "hours", "days":
			input(c, "循环间隔", "正整数", &cycle)
		case "account":
			input(c, "账号", "供应商/账号", &limit.Account)
			input(c, "账号窗口", "例如 5h", &limit.AccountWindow)
			input(c, "使用百分比上限", "1 至 100，0 为不限制", &used)
		}
		input(c, "金额上限（USD）", "0 为不限", &cost)
		input(c, "Token 上限", "0 为不限", &tokens)
		checked(c, "计入缓存读取", &limit.CacheReads)
		area(c, "模型范围   /   留空为全部", &models, 98)
	}, apply: func(context.Context) (string, error) {
		latest, err := access.List()
		if err != nil {
			return "", err
		}
		pos := slices.IndexFunc(latest, func(v access.Key) bool { return v.ID == k.ID })
		if pos < 0 || !reflect.DeepEqual(latest[pos].Limits(), limits) {
			return "", errChanged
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
		v.Models = splitList(models)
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
