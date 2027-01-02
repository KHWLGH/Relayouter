package connections

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/datadir"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type GatewayView struct {
	Url, Address string
	Listening    string
	LAN          bool
	LANURLs      []string
	LocalKey     bool
	MTLS         bool
	Served       gateway.Served
	busy         int
	Counted      bool
	Keys         []widgets.Item
	Callers      map[string]Caller
	nextExpiry   time.Time
}

type Caller struct {
	access.Key
	Spend         budget.Spending
	Used          []budget.Status
	issuerIssue   string
	storeModified int64
	heldModels    []string
}

func (k Caller) expired() bool {
	return !k.Expires.IsZero() && !access.Now().Before(k.Expires)
}

func (k Caller) status() string {
	if k.expired() {
		return "已过期"
	}
	if !k.Off && k.issuerIssue != "" {
		return k.issuerIssue
	}
	return widgets.EnabledText(!k.Off)
}

func (k Caller) checkIssuer(callers map[string]Caller) string {
	if k.Issuer == "" || k.Off || k.expired() {
		return ""
	}
	parent, ok := callers[k.Issuer]
	switch {
	case !ok:
		return "签发密钥已删除"
	case parent.Off:
		return "签发密钥停用中"
	case !access.On(k.ID):
		// Only the access store can verify an issuer rotation and the
		// intersection of both scopes. List deliberately omits secrets.
		return "签发授权失效"
	}
	return ""
}

func (k Caller) menuItem() widgets.Item {
	return k.keyItem(func(s string) string { return s })
}

func (k Caller) keyItem(text func(string) string) widgets.Item {
	kind := gatewayNormal
	switch {
	case k.Browser: // Extension keys also carry ReadOnly for compatibility.
		kind = gatewayBrowser
	case k.defaultKey():
		kind = "默认共享"
	case k.ReadOnly:
		kind = gatewayReadOnly
	}
	if k.issued() {
		kind = "临时" + kind
	}
	item := widgets.Item{ID: k.ID, Name: k.Name, Note: text(kind)}
	// At minimum width the list is 152 px. Keep the disabled state and
	// type ahead of either user-supplied label, both of which may elide.
	if k.Off || k.expired() || k.issuerIssue != "" {
		item.Name = text(k.status()) + "  " + k.Name
	}
	if extra := widgets.Fallback(k.sharedGroup(), k.Masked); extra != "" {
		item.Note += "  " + extra
	}
	return item
}

func (g *GatewayView) filterKeys(query string) []widgets.Item {
	if query == "" && i18n.Lang() == "zh" {
		return g.Keys
	}
	var filtered []widgets.Item
	for _, item := range g.Keys {
		k := g.Callers[item.ID]
		row := k.keyItem(i18n.T)
		if query == "" || widgets.Matches(query, item.ID, item.Name, item.Note, row.Name, row.Note, k.Masked, k.status(), i18n.T(k.status()), widgets.Fallback(k.sharedGroup(), "不分组")) {
			filtered = append(filtered, row)
		}
	}
	return filtered
}

func ReadGateway(ctx context.Context) (*GatewayView, error) {
	s, err := settings.LoadChecked()
	if err != nil {
		return nil, err
	}
	info := &GatewayView{
		Url: gateway.URL(), Address: gateway.Addr(), LAN: s.LAN || gateway.OnNetwork(),
		LocalKey: s.LocalKey, MTLS: s.MTLS, Callers: map[string]Caller{},
	}
	if !validGatewayBase(info.Url) {
		return nil, errors.New("网关地址无效，请检查 MAGPIE_ADDR")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info.Served = gateway.ServedAt(info.Url)
	if datadir.Independent() && info.Served.Pid != os.Getpid() {
		info.Served = gateway.Served{}
	}
	if info.Served.Running {
		// Only use the listener record belonging to the process and port
		// that answered. A previous gateway may have left its file behind.
		if l, ok := gateway.ReadListening(); ok && l.Pid == info.Served.Pid {
			host, port, err := net.SplitHostPort(l.Addr)
			if ip := net.ParseIP(host); err == nil && ip != nil && port == gateway.Port() {
				info.Listening = l.Addr
				info.LAN = !ip.IsLoopback()
			}
		}
		info.busy, info.Counted = gateway.ServedBusy()
	}
	if info.LAN {
		for _, base := range gateway.LANURLs() {
			if validGatewayBase(base) && base != info.Url {
				info.LANURLs = append(info.LANURLs, base)
			}
		}
	}
	modified := keyStoreModified()
	keys, err := access.List()
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(keys) > 0 {
		if modified != keyStoreModified() {
			return nil, core.ErrChanged
		}
		all, spent := budget.AllWithSpend(keys, time.Now())
		now := access.Now()
		for i, k := range keys {
			caller := Caller{Key: k, Spend: spent[i], Used: all[i], storeModified: modified}
			if len(k.Models) > 0 && len(k.Accounts) > 0 {
				caller.heldModels = access.HeldModels(k.Models, access.ExpandGroups(k.Accounts))
			}
			info.Callers[k.ID] = caller
			if k.Expires.After(now) && (info.nextExpiry.IsZero() || k.Expires.Before(info.nextExpiry)) {
				info.nextExpiry = k.Expires
			}
		}
		for _, k := range keys {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			caller := info.Callers[k.ID]
			caller.issuerIssue = caller.checkIssuer(info.Callers)
			info.Keys = append(info.Keys, caller.menuItem())
			info.Callers[k.ID] = caller
		}
	}
	return info, nil
}

func (d *Manager) OpenGatewayKey(id string) {
	d.keyMenu = core.Collection{Selected: id}
	d.Host.Visit("Gateway", "网关密钥")
}

func (d *Manager) GatewayPage(c *ui.Context, g *GatewayView) {
	if d.Sub == "模型列表" {
		d.gatewayModelPanel(c, g)
		return
	}
	if !g.nextExpiry.IsZero() {
		if left := g.nextExpiry.Sub(access.Now()); left > 0 {
			c.After(left)
		} else if !d.Gate.Busy && !d.Saving && d.Gate.Issue == "" {
			d.Host.FetchSection(true)
		}
	}
	if d.Sub == "网关密钥" {
		if len(g.Keys) == 0 {
			widgets.Empty(c, "暂无网关密钥")
			widgets.Button(c, "创建第一把密钥", true, d.CreateKey)
			return
		}
		d.SplitFiltered(c, &d.keyMenu, "网关密钥", g.filterKeys, nil, func(id string) {
			if k, ok := g.Callers[id]; ok {
				d.keyDetail(c, k)
			}
		})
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
		d.gatewayNetwork(c, g)
		d.endpoints(c, g)
		widgets.Row(c, 42).Gap(8).Children(func() {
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
			widgets.Row(c, 27).Gap(8).PaddingX(5).Children(func() {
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
			e = k.keyItem(i18n.T)
			widgets.Row(c.Key(e.ID), 49).Gap(8).PaddingX(5).Children(func() {
				widgets.Flex(widgets.Action(c, "密钥 "+e.ID, func() { d.OpenGatewayKey(e.ID) })).Height(47).PaddingX(9).Gap(6).Children(func() {
					widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
						widgets.RawTip(c, widgets.RawLabel(c, e.Name, 15, widgets.Ink).FontWeight(600), e.Name)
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
		})
	})
}

func (d *Manager) gatewaySummary(c *ui.Context, g *GatewayView) {
	state := "网关未运行"
	icon := "Gateway"
	switch {
	case d.GatewayBusy && d.Running != nil:
		state = "网关正在停止"
	case d.GatewayBusy:
		state = "正在检查网关"
	case d.Running != nil:
		state = "内置网关运行中"
	case g.Served.Running:
		state = "外部网关运行中"
		if g.Served.Serves == "relayouter" {
			state = "由另一实例提供网关"
		}
	case d.GatewayFailure != "":
		state = "网关启动失败"
		icon = "wire-break"
	default:
		icon = "signal-off"
	}
	widgets.Row(c, 58).Gap(9).Children(func() {
		ui.Box(c).Size(38, 38).Center().Children(func() {
			widgets.Icon(c, icon, 30, widgets.Ink)
		})
		widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
			widgets.Label(c, state, 16, widgets.Ink).FontWeight(650)
			details := i18n.T("配置地址") + "   " + g.Address
			if g.Listening != "" {
				details = i18n.T("监听地址") + "   " + g.Listening
			} else if g.Served.Running {
				details = i18n.T("接入地址") + "   " + g.Address
			}
			if g.Served.Version != "" {
				details += "    " + i18n.T("内核") + " " + g.Served.Version
			}
			if g.Served.Pid > 0 {
				details += "    PID " + strconv.Itoa(g.Served.Pid)
			}
			widgets.Tip(c, widgets.Label(c, details, 12, widgets.Body), details)
		})
		if g.Counted && g.Served.Running && d.ContentWidth >= 600 {
			widgets.Label(c, i18n.F("进行中  %d", g.busy), 13, widgets.Body)
		}
		widgets.IconButton(c, "clock", "最近调用", false, d.Host.OpenRecentCalls)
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

func (d *Manager) gatewayNetwork(c *ui.Context, g *GatewayView) {
	widgets.Row(c, 40).PaddingBottom(6).Gap(9).Children(func() {
		shared := g.LAN
		reason := ""
		switch {
		case os.Getenv("MAGPIE_ADDR") != "":
			reason = "由 MAGPIE_ADDR 指定"
		case d.Running == nil && g.Served.Running:
			reason = "由外部网关管理"
		case d.Running == nil || d.Running.Server == nil:
			reason = "启动内置网关后可更改"
		}
		widgets.Label(c, "局域网共享", 14, widgets.Ink).FontWeight(600)
		toggle := widgets.Switch(c.Key("局域网共享"), &shared).Label(i18n.T("局域网共享"))
		widgets.Tip(c, toggle, widgets.Fallback(reason, "更改网关监听范围")).Disabled(reason != "" || d.GatewayBusy || d.Saving || d.Gate.Busy).OnChange(d.EditGatewayLAN)
		if g.LAN && len(g.LANURLs) > 0 {
			base := g.LANURLs[0]
			widgets.Tip(c, widgets.Flex(widgets.TextAction(c, "复制共享地址", func() { d.CopyText(base) })).Gap(6).Height(32), base).Children(func() {
				widgets.Label(c, gatewayURLLabel(base), 13, widgets.Body)
				widgets.Flex(widgets.Label(c, base, 13, widgets.Ink)).Font(widgets.Tokens.Font.Mo)
				widgets.Icon(c, "copy", 15, widgets.Body)
			})
		} else {
			if g.LAN && reason == "" {
				reason = "暂无可用的共享地址"
			}
			widgets.Flex(widgets.Label(c, reason, 13, widgets.Body))
		}
		if g.Counted && g.Served.Running && d.ContentWidth < 600 {
			widgets.Label(c, i18n.F("进行中  %d", g.busy), 13, widgets.Body)
		}
		widgets.IconButton(c, "details", "接入示例", false, func() { d.gatewayExamples(g, g.Url) })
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
	padding, size := float32(12), float32(12)
	if d.ContentWidth/float32(columns) < 300 {
		padding, size = 8, 11
	}
	for start := 0; start < len(items); start += columns {
		widgets.Row(c, 54).Gap(8).PaddingBottom(6).Children(func() {
			for _, item := range items[start : start+columns] {
				name, addr := item[0], item[1]
				b := widgets.Tip(c, widgets.Flex(widgets.Action(c, i18n.F("复制 %s 地址", i18n.T(name)), func() { d.CopyText(addr) })).Height(48).Gap(6).PaddingX(padding).Radius(7), i18n.T("复制")+" "+addr)
				if !b.Hovered() {
					b.Background(widgets.Soft)
				}
				b.Children(func() {
					widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
						widgets.Label(c, name, 13, widgets.Ink).FontWeight(650)
						widgets.Label(c, addr, size, widgets.Body).Font(widgets.Tokens.Font.Mo)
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
	if d.Gate.Data != nil && !d.Gate.Stale && !d.Gate.Busy && d.Gate.Issue == "" {
		d.Host.PromptSheet(d.connectGuide(d.Gate.Data))
		return
	}
	d.Host.Prepare("接入说明", func(ctx context.Context) (*core.Sheet, error) {
		g, err := ReadGateway(ctx)
		if err != nil {
			return nil, err
		}
		return d.connectGuide(g), ctx.Err()
	})
}

func (d *Manager) connectGuide(g *GatewayView) *core.Sheet {
	addresses := g.baseChoices()
	selected := *g
	return &core.Sheet{Title: "接入说明", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "在客户端填写对应的基础地址和网关密钥。点击地址即可复制。")
		if g.Listening != "" {
			widgets.KeyValue(c, "监听地址", g.Listening)
		}
		if len(addresses) > 1 {
			widgets.SelectValue(c, "接入地址", selected.Url, addresses, func(base string) { selected.Url = base }).FillWidth()
		}
		for _, v := range selected.endpoints() {
			widgets.LinkRow(c, v[0], v[1], func() { d.CopyText(v[1]) })
		}
		if g.LAN {
			widgets.SectionLabel(c, "共享地址")
			for _, base := range g.LANURLs {
				widgets.LinkRow(c.Key(base), gatewayURLLabel(base), base, func() { d.CopyText(base) })
			}
			if len(g.LANURLs) == 0 {
				widgets.Paragraph(c, "未检测到其他可用的共享地址。")
			}
		}
		widgets.SectionLabel(c, "客户端配置")
		widgets.LinkRow(c, "接入示例", "选择协议和模型，复制 PowerShell 请求", func() { d.gatewayExamples(g, selected.Url) })
		widgets.LinkRow(c, "接入 MCP Hub", "Cursor、VS Code", d.Host.OpenHubClients)
		if d.Section != "Agents" {
			widgets.LinkRow(c, "接入 Agent", "配置本机 Agent", func() { d.Host.PromptSheet(nil); d.Host.Visit("Agents", "") })
		}
		widgets.LinkRow(c, "管理密钥", "创建、轮换与限额", func() { d.Host.PromptSheet(nil); d.Host.Visit("Gateway", "网关密钥") })
	}}
}
