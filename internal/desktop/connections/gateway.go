package connections

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/pluginrt"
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

func (d *Manager) startGateway(g *GatewayView) {
	if d.Running != nil || g.Served.Running {
		return
	}
	d.Host.PromptSheet(&core.Sheet{Title: "启动本机网关", Submit: "启动", Body: func(c *ui.Context) {
		widgets.KeyValue(c, "监听地址", g.Address)
		widgets.Paragraph(c, "使用本机 Magpie 的供应商、密钥和路由设置。退出 Relayouter 后，此网关将关闭。")
	}, Apply: func(ctx context.Context) (string, error) {
		if gateway.Addr() != g.Address {
			return "", core.ErrChanged
		}
		if gateway.Running() {
			return "", fmt.Errorf("已有网关在运行，请刷新页面")
		}
		_, err := pluginrt.Refresh()
		return "", err
	}, Success: func(string) {
		ctx, stop := context.WithCancel(d.Ctx)
		run := &core.LocalGateway{Stop: stop, Done: make(chan struct{}), Server: gateway.New()}
		d.Running = run
		d.gatewayFailure = ""
		go func() {
			defer close(run.Done)
			err := run.Server.ListenAndServe(ctx)
			stop()
			if d.Ctx.Err() != nil {
				return
			}
			d.Win.Update(func() {
				if d.Running != run {
					return
				}
				d.Running = nil
				if err != nil && err != context.Canceled {
					d.gatewayFailure = core.ErrorText(err)
				} else {
					d.Tell("网关已停止")
				}
				core.LoadData(d.Runtime, &d.Gate, true, ReadGateway)
			})
		}()
		go func() {
			ticker := time.NewTicker(200 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if gateway.Running() {
						d.Win.Update(func() {
							if d.Running == run {
								core.LoadData(d.Runtime, &d.Gate, true, ReadGateway)
							}
						})
						return
					}
				}
			}
		}()
	}})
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
	state := "未运行"
	if g.Served.Running {
		state = "运行中"
	} else if d.Running != nil {
		state = "正在启动…"
	}
	addr, _ := url.Parse(g.Url)
	host := g.Address
	if addr != nil && addr.Hostname() != "" {
		host = addr.Hostname()
	}
	widgets.ScrollPage(c, "gateway", func() {
		widgets.Row(c, 129).Gap(24).Children(func() {
			widgets.Flex(ui.Column(c)).Gap(12).Children(func() {
				widgets.Label(c, "本机网关     /     "+state, 16, widgets.Ink)
				widgets.Label(c, host, 46, widgets.Ink).LetterSpacing(-2)
			})
			ui.Column(c).AlignItems(ui.End).Gap(9).Children(func() {
				widgets.Label(c, "OpenAI 兼容地址", 14, widgets.Body)
				widgets.Label(c, g.Url+"/v1", 19, widgets.Ink).Font(widgets.Tokens.Font.Mo).Selectable()
				widgets.Button(c, "复制地址", false, func() { d.CopyText(g.Url + "/v1") })
			})
		})
		widgets.Rule(c)
		widgets.Row(c, 54).Gap(20).Children(func() {
			if g.Served.Running {
				widgets.Label(c, "Magpie   "+g.Served.Version, 15, widgets.Ink)
				if g.Served.Pid > 0 {
					widgets.Label(c, "PID "+strconv.Itoa(g.Served.Pid), 14, widgets.Body)
				}
				if g.Counted {
					widgets.Label(c, fmt.Sprintf("进行中   %d", g.busy), 14, widgets.Body)
				}
			} else {
				widgets.Label(c, "监听地址   "+g.Address, 15, widgets.Body)
			}
			ui.Spacer(c)
			if d.Running != nil {
				run := d.Running
				widgets.Button(c, "停止本机网关", false, func() {
					d.Host.Confirm("停止本机网关", "停止 Relayouter 启动的网关。正在连接的 Agent 将无法继续发送请求。", "停止", func() error { run.Stop(); <-run.Done; return nil })
				})
			} else if !g.Served.Running {
				widgets.Button(c, "启动网关", true, func() { d.startGateway(g) })
			} else if g.Served.Pid != os.Getpid() {
				widgets.Label(c, "由其他进程提供服务", 14, widgets.Body)
			}
		})
		if d.gatewayFailure != "" {
			widgets.Paragraph(c, d.gatewayFailure)
		}
		widgets.Rule(c)
		widgets.Row(c, 53).Children(func() {
			widgets.Heading(c, "网关密钥")
			ui.Spacer(c)
			widgets.Button(c, "管理权限与限额", false, func() { d.Host.Visit("Gateway", "网关密钥") })
		})
		if len(g.Keys) == 0 {
			widgets.Empty(c, "当前没有为应用分配的密钥")
		} else {
			widgets.Row(c, 37).Gap(8).PaddingLeft(5).Children(func() {
				widgets.Flex(widgets.Label(c, "应用 / 密钥", 13, widgets.Body))
				for _, s := range []string{"本月请求", "本月费用"} {
					widgets.Label(c, s, 13, widgets.Body).Width(106)
				}
				widgets.Label(c, "操作", 13, widgets.Body).Width(220)
			})
			widgets.Rule(c)
		}
		for _, e := range g.Keys {
			k := g.Callers[e.ID]
			widgets.Row(c.Key(e.ID), 59).Gap(8).Children(func() {
				widgets.Flex(widgets.Action(c, "密钥 "+e.ID, func() { d.keyMenu = core.Collection{Selected: e.ID}; d.Host.Visit("Gateway", "网关密钥") })).Height(52).PaddingX(5).Gap(6).Children(func() {
					widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
						widgets.Label(c, k.Name, 15, widgets.Ink).FontWeight(600).Tooltip(k.Name)
						widgets.Label(c, k.Masked, 13, widgets.Body).Font(widgets.Tokens.Font.Mo)
					})
					widgets.Icon(c, "next", 16, widgets.Body)
				})
				widgets.Label(c, widgets.Number(k.Spend.Month.Calls), 14, widgets.Ink).Width(106)
				widgets.Label(c, fmt.Sprintf("$%.2f", k.Spend.Month.Cost), 14, widgets.Ink).Width(106)
				d.gatewayKeyControls(c.Key(e.ID), k)
			})
			widgets.Rule(c)
		}
		widgets.SectionLabel(c, "检查接入")
		widgets.LinkRow(c, "最近请求", "查看请求、状态与耗时", func() { q := d.Base(); q.Source = usage.SourceGateway; d.Host.Requests(q) })
		widgets.LinkRow(c, "供应商与模型", "检查上游账号、密钥和可用模型", func() { d.Host.Visit("03-Providers", "") })
		widgets.LinkRow(c, "隐私脱敏", "预览本机脱敏效果", func() { d.Host.Visit("Advanced", "脱敏") })
	})
}

func (d *Manager) ConnectGuide() {
	g := d.Gate.Data
	if g == nil {
		return
	}
	d.Host.PromptSheet(&core.Sheet{Title: "接入说明", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "在客户端填写对应的基础地址，使用网关密钥进行认证。点击地址即可复制。")
		for _, v := range [][2]string{
			{"OpenAI", g.Url + "/v1"}, {"Anthropic", g.Url}, {"Gemini", g.Url + "/v1beta"}, {"模型列表", g.Url + "/v1/models"},
		} {
			widgets.LinkRow(c, v[0], v[1], func() { d.CopyText(v[1]) })
		}
		widgets.SectionLabel(c, "客户端配置")
		widgets.LinkRow(c, "接入 Agent", "配置本机 Agent", func() { d.Host.PromptSheet(nil); d.Host.Visit("Agents", "") })
		widgets.LinkRow(c, "管理密钥", "创建、轮换与限额", func() { d.Host.PromptSheet(nil); d.Host.Visit("Gateway", "网关密钥") })
	}})
}
