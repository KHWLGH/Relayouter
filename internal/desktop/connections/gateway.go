package connections

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type GatewayView struct {
	Url, Address string
	Served       gateway.Served
	busy         int
	Counted      bool
	Keys         []widgets.Item
	Callers      map[string]Caller
}

type Caller struct {
	access.Key
	Spend budget.Spending
	Used  []budget.Status
}

func ReadGateway(ctx context.Context) (*GatewayView, error) {
	info := &GatewayView{Url: gateway.URL(), Address: gateway.Addr(), Served: gateway.ServedBy(), Callers: map[string]Caller{}}
	if info.Served.Running {
		info.busy, info.Counted = gateway.ServedBusy()
	}
	keys, err := access.List()
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(keys) > 0 {
		all, spent := budget.AllWithSpend(keys, time.Now())
		for i, k := range keys {
			info.Keys = append(info.Keys, widgets.Item{ID: k.ID, Name: k.Name, Note: k.Masked + "   /   " + widgets.EnabledText(!k.Off)})
			info.Callers[k.ID] = Caller{k, spent[i], all[i]}
		}
	}
	return info, nil
}

func (d *Manager) GatewayPage(c *ui.Context, g *GatewayView) {
	if d.Sub == "网关密钥" {
		if len(g.Keys) == 0 {
			widgets.Empty(c, "暂无网关密钥")
			widgets.Button(c, "创建第一把密钥", true, d.CreateKey)
			return
		}
		d.Split(c, &d.keyMenu, "网关密钥", g.Keys, nil, func(id string) { d.keyDetail(c, g.Callers[id]) })
		return
	}
	widgets.ScrollPage(c, "gateway", func() {
		d.gatewaySummary(c, g)
		if d.GatewayFailure != "" && !g.Served.Running {
			widgets.Paragraph(c, d.GatewayFailure)
			if d.GatewayRetrying {
				widgets.Row(c, 39).Gap(10).Children(func() {
					widgets.Flex(widgets.Label(c, "每 15 秒检查一次，端口释放后自动启动", 13, widgets.Body))
					widgets.Button(c, "取消重试", false, d.Host.StopGateway).Disabled(d.GatewayBusy || d.Saving)
				})
			}
		}
		d.endpoints(c, g)
		widgets.Row(c, 50).Gap(8).Children(func() {
			widgets.Icon(c, "网关密钥", 17, widgets.Ink)
			widgets.Heading(c, "网关密钥")
			widgets.Label(c, strconv.Itoa(len(g.Keys)), 13, widgets.Body)
			ui.Spacer(c)
			widgets.IconButton(c, "Advanced", "权限与限额", false, func() { d.Host.Visit("Gateway", "网关密钥") })
		})
		if len(g.Keys) == 0 {
			widgets.Row(c, 44).Children(func() {
				widgets.Label(c, "还没有为应用分配密钥", 14, widgets.Body)
				ui.Spacer(c)
				widgets.IconButton(c, "plus", "创建第一把密钥", false, d.CreateKey)
			})
		} else {
			widgets.Row(c, 30).Gap(8).PaddingX(5).Children(func() {
				widgets.Flex(widgets.Label(c, "应用 / 密钥", 13, widgets.Body))
				if d.ContentWidth >= 800 {
					widgets.Label(c, "今日请求", 13, widgets.Body).Width(92)
					widgets.Label(c, "本月 Token", 13, widgets.Body).Width(102)
				}
				widgets.Label(c, "本月请求", 13, widgets.Body).Width(85)
				widgets.Label(c, "本月费用", 13, widgets.Body).Width(96)
				if d.ContentWidth >= 600 {
					widgets.Label(c, "额度使用", 13, widgets.Body).Width(108)
				}
				widgets.Label(c, "操作", 13, widgets.Body).Width(108)
			})
		}
		widgets.Rule(c)
		for _, e := range g.Keys {
			k := g.Callers[e.ID]
			widgets.Row(c.Key(e.ID), 55).Gap(8).PaddingX(5).Children(func() {
				widgets.Flex(widgets.Action(c, "密钥 "+e.ID, func() { d.keyMenu = core.Collection{Selected: e.ID}; d.Host.Visit("Gateway", "网关密钥") })).Height(52).PaddingX(5).Gap(6).Children(func() {
					widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
						widgets.Tip(c, widgets.Label(c, k.Name, 15, widgets.Ink).FontWeight(600), k.Name)
						widgets.Label(c, k.Masked, 13, widgets.Body).Font(widgets.Tokens.Font.Mo)
					})
					widgets.Icon(c, "next", 16, widgets.Body)
				})
				if d.ContentWidth >= 800 {
					widgets.Label(c, widgets.Number(k.Spend.Today.Calls), 14, widgets.Ink).Width(92)
					widgets.Label(c, widgets.ShortNum(int(k.Spend.Month.Tokens)), 14, widgets.Ink).Width(102)
				}
				widgets.Label(c, widgets.Number(k.Spend.Month.Calls), 14, widgets.Ink).Width(85)
				widgets.Label(c, fmt.Sprintf("$%.2f", k.Spend.Month.Cost), 14, widgets.Ink).Width(96)
				if d.ContentWidth >= 600 {
					budgetUsage(c, k)
				}
				d.gatewayKeyControls(c.Key(e.ID), k)
			})
			widgets.Rule(c)
		}
		widgets.Row(c, 52).Gap(7).Children(func() {
			widgets.IconButton(c, "02-Requests", "最近请求", false, func() { q := d.Base(); q.Source = usage.SourceGateway; d.Host.Requests(q) })
			widgets.IconButton(c, "Agents", "接入 Agent", false, func() { d.Host.Visit("Agents", "") })
			widgets.IconButton(c, "03-Providers", "供应商与模型", false, func() { d.Host.Visit("03-Providers", "") })
			widgets.IconButton(c, "脱敏记录", "隐私脱敏", false, func() { d.Host.Visit("Advanced", "脱敏") })
		})
	})
}

func (d *Manager) gatewaySummary(c *ui.Context, g *GatewayView) {
	state := "网关未运行"
	switch {
	case d.GatewayBusy && d.Running != nil:
		state = "网关正在停止"
	case d.GatewayBusy:
		state = "正在检查网关"
	case d.Running != nil:
		state = "内置网关运行中"
	case g.Served.Running:
		state = "外部网关运行中"
	case d.GatewayFailure != "":
		state = "网关启动失败"
	}
	widgets.Row(c, 68).Gap(11).Children(func() {
		ui.Box(c).Size(38, 38).Radius(10).Background(widgets.Ink).Center().Children(func() {
			widgets.Icon(c, "Gateway", 22, widgets.Reverse)
		})
		widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
			widgets.Label(c, state, 16, widgets.Ink).FontWeight(650)
			details := g.Address
			if g.Served.Running {
				details += "   ·   Magpie " + g.Served.Version
				if g.Served.Pid > 0 {
					details += "   ·   PID " + strconv.Itoa(g.Served.Pid)
				}
			}
			widgets.Tip(c, widgets.Label(c, details, 12, widgets.Body), details)
		})
		if g.Counted && g.Served.Running {
			widgets.Label(c, fmt.Sprintf("进行中  %d", g.busy), 13, widgets.Body)
		}
		switch {
		case os.Getenv("MAGPIE_ADDR") != "":
			widgets.Tip(c, widgets.IconAction(c, "details", "网关地址来源", func() { d.Tell("地址由 MAGPIE_ADDR 环境变量指定") }), "地址由 MAGPIE_ADDR 环境变量指定")
		case !g.Served.Running || d.Running != nil:
			change := func() { d.editGatewayPort(g) }
			if d.ContentWidth > 700 || d.GatewayFailure != "" {
				widgets.IconButton(c, "edit", "更改端口", false, change).Disabled(d.GatewayBusy || d.Saving)
			} else {
				widgets.Quick(c, "edit", "更改端口", change).Disabled(d.GatewayBusy || d.Saving)
			}
		}
		widgets.Quick(c, "请求路由", "查看请求路由", func() { d.Host.Visit("02-Requests", "请求路由") })
		if d.Running != nil {
			widgets.IconButton(c, "stop", "停止网关", false, d.Host.StopGateway).Disabled(d.GatewayBusy || d.Saving)
		} else if !g.Served.Running {
			start := "启动网关"
			if d.GatewayFailure != "" {
				start = "立即重试"
			}
			widgets.IconButton(c, "start", start, true, d.Host.StartGateway).Disabled(d.GatewayBusy || d.Saving)
		}
	})
}

func (g *GatewayView) endpoints() [][2]string {
	return [][2]string{{"OpenAI", g.Url + "/v1"}, {"Anthropic", g.Url}, {"Gemini", g.Url + "/v1beta"}, {"模型列表", g.Url + "/v1/models"}}
}

func (d *Manager) endpoints(c *ui.Context, g *GatewayView) {
	items := g.endpoints()
	columns := 2
	if d.ContentWidth >= 1040 {
		columns = 4
	}
	for start := 0; start < len(items); start += columns {
		widgets.Row(c, 60).Gap(8).PaddingBottom(6).Children(func() {
			for _, item := range items[start : start+columns] {
				name, addr := item[0], item[1]
				b := widgets.Tip(c, widgets.Flex(widgets.Action(c, "复制 "+name+" 地址", func() { d.CopyText(addr) })).Height(54).Gap(6).PaddingX(12).Radius(7), "复制 "+addr)
				if !b.Hovered() {
					b.Background(widgets.Soft)
				}
				b.Children(func() {
					widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
						widgets.Label(c, name, 13, widgets.Ink).FontWeight(650)
						widgets.Label(c, addr, 12, widgets.Body).Font(widgets.Tokens.Font.Mo)
					})
					widgets.Icon(c, "copy", 15, widgets.Body)
				})
			}
		})
	}
}

func budgetUsage(c *ui.Context, k Caller) {
	var ratio float64
	limited := false
	for _, s := range k.Used {
		if s.CostLimit > 0 {
			limited = true
			ratio = max(ratio, s.Cost/s.CostLimit)
		}
		if s.TokenLimit > 0 {
			limited = true
			ratio = max(ratio, float64(s.Tokens)/float64(s.TokenLimit))
		}
	}
	ui.Column(c).Width(108).Gap(4).Children(func() {
		if !limited {
			widgets.Label(c, "无限额", 13, widgets.Body)
			return
		}
		widgets.Tip(c, widgets.Label(c, widgets.Pct(ratio), 12, widgets.Ink), "各项限额中最高的使用比例")
		widgets.Meter(c, ratio, 3)
	})
}

func (d *Manager) ConnectGuide() {
	g := d.Gate.Data
	if g == nil {
		return
	}
	d.Host.PromptSheet(&core.Sheet{Title: "接入说明", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "在客户端填写对应的基础地址，使用网关密钥进行认证。点击地址即可复制。")
		for _, v := range g.endpoints() {
			widgets.LinkRow(c, v[0], v[1], func() { d.CopyText(v[1]) })
		}
		widgets.SectionLabel(c, "客户端配置")
		widgets.LinkRow(c, "接入 Agent", "配置本机 Agent", func() { d.Host.PromptSheet(nil); d.Host.Visit("Agents", "") })
		widgets.LinkRow(c, "管理密钥", "创建、轮换与限额", func() { d.Host.PromptSheet(nil); d.Host.Visit("Gateway", "网关密钥") })
	}})
}
