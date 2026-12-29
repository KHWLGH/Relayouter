package connections

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type ProviderCatalog struct {
	Items, GroupItems []widgets.Item
	Sources           map[string]ProviderInfo
	Groups            map[string]provider.Group
	Stored            map[string]provider.Group
	Presets           []provider.PresetDef
}

type ProviderInfo struct {
	ID, Name, Host, Icon, routing, login string
	addressDigest                        endpointDigest
	off, Ready                           bool
	offUntil                             *time.Time
	Keys                                 []provider.KeyInfo
	BalanceQuery, OwnBalance             bool
	KeyBalanceAuth                       bool
	savedBalances                        map[string]provider.OwnBalance
	keyLimits                            map[string]provider.SpendCap
	budgetCount                          int
	allowedAgents, assignedAgents        int
	fallbacks, globalFallbacks           int
	accounts                             []provider.Login
	Models                               []widgets.Item
	picks, patterns                      []string
	AllModels                            []widgets.Item
	Allowed                              map[string]bool
	matched, noAPI, accountAdded         map[string]bool
	listsOff, privateHost                bool
	contexts, outputs                    map[string]int
	aliases                              map[string]string
	Mode                                 string
	plugin                               bool
}

func ReadProviders(ctx context.Context) (*ProviderCatalog, error) {
	defer filememo.Hold()()
	defer provider.Hold()()
	if err := provider.FileError(); err != nil {
		return nil, err
	}
	out := &ProviderCatalog{Sources: map[string]ProviderInfo{}, Groups: map[string]provider.Group{}, Stored: map[string]provider.Group{}, Presets: provider.Presets()}
	cfg := settings.Ref()
	for _, p := range provider.All() {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if p.Forgot || p.Hidden {
			continue
		}
		info := ProviderInfo{ID: p.ID, Name: p.Shown(), Icon: p.Icon, Host: p.Host(), routing: p.Routing, off: p.Off, Ready: p.On()}
		info.addressDigest = addresses(&p).digest()
		info.privateHost = containsCredential(&p, info.Host)
		info.allowedAgents, info.assignedAgents = len(p.OnlyAgents), len(p.AgentAccounts)
		info.fallbacks = len(p.Fallback)
		info.globalFallbacks = len(provider.Fallbacks(p)) - info.fallbacks
		info.offUntil = p.OffUntilAt()
		if p.Account != nil {
			info.readAccounts(&p)
		} else {
			info.Keys = p.KeyList()
			info.BalanceQuery = supportsBalance(p)
			info.OwnBalance = p.TakesOwnBalance()
			info.savedBalances = p.KeyOwnBalances
			info.KeyBalanceAuth = provider.TakesKeyBalanceAuth(p)
			info.keyLimits, info.budgetCount = p.KeySpendCaps, len(p.BudgetsOn())
		}
		info.readModels(&p, cfg)
		status := "可用"
		if info.off {
			status = "已停用"
		} else if p.ServesNone() {
			status = "仅统计"
		} else if p.SignInNeeded() {
			status = "需重新登录"
		} else if !info.Ready {
			status = "待配置"
		}
		count := fmt.Sprintf("%d 把密钥", len(info.Keys))
		if info.login != "" {
			count = fmt.Sprintf("%d 个账号", len(info.accounts))
		}
		note := count + "   /   " + status
		if info.offUntil != nil {
			note = pauseStatus(info.offUntil)
		}
		out.Items = append(out.Items, widgets.Item{ID: info.ID, Name: info.Name, Note: note})
		out.Sources[p.ID] = info
	}
	groups, err := provider.StoredGroups()
	if err != nil {
		return nil, err
	}
	for _, g := range groups {
		if !g.Hidden {
			out.Stored[g.ID] = g
		}
	}
	for _, g := range provider.Groups() {
		if g.Hidden {
			continue
		}
		out.Groups[g.ID] = g
		note := widgets.RouteLabel(g.Routing)
		if g.Disabled {
			note = "已停用"
		}
		out.GroupItems = append(out.GroupItems, widgets.Item{ID: g.ID, Name: widgets.Fallback(g.Name, g.ID), Note: fmt.Sprintf("%d 个成员   /   %s", len(g.Members), note)})
	}
	return out, nil
}

func (cat *ProviderCatalog) filterProviders(query string) []widgets.Item {
	if strings.TrimSpace(query) == "" {
		return cat.Items
	}
	var filtered []widgets.Item
	for _, item := range cat.Items {
		p := cat.Sources[item.ID]
		if widgets.Matches(query, item.ID, item.Name, item.Note, p.DisplayHost()) ||
			slices.ContainsFunc(p.Models, func(m widgets.Item) bool { return widgets.Matches(query, m.ID, m.Name) }) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func (d *Manager) OpenProvider(id string) {
	d.OpenProviderAccount(id, "")
}

func (d *Manager) OpenProviderAccount(id, user string) {
	d.selectAccount(id, user)
	d.Host.Visit("03-Providers", "")
}

func (d *Manager) selectAccount(id, user string) {
	d.ProviderMenu = core.Collection{Selected: id}
	d.ProviderTab = ""
	d.modelQuery, d.accountQuery = "", ""
	d.accountJump = stats.AccountID(id, user)
}

const parallelModelsWidth = 736

func (d *Manager) ProviderView(c *ui.Context, cat *ProviderCatalog) {
	if d.Sub == "路由组" {
		d.groupView(c, cat)
		return
	}
	if len(cat.Items) == 0 {
		widgets.Empty(c, "从预设选择供应商，或接入自定义 API 地址")
		widgets.Button(c, "添加第一家供应商", true, d.AddProvider)
		return
	}
	d.ProviderMenu.Mark = func(id string) string { return cat.Sources[id].Icon }
	d.SplitFiltered(c, &d.ProviderMenu, "供应商", cat.filterProviders, func(string) {
		d.modelQuery, d.accountQuery, d.accountJump = "", "", ""
	}, func(id string) {
		p, ok := cat.Sources[id]
		if !ok {
			return
		}
		d.providerIdentity(c, p)
		credentials := "上游密钥"
		if p.login != "" {
			credentials = "订阅账号"
		}
		if d.DetailWidth() >= parallelModelsWidth {
			widgets.Rule(c)
			widgets.Flex(ui.Row(c)).FillWidth().MinHeight(0).AlignItems(ui.Stretch).Gap(16).Children(func() {
				ui.Column(c).Width(d.credentialWidth()).Children(func() {
					widgets.Row(c, 39).Gap(7).Children(func() {
						widgets.Icon(c, "网关密钥", 16, widgets.Ink)
						widgets.Heading(c, credentials)
						ui.Spacer(c)
						d.providerRequests(c, p)
					})
					widgets.Rule(c)
					d.credentials(c, p, credentials)
				})
				ui.Box(c).Width(1).Background(widgets.Line)
				widgets.Flex(ui.Column(c)).Children(func() {
					widgets.Row(c, 39).Gap(7).Children(func() {
						widgets.Icon(c, "model", 16, widgets.Ink)
						widgets.Heading(c, "可用模型")
						widgets.Label(c, fmt.Sprintf("%d / %d", len(p.Models), len(p.AllModels)), 13, widgets.Body)
					})
					widgets.Rule(c)
					d.providerModels(c, p)
				})
			})
			return
		}
		models := d.ProviderTab == "可用模型"
		widgets.Row(c, 42).Gap(5).Children(func() {
			widgets.Segment(c, credentials, credentials, !models, func() { d.ProviderTab = "" })
			widgets.Segment(c, "可用模型", fmt.Sprintf("可用模型 %d", len(p.Models)), models, func() { d.ProviderTab = "可用模型" })
			ui.Spacer(c)
			d.providerRequests(c, p)
		})
		widgets.Rule(c)
		if models {
			d.providerModels(c, p)
			return
		}
		d.credentials(c, p, credentials)
	})
}

func (d *Manager) providerRequests(c *ui.Context, p ProviderInfo) {
	widgets.Tip(c, widgets.Action(c, "测试模型", func() { d.testModel(p) }).Height(30).Gap(5).MarginRight(7), "选择模型发送测试请求").
		Disabled(d.Saving || d.Providers.Busy || !p.Ready || len(p.Models) == 0).Children(func() {
		widgets.Icon(c, "test", 15, widgets.Body)
		if d.credentialWidth() >= 350 {
			widgets.Label(c, "测试模型", 13, widgets.Ink)
		}
	})
	widgets.Action(c, "供应商请求记录", func() {
		d.Host.Requests(stats.Query{Period: d.Query.Period, Provider: p.ID})
	}).Height(30).Gap(5).Children(func() {
		widgets.Icon(c, "02-Requests", 15, widgets.Body)
		widgets.Label(c, "请求记录", 13, widgets.Ink)
	})
}

func (d *Manager) credentialWidth() float32 {
	if d.DetailWidth() < parallelModelsWidth {
		return d.DetailWidth()
	}
	return min(512, d.DetailWidth()*.48)
}

func (d *Manager) providerRule(c *ui.Context, icon, title, summary, tip string, edit func()) {
	widgets.Tip(c, widgets.Action(c, title, edit).
		FillWidth().Height(45).PaddingX(5).Gap(8).Disabled(d.Saving || d.Providers.Busy), tip).Children(func() {
		widgets.Icon(c, icon, 15, widgets.Body)
		widgets.Label(c, title, 14, widgets.Ink)
		widgets.Flex(widgets.Label(c, summary, 13, widgets.Body)).TextAlign(ui.End)
		widgets.Icon(c, "next", 15, widgets.Body)
	})
}

func (d *Manager) credentials(c *ui.Context, p ProviderInfo, credentials string) {
	if p.login != "" {
		widgets.Row(c, 46).Gap(7).Children(func() {
			if len(p.accounts) > 4 {
				widgets.Tip(c, widgets.Flex(widgets.SearchField(c, "查找订阅账号", &d.accountQuery, "查找账号")), "查找账号、别名或套餐")
			} else {
				widgets.Flex(widgets.Label(c, fmt.Sprintf("%d 个账号", len(p.accounts)), 14, widgets.Body))
			}
			d.Host.AccountVisibility(c)
			widgets.Button(c, "账号额度", false, func() { d.Host.OpenProviderQuota(p.ID) })
			widgets.IconButton(c, "plus", "登录账号", false, func() { d.startSignIn(p.signIn("")) })
		})
		widgets.Rule(c)
	}
	widgets.ScrollPage(c, credentials, func() {
		if p.login == "" {
			widgets.Row(c, 46).Gap(8).Children(func() {
				widgets.Flex(widgets.Label(c, fmt.Sprintf("共 %d 把密钥", len(p.Keys)), 14, widgets.Body))
				edit := func() { d.EditSpendLimit(p.ID, "", "", false) }
				tip := "供应商预算 · 金额与 Token"
				if p.budgetCount > 0 {
					tip = fmt.Sprintf("供应商预算 · 已设置 %d 项", p.budgetCount)
				}
				if d.credentialWidth() < 345 {
					widgets.Tip(c, widgets.IconAction(c, "01-Usage", "预算", edit), tip).Disabled(d.Saving)
				} else {
					widgets.Tip(c, widgets.IconButton(c, "01-Usage", "预算", false, edit), tip).Disabled(d.Saving)
				}
				if p.BalanceQuery {
					widgets.IconButton(c, "额度", "余额查询", false, func() { d.editBalanceQuery(p) }).Disabled(d.Saving)
				}
				widgets.IconButton(c, "plus", "添加密钥", true, func() { d.addUpstreamKey(p) })
			})
			widgets.Rule(c)
		} else {
			d.accountRows(c, p)
		}
		for i, k := range p.Keys {
			d.upstreamRow(c.Key(k.ID), p, k, i)
		}
		widgets.Row(c, 53).Gap(6).Children(func() {
			widgets.Label(c, "路由策略", 14, widgets.Body)
			ui.Spacer(c)
			choose := func(strategy string) {
				d.Host.Change("已更新路由策略", func() error {
					live, err := provider.Find(p.ID)
					if err != nil {
						return err
					}
					if live.Routing != p.routing {
						return core.ErrChanged
					}
					return provider.SetRouting(p.ID, strategy)
				})
			}
			busy := d.Saving || d.Providers.Busy
			quick := widgets.Routes[:3]
			if d.credentialWidth() >= 350 {
				widgets.ChoiceBar(c, "路由策略", p.routing, quick, busy, choose)
			} else {
				quick = nil
			}
			title := widgets.RouteLabel(p.routing)
			if slices.ContainsFunc(quick, func(o widgets.NamedValue) bool { return o.Value == p.routing }) {
				title = "更多"
			}
			width := float32(125)
			if len(quick) != 0 {
				width = min(width, d.credentialWidth()-238)
			}
			widgets.PickValue(c, "其他路由策略", "路由组", title, p.routing, widgets.Routes[:10], choose).Width(width).Disabled(busy)
		})
		widgets.Rule(c)
		d.agentAccessRow(c, p)
		widgets.Rule(c)
		d.fallbackRow(c, p)
		widgets.Rule(c)
		d.showUsage(c, p.ID, false, d.credentialWidth())
	})
}

func (d *Manager) refetchModels(p ProviderInfo) {
	d.Host.PromptSheet(&core.Sheet{Title: "重新拉取模型", Submit: "拉取", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "向 "+p.DisplayHost()+" 拉取最新模型列表。Magpie 会更新本机缓存，并将已下架的自选模型移出列表。")
	}, Apply: func(ctx context.Context) (string, error) {
		live, err := p.requestTarget()
		if err != nil {
			return "", err
		}
		if live.ListsOff() {
			return "", provider.ErrListOff
		}
		ctx, cancel := context.WithTimeout(plugin.UserRefresh(ctx), 30*time.Second)
		defer cancel()
		ctx, keys := provider.CountKeysRead(ctx)
		ms, dropped, taken, err := live.RefetchTaking(ctx)
		if err != nil {
			return "", err
		}
		note := fmt.Sprintf("已读取 %d 个模型", len(ms))
		if len(dropped)+len(taken) > 0 {
			note += fmt.Sprintf("，新增自选 %d 个，移除 %d 个", len(taken), len(dropped))
		}
		if keys.Unread > 0 {
			note += fmt.Sprintf("，%d 把密钥读取失败", keys.Unread)
		}
		return note, nil
	}, Success: d.Tell})
}

func (p ProviderInfo) requestTarget() (*provider.Provider, error) {
	live, err := provider.Find(p.ID)
	if err != nil {
		return nil, err
	}
	if live.ID != p.ID || live.Host() != p.Host || live.Forgot || live.Hidden ||
		live.Off != p.off || (live.Account != nil) != (p.login != "") {
		return nil, core.ErrChanged
	}
	// Catalog entries carry the full target digest. Local balance and key
	// controls can also supply a minimal projection with just the host.
	if p.addressDigest != (endpointDigest{}) && addresses(live).digest() != p.addressDigest {
		return nil, core.ErrChanged
	}
	return live, nil
}

func (d *Manager) testModel(p ProviderInfo) {
	names := make([]string, len(p.Models))
	for i, m := range p.Models {
		names[i] = m.ID
	}
	if len(names) == 0 {
		return
	}
	model := names[0]
	d.Host.PromptSheet(&core.Sheet{Title: "测试模型   /   " + p.Name, Submit: "发送测试", Body: func(c *ui.Context) {
		widgets.Choice(c, "模型", &model, names)
		widgets.Paragraph(c, "Magpie 会向供应商发送实际测试请求，可能产生用量费用。")
	}, Apply: func(ctx context.Context) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, 75*time.Second)
		defer cancel()
		live, err := p.requestTarget()
		if err != nil {
			return "", err
		}
		if !live.On() || !slices.ContainsFunc(live.Exposed(), func(m catalog.Model) bool { return m.ID == model }) {
			return "", core.ErrChanged
		}
		results := live.TestModels(ctx, []string{model})
		if len(results) == 0 {
			return "", fmt.Errorf("此模型未返回测试结果")
		}
		result := results[0]
		if !result.OK {
			return "", fmt.Errorf("%s", redact.Scrub(widgets.Fallback(result.Error, "模型测试失败")))
		}
		return fmt.Sprintf("成功    /    %s    /    HTTP %d    /    %s", result.Protocol, result.Status, widgets.Seconds(result.Millis)), nil
	}, Success: func(result string) {
		d.Host.PromptSheet(&core.Sheet{Title: "测试结果", Body: func(c *ui.Context) { widgets.KeyValue(c, "模型", model); widgets.Paragraph(c, result) }})
	}})
}

func (c *ProviderCatalog) ProviderName(id string) string {
	return c.Sources[id].Name
}

func (d *Manager) CurrentProviders() core.ProviderNames {
	if d.Providers.Data == nil {
		return nil
	}
	return d.Providers.Data
}
