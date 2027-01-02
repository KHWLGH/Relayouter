package connections

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type ProviderCatalog struct {
	Items, GroupItems []widgets.Item
	Sources           map[string]ProviderInfo
	Groups            map[string]provider.Group
	Stored            map[string]provider.Group
	memberGroups      map[string][]string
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
	trafficSummary                       string
	fallbacks, globalFallbacks           int
	accounts                             []provider.Login
	Models                               []widgets.Item
	picks, patterns                      []string
	AllModels                            []widgets.Item
	catalogNames                         map[string]string
	makers                               map[string]string
	hand, away, fresh, free              map[string]bool
	listing                              string
	refreshOnly                          bool
	modelState                           *modelState
	hiddenBy                             map[string][]string
	globalHidden                         map[string]bool
	keptBy                               map[string][]string
	media                                providerMedia
	preferences                          map[string]preferenceChange
	Allowed                              map[string]bool
	matched, noAPI, accountAdded         map[string]bool
	listsOff, privateHost                bool
	marksKinds                           bool
	contexts, outputs                    map[string]int
	aliases                              map[string]string
	accountRouting                       map[string]credentialRouting
	Mode                                 string
	plugin                               bool
	CanDetectProtocol                    bool
}

type providerListings struct {
	byID sync.Map // provider ID -> provider.Listing
}

// Acquire the cache before taking the provider snapshot. A slow refresh
// must never publish its old picks into the cache created by a later save.
func catalogProviders() ([]provider.Provider, *providerListings) {
	stamp := provider.StampNow()
	listings := provider.Kept("relayouter:listings", func() *providerListings { return new(providerListings) })
	all := provider.All()
	if stamp != provider.StampNow() {
		return all, nil // a write overlapped the snapshot
	}
	return all, listings
}

func (l *providerListings) listing(p *provider.Provider) provider.Listing {
	if l == nil {
		return p.Listing()
	}
	if list, ok := l.byID.Load(p.ID); ok {
		return list.(provider.Listing)
	}
	list := p.Listing()
	l.byID.Store(p.ID, list)
	return list
}

func ReadProviders(ctx context.Context) (*ProviderCatalog, error) {
	defer filememo.Hold()()
	defer provider.Hold()()
	if err := provider.FileError(); err != nil {
		return nil, err
	}
	out := &ProviderCatalog{Sources: map[string]ProviderInfo{}, Groups: map[string]provider.Group{}, Stored: map[string]provider.Group{}, Presets: provider.Presets()}
	cfg := settings.Ref()
	hidden, kept := provider.AgentsOff(), provider.GroupKept()
	out.memberGroups = provider.MemberGroups()
	visibility := agentModelFilters(cfg)
	all, listings := catalogProviders()
	for _, p := range all {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if p.Forgot || p.Hidden {
			continue
		}
		info := ProviderInfo{ID: p.ID, Name: p.Shown(), Icon: p.Icon, Host: p.Host(), routing: p.Routing, off: p.Off, Ready: p.On()}
		info.addressDigest = addresses(&p).digest()
		info.CanDetectProtocol = p.Account == nil && provider.Preset(p.Preset) == nil && !p.IsVertex() && !p.IsRemoteMagpie()
		info.privateHost = containsCredential(&p, info.Host)
		info.allowedAgents, info.assignedAgents = len(p.OnlyAgents), len(p.AgentAccounts)
		info.trafficSummary = trafficSummary(&p)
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
		info.readModels(&p, cfg, listings.listing(&p))
		info.globalHidden, info.keptBy = hidden, kept
		info.hiddenBy = visibility.hiddenBy(info)
		status := "可用"
		if info.off {
			status = "已停用"
		} else if p.ServesNone() {
			status = "仅看用量"
		} else if p.SignInNeeded() {
			status = "需重新登录"
		} else if !info.Ready {
			status = "待配置"
		}
		count := fmt.Sprintf("%d 把密钥", len(info.Keys))
		if info.login != "" {
			count = fmt.Sprintf("%d 个账号", len(info.accounts))
		}
		note := count
		if status != "可用" {
			note = status
		}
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
		out.GroupItems = append(out.GroupItems, widgets.Item{ID: g.ID, Name: widgets.Fallback(g.Name, g.ID), Note: i18n.F("%d 个成员，%s", len(g.Members), i18n.T(note))})
	}
	return out, nil
}

func (cat *ProviderCatalog) filterProviders(query string) []widgets.Item {
	words := strings.Fields(query)
	if len(words) == 0 {
		return cat.Items
	}
	var filtered []widgets.Item
	for _, item := range cat.Items {
		p := cat.Sources[item.ID]
		host := p.DisplayHost()
		match := true
		for _, word := range words {
			match = widgets.Matches(word, item.ID, item.Name, item.Note, host) ||
				p.Ready && !p.off && widgets.Matches(word, "可用") ||
				slices.ContainsFunc(p.Keys, func(key provider.KeyInfo) bool { return widgets.Matches(word, key.Name, key.Masked) }) ||
				slices.ContainsFunc(p.Models, func(m widgets.Item) bool { return widgets.Matches(word, m.ID, m.Name) })
			if !match {
				break
			}
		}
		if match {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func (p ProviderInfo) IsSubscription() bool { return p.login != "" }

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
	d.resetProviderDetail(id)
	d.accountJump = stats.AccountID(id, user)
}

func (d *Manager) resetProviderDetail(id string) {
	if p := d.activeModels; p != nil {
		if f := d.modelFailures[p.draft.base.ID]; f != nil && f.draft.base.sameModelTarget(p.draft.base) {
			f.input = p.input
		}
	}
	d.detailProvider = id
	d.activeModels = nil
	d.modelQuery, d.mediaQuery, d.accountQuery, d.accountJump = "", "", "", ""
	d.focusModels = false
}

const parallelModelsWidth = 736

func (d *Manager) ProviderActions(c *ui.Context) {
	widgets.IconButton(c, "额度", "登录订阅", false, d.ChooseLogin)
	widgets.Tip(c, widgets.IconButton(c, "plus", "添加供应商", true, d.AddProvider).Disabled(d.Providers.Data == nil), "添加供应商   Ctrl N")
}

func (d *Manager) ProviderView(c *ui.Context, cat *ProviderCatalog) {
	if d.Sub == "路由组" {
		d.groupView(c, cat)
		return
	}
	if len(cat.Items) == 0 {
		widgets.EmptyPage(c).Children(func() {
			widgets.EmptyScene(c, widgets.LooseWires, "登录已有订阅，或用 API 密钥接入供应商")
			widgets.Row(c, 38).Gap(10).Justify(ui.Center).Children(func() { d.ProviderActions(c) })
		})
		return
	}
	menu := &d.ProviderMenu
	menu.SearchTip = "搜索供应商、域名、密钥名或模型\n↑ ↓ 切换，Enter 确认，Esc 清除"
	menu.Mark = func(id string) string { return cat.Sources[id].Icon }
	d.SplitFiltered(c, menu, "供应商", func(query string) []widgets.Item {
		if d.lastProviderSearch != query {
			menu.Revealed = ""
			menu.Lists.ScrollTo(0, ui.Start)
		}
		if query != d.lastProviderSearch || cat != d.filteredCatalog {
			d.lastProviderSearch, d.filteredCatalog = query, cat
			d.filteredProviders = cat.filterProviders(query)
			if len(d.modelFailures) != 0 {
				d.filteredProviders = slices.Clone(d.filteredProviders)
				for i, item := range d.filteredProviders {
					if failure, failed := d.modelFailures[item.ID]; failed {
						d.filteredProviders[i].Note = failure.status()
					}
				}
			}
		}
		return d.filteredProviders
	}, nil, func(id string) {
		p, ok := cat.Sources[id]
		if !ok {
			if menu.Search != "" {
				widgets.Flex(ui.Column(c)).FillWidth().Center().Children(func() {
					widgets.Button(c, "清除供应商搜索", false, menu.ClearSearch)
				})
			}
			return
		}
		// Filtering can display another provider without selecting a directory row.
		if d.detailProvider == "" {
			d.detailProvider = id
		} else if d.detailProvider != id {
			d.resetProviderDetail(id)
		}
		if len(p.accounts) <= 4 {
			d.accountQuery = ""
		}
		d.providerIdentity(c, p)
		credentials := "上游密钥"
		if p.login != "" {
			credentials = "订阅账号"
		}
		counts := &p
		if panel := d.pendingModels(id); panel != nil {
			counts = &panel.draft.view
		}
		modelCount := i18n.F("已启用 %d / %d", len(counts.Models), len(counts.AllModels))
		if d.DetailWidth() >= parallelModelsWidth && !d.modelsExpanded {
			widgets.Rule(c)
			widgets.Flex(ui.Row(c)).FillWidth().MinHeight(0).AlignItems(ui.Stretch).Gap(16).Children(func() {
				ui.Column(c).Width(d.credentialWidth()).Children(func() {
					widgets.Row(c, 39).Gap(7).Children(func() {
						widgets.Icon(c, "网关密钥", 16, widgets.Ink)
						widgets.Heading(c, credentials)
					})
					widgets.Rule(c)
					d.credentials(c, p, credentials)
				})
				widgets.PaneDivider(c)
				widgets.Flex(ui.Column(c)).Children(func() {
					widgets.Row(c, 39).Gap(7).Children(func() {
						widgets.Icon(c, "model", 16, widgets.Ink)
						widgets.RawTip(c, widgets.Heading(c, "可用模型"), modelCount)
						ui.Spacer(c)
						d.providerTestButton(c, p)
						widgets.Quick(c, "collapse", "展开模型列表", func() { d.modelsExpanded = true; d.ProviderTab = "可用模型" })
					})
					widgets.Rule(c)
					d.providerModels(c, p)
				})
			})
			return
		}
		models := d.ProviderTab == "可用模型"
		widgets.Row(c, 35).Gap(6).Children(func() {
			providerTab(c, credentials, !models, func() { d.ProviderTab = "" })
			tab := providerTab(c, "可用模型", models, func() {
				if !models && d.activeModels != nil {
					d.activeModels.chips.pinned = nil
				}
				d.ProviderTab = "可用模型"
			})
			widgets.RawTip(c, tab, modelCount)
			ui.Spacer(c)
			d.providerTestButton(c, p)
			if d.DetailWidth() >= parallelModelsWidth {
				widgets.Quick(c, "expand", "恢复双栏", func() { d.modelsExpanded = false })
			}
		})
		widgets.Rule(c)
		if models {
			d.providerModels(c, p)
			return
		}
		d.credentials(c, p, credentials)
	})
}

func providerTab(c *ui.Context, name string, active bool, choose func()) ui.Element {
	return widgets.TextAction(c, name, choose).Height(32).Children(func() {
		if active {
			widgets.Label(c, name, 14, widgets.Ink).FontWeight(680)
			ui.Box(c).Absolute().Left(7).Right(7).Bottom(-3).Height(2).Background(widgets.Ink)
		} else {
			widgets.Label(c, name, 14, widgets.Body)
		}
	})
}

func (d *Manager) providerTestButton(c *ui.Context, p ProviderInfo) {
	test := func() { d.testProviderModels(p, nil) }
	disabled := d.Saving || d.Providers.Busy || !p.Ready || len(p.Models) == 0
	widgets.Tip(c, widgets.TextAction(c, "测试模型", test).Height(28).Gap(5), "选择模型和密钥发送测试请求").Disabled(disabled).Children(func() {
		widgets.Icon(c, "test", 15, widgets.Body)
		widgets.Label(c, "测试模型", 13, widgets.Ink)
	})
}

func (d *Manager) credentialWidth() float32 {
	if d.DetailWidth() < parallelModelsWidth || d.modelsExpanded {
		return d.DetailWidth()
	}
	return min(512, d.DetailWidth()*.48)
}

func (d *Manager) providerRule(c *ui.Context, icon, title, summary, tip string, edit func()) {
	widgets.Tip(c, widgets.Action(c, title, edit).
		FillWidth().MinHeight(39).Padding(6, 8).Gap(8).Disabled(d.Saving || d.Providers.Busy), tip).Children(func() {
		widgets.Icon(c, icon, 15, widgets.Body)
		widgets.Label(c, title, 14, widgets.Ink).Shrink(0)
		widgets.Flex(ui.Text(c, i18n.T(summary))).FontSize(13).TextColor(widgets.Body).LineHeight(1.3).TextAlign(ui.End)
		widgets.Icon(c, "next", 15, widgets.Body)
	})
}

func (d *Manager) credentials(c *ui.Context, p ProviderInfo, credentials string) {
	var keys *credentialList
	query := d.accountQuery
	if p.IsSubscription() {
		d.accountToolbar(c, p)
	} else {
		keys = d.keyToolbar(c, p)
		query = keys.query
	}
	widgets.ScrollPage(c, credentials+query, func() {
		if p.IsSubscription() {
			d.accountRows(c, p)
		} else {
			d.upstreamRows(c, p, keys)
			if keys.selected != nil {
				return
			}
		}
		d.providerRouting(c, p)
		d.showUsage(c, p.ID, false, d.credentialWidth())
	})
}

func (d *Manager) providerUsageActions(c *ui.Context, id string) {
	if d.Providers.Data != nil {
		p := d.Providers.Data.Sources[id]
		if p.IsSubscription() {
			return
		}
		tip := "设置金额和 Token 预算"
		if p.budgetCount > 0 {
			tip = fmt.Sprintf("已设置 %d 项预算", p.budgetCount)
		}
		widgets.Tip(c, widgets.Button(c, "预算", false, func() {
			d.EditSpendLimit(id, "", "", false)
		}), tip).Disabled(d.Saving)
		if p.BalanceQuery {
			widgets.Button(c, "余额查询", false, func() { d.editBalanceQuery(p) }).Disabled(d.Saving)
		}
	}
	widgets.Quick(c, "额度", "查看供应商额度", func() { d.Host.OpenProviderQuota(id) })
}

func (d *Manager) accountToolbar(c *ui.Context, p ProviderInfo) {
	widgets.Row(c, 46).Gap(6).Children(func() {
		if len(p.accounts) > 4 {
			field := widgets.Flex(widgets.SearchField(c, "查找订阅账号", &d.accountQuery, "查找账号")).Label(i18n.T("查找订阅账号"))
			widgets.Tip(c, field, "查找账号、别名或套餐")
			if d.accountQuery != "" {
				widgets.Quick(c, "close", "清除账号搜索", func() { d.accountQuery = "" })
			}
		} else {
			widgets.Flex(widgets.Label(c, fmt.Sprintf("%d 个账号", len(p.accounts)), 14, widgets.Body))
		}
		d.Host.AccountVisibility(c)
		identityAction(c, d.credentialWidth() < 400 || d.accountQuery != "", "额度", "账号额度", func() { d.Host.OpenProviderQuota(p.ID) })
		widgets.IconButton(c, "plus", "登录账号", true, func() { d.startSignIn(p.signIn("")) })
	})
	widgets.Rule(c)
}

func (d *Manager) providerRouting(c *ui.Context, p ProviderInfo) {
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
	widgets.Row(c, 50).Gap(8).Children(func() {
		widgets.Heading(c, "路由与权限")
		ui.Spacer(c)
		widgets.SelectValue(c, "路由策略", p.routing, widgets.Routes[:10], choose).
			Width(min(186, d.credentialWidth()-105)).Disabled(d.Saving || d.Providers.Busy)
	})
	ui.Column(c).FillWidth().Shrink(0).Background(widgets.Soft).Radius(7).Padding(2, 4).Children(func() {
		d.agentAccessRow(c, p)
		d.fallbackRow(c, p)
		d.providerRule(c, "clock", "并发与排队", p.trafficSummary, "限制每个账号或密钥的并发请求、同时使用的数量与排队时间", func() { d.editTraffic(p) })
		d.providerRule(c, "网关密钥", "网关密钥授权", "", "选择可调用此供应商的网关密钥", func() { d.ProviderKeyAccess(p) })
		d.providerRule(c, "switch", "代理管理", "供所有供应商使用", "管理命名代理和故障切换组", d.ManageProxies)
	})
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

func (c *ProviderCatalog) ProviderName(id string) string {
	return c.Sources[id].Name
}

func (d *Manager) CurrentProviders() core.ProviderNames {
	if d.Providers.Data == nil {
		return nil
	}
	return d.Providers.Data
}
