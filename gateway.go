package main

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
	_ "github.com/yetone/magpie/plugins/all"
)

type gatewayView struct {
	url, address string
	served       gateway.Served
	busy         int
	counted      bool
	keys         []item
	callers      map[string]caller
}

type caller struct {
	access.Key
	spend budget.Spending
	used  []budget.Status
}

func readGateway(ctx context.Context) (*gatewayView, error) {
	info := &gatewayView{url: gateway.URL(), address: gateway.Addr(), served: gateway.ServedBy(), callers: map[string]caller{}}
	if info.served.Running {
		info.busy, info.counted = gateway.ServedBusy()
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
			info.keys = append(info.keys, item{k.ID, k.Name, k.Masked + "   /   " + enabledText(!k.Off)})
			info.callers[k.ID] = caller{k, spent[i], all[i]}
		}
	}
	return info, nil
}

type localGateway struct {
	server *gateway.Server
	stop   context.CancelFunc
	done   chan struct{}
}

func (d *desktop) startGateway(g *gatewayView) {
	if d.running != nil || g.served.Running {
		return
	}
	d.promptSheet(&sheet{title: "启动本机网关", submit: "启动", body: func(c *ui.Context) {
		keyValue(c, "监听地址", g.address)
		paragraph(c, "使用本机 Magpie 的供应商、密钥和路由设置。退出 Relayouter 后，此网关将关闭。")
	}, apply: func(ctx context.Context) (string, error) {
		if gateway.Addr() != g.address {
			return "", errChanged
		}
		if gateway.Running() {
			return "", fmt.Errorf("已有网关在运行，请刷新页面")
		}
		_, err := pluginrt.Refresh()
		return "", err
	}, success: func(string) {
		ctx, stop := context.WithCancel(d.ctx)
		run := &localGateway{stop: stop, done: make(chan struct{}), server: gateway.New()}
		d.running = run
		d.gatewayFailure = ""
		go func() {
			defer close(run.done)
			err := run.server.ListenAndServe(ctx)
			stop()
			if d.ctx.Err() != nil {
				return
			}
			d.win.Update(func() {
				if d.running != run {
					return
				}
				d.running = nil
				if err != nil && err != context.Canceled {
					d.gatewayFailure = errorText(err)
				} else {
					d.tell("网关已停止")
				}
				loadData(d, &d.gate, true, readGateway)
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
						d.win.Update(func() {
							if d.running == run {
								loadData(d, &d.gate, true, readGateway)
							}
						})
						return
					}
				}
			}
		}()
	}})
}

func (d *desktop) gatewayPage(c *ui.Context, g *gatewayView) {
	if d.sub == "网关密钥" {
		if len(g.keys) == 0 {
			empty(c, "暂无网关密钥")
			button(c, "创建第一把密钥", true, d.createKey)
			return
		}
		d.split(c, &d.keyMenu, "网关密钥", g.keys, nil, func(id string) { d.keyDetail(c, g.callers[id]) })
		return
	}
	state := "未运行"
	if g.served.Running {
		state = "运行中"
	} else if d.running != nil {
		state = "正在启动…"
	}
	addr, _ := url.Parse(g.url)
	host := g.address
	if addr != nil && addr.Hostname() != "" {
		host = addr.Hostname()
	}
	scrollPage(c, "gateway", func() {
		row(c, 129).Gap(24).Children(func() {
			flex(ui.Column(c)).Gap(12).Children(func() {
				label(c, "本机网关     /     "+state, 16, ink)
				label(c, host, 46, ink).LetterSpacing(-2)
			})
			ui.Column(c).AlignItems(ui.End).Gap(9).Children(func() {
				label(c, "OpenAI 兼容地址", 14, body)
				label(c, g.url+"/v1", 19, ink).Font(tokens.Font.Mo).Selectable()
				button(c, "复制地址", false, func() { d.copyText(g.url + "/v1") })
			})
		})
		rule(c)
		row(c, 54).Gap(20).Children(func() {
			if g.served.Running {
				label(c, "Magpie   "+g.served.Version, 15, ink)
				if g.served.Pid > 0 {
					label(c, "PID "+strconv.Itoa(g.served.Pid), 14, body)
				}
				if g.counted {
					label(c, fmt.Sprintf("进行中   %d", g.busy), 14, body)
				}
			} else {
				label(c, "监听地址   "+g.address, 15, body)
			}
			ui.Spacer(c)
			if d.running != nil {
				run := d.running
				button(c, "停止本机网关", false, func() {
					d.confirm("停止本机网关", "停止 Relayouter 启动的网关。正在连接的 Agent 将无法继续发送请求。", "停止", func() error { run.stop(); <-run.done; return nil })
				})
			} else if !g.served.Running {
				button(c, "启动网关", true, func() { d.startGateway(g) })
			} else if g.served.Pid != os.Getpid() {
				label(c, "由其他进程提供服务", 14, body)
			}
		})
		if d.gatewayFailure != "" {
			paragraph(c, d.gatewayFailure)
		}
		rule(c)
		row(c, 53).Children(func() {
			heading(c, "网关密钥")
			ui.Spacer(c)
			button(c, "管理权限与限额", false, func() { d.visit("Gateway", "网关密钥") })
		})
		if len(g.keys) == 0 {
			empty(c, "当前没有为应用分配的密钥")
		} else {
			row(c, 37).Gap(8).PaddingLeft(5).Children(func() {
				flex(label(c, "应用 / 密钥", 13, body))
				for _, s := range []string{"本月请求", "本月费用"} {
					label(c, s, 13, body).Width(106)
				}
				label(c, "操作", 13, body).Width(220)
			})
			rule(c)
		}
		for _, e := range g.keys {
			k := g.callers[e.id]
			row(c.Key(e.id), 59).Gap(8).Children(func() {
				flex(action(c, "密钥 "+e.id, func() { d.keyMenu = collection{selected: e.id}; d.visit("Gateway", "网关密钥") })).Height(52).PaddingX(5).Gap(6).Children(func() {
					flex(ui.Column(c)).Gap(3).Children(func() {
						label(c, k.Name, 15, ink).FontWeight(600).Tooltip(k.Name)
						label(c, k.Masked, 13, body).Font(tokens.Font.Mo)
					})
					icon(c, "next", 16, body)
				})
				label(c, number(k.spend.Month.Calls), 14, ink).Width(106)
				label(c, fmt.Sprintf("$%.2f", k.spend.Month.Cost), 14, ink).Width(106)
				d.gatewayKeyControls(c.Key(e.id), k)
			})
			rule(c)
		}
		sectionLabel(c, "检查接入")
		linkRow(c, "最近请求", "查看请求、状态与耗时", func() { q := d.base(); q.Source = usage.SourceGateway; d.requests(q) })
		linkRow(c, "供应商与模型", "检查上游账号、密钥和可用模型", func() { d.visit("03-Providers", "") })
		linkRow(c, "隐私脱敏", "预览本机脱敏效果", func() { d.visit("Advanced", "脱敏") })
	})
}
func (d *desktop) connectGuide() {
	g := d.gate.data
	if g == nil {
		return
	}
	d.promptSheet(&sheet{title: "接入说明", body: func(c *ui.Context) {
		paragraph(c, "在客户端填写对应的基础地址，使用网关密钥进行认证。点击地址即可复制。")
		for _, v := range [][2]string{
			{"OpenAI", g.url + "/v1"}, {"Anthropic", g.url}, {"Gemini", g.url + "/v1beta"}, {"模型列表", g.url + "/v1/models"},
		} {
			linkRow(c, v[0], v[1], func() { d.copyText(v[1]) })
		}
		sectionLabel(c, "客户端配置")
		linkRow(c, "接入 Agent", "配置本机 Agent", func() { d.dialog = nil; d.visit("Agents", "") })
		linkRow(c, "管理密钥", "创建、轮换与限额", func() { d.dialog = nil; d.visit("Gateway", "网关密钥") })
	}})
}
