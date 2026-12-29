package connections

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/filememo"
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
	names := settings.Shared().ModelNames
	for _, p := range provider.All() {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if p.Forgot || p.Hidden {
			continue
		}
		info := ProviderInfo{ID: p.ID, Name: p.Shown(), Icon: p.Icon, Host: p.Host(), routing: p.Routing, off: p.Off, Ready: p.On()}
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
		models := p.Available()
		info.picks = p.PicksOf(models)
		info.Mode = providerMode(&p)
		info.patterns = slices.Clone(p.Match)
		info.Allowed = map[string]bool{}
		listed := map[string]bool{}
		for _, m := range models {
			info.AllModels = append(info.AllModels, widgets.Item{ID: m.ID, Name: widgets.Fallback(names[p.ID+"/"+m.ID], m.ID), Note: m.Name})
			listed[m.ID] = true
		}
		for _, m := range p.ExposedOf(models) {
			note := m.Name
			if note == m.ID {
				note = ""
			}
			if m.Context > 0 {
				note = strings.TrimSpace(note + "   " + widgets.ShortNum(m.Context) + " 上下文")
			}
			v := widgets.Item{ID: m.ID, Name: widgets.Fallback(names[p.ID+"/"+m.ID], m.ID), Note: note}
			info.Models = append(info.Models, v)
			info.Allowed[m.ID] = true
			if !listed[m.ID] {
				info.AllModels = append(info.AllModels, v)
			}
		}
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
		count := fmt.Sprintf("%d 个密钥", len(info.Keys))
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
	d.Split(c, &d.ProviderMenu, "供应商", cat.Items, func(string) {
		d.modelQuery, d.accountQuery, d.accountJump = "", "", ""
	}, func(id string) {
		p := cat.Sources[id]
		compact := d.DetailWidth() < 490
		identityBar(c, p.ID, p.Icon, p.Name, widgets.Fallback(p.Host, id), func() {
			busy := d.Saving || d.Providers.Busy
			d.Host.PluginActions(c, "provider", p.ID, p.Name)
			identityAction(c, compact, "test", "测试模型", func() { d.testModel(p) }).Disabled(!p.Ready || len(p.Models) == 0)
			if p.login == "" {
				widgets.Quick(c, "edit", "编辑配置", func() { d.editAddresses(p.ID) })
				widgets.Quick(c, "trash", "删除供应商", func() { d.confirmProviderDelete(p) }).Disabled(busy)
			} else {
				widgets.Quick(c, "reveal", "隐藏订阅供应商", func() { d.confirmProviderDelete(p) }).Disabled(busy)
			}
			tip := widgets.SwitchText(!p.off) + "供应商"
			if p.offUntil != nil {
				tip = pauseStatus(p.offUntil) + "，点击提前启用"
			}
			if !p.off || p.offUntil != nil {
				widgets.Quick(c.Key(p.ID), "clock", "临时停用供应商", nil).Disabled(busy).PopoverMenuButton(d.pauseMenu(p.Name, func(pause time.Duration) error {
					return p.setEnabled(false, pause)
				}))
			}
			enabled := !p.off
			widgets.Tip(c, ui.Switch(c.Key("供应商开关"), &enabled).Label("启用供应商"), tip).Disabled(busy).OnChange(func() {
				d.Host.Change("已"+widgets.SwitchText(!p.off)+p.Name, func() error {
					return p.setEnabled(p.off, 0)
				})
			})
		})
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
		widgets.Row(c, 45).Gap(5).Children(func() {
			widgets.Segment(c, credentials, credentials, !models, func() { d.ProviderTab = "" })
			widgets.Segment(c, "可用模型", "可用模型", models, func() { d.ProviderTab = "可用模型" })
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

// Keep the original stored endpoint when it contains a private query, token
// or user information. Only public addresses enter the form.
type endpoints struct{ chat, responses, anthropic, gemini string }

func addresses(p *provider.Provider) endpoints {
	return endpoints{p.Chat, p.Responses, p.Anthropic, p.Gemini}
}

func (e endpoints) apply(p *provider.Provider) error {
	for _, s := range []string{e.chat, e.responses, e.anthropic, e.gemini} {
		if !core.PublicEndpoint(s) {
			return fmt.Errorf("请使用 HTTP 或 HTTPS 地址，凭据请填写在密钥栏")
		}
	}
	p.Chat, p.Responses, p.Anthropic, p.Gemini = e.chat, e.responses, e.anthropic, e.gemini
	return nil
}

func (e *endpoints) fields(c *ui.Context) {
	for _, row := range [][]struct {
		name, example string
		value         *string
	}{
		{{"OpenAI Chat", "https://…/v1", &e.chat}, {"OpenAI Responses", "https://…/v1", &e.responses}},
		{{"Anthropic Messages", "https://…", &e.anthropic}, {"Google Gemini", "https://…/v1beta", &e.gemini}},
	} {
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			for _, f := range row {
				widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, f.name, f.example, f.value) })
			}
		})
	}
}

func (d *Manager) AddProvider() {
	if d.Providers.Data == nil {
		d.Host.Prepare("添加供应商", func(ctx context.Context) (*core.Sheet, error) {
			return d.providerSheet(provider.Presets()), ctx.Err()
		})
		return
	}
	d.Host.PromptSheet(d.providerSheet(d.Providers.Data.Presets))
}

func (d *Manager) providerSheet(presets []provider.PresetDef) *core.Sheet {
	var p provider.Provider
	var preset provider.PresetDef
	var urls endpoints
	var key, models string
	names := []string{"自定义供应商"}
	for _, v := range presets {
		names = append(names, v.Name+"   /   "+v.ID)
	}
	choices := widgets.Values(names)
	current := names[0]
	form := &core.Sheet{Title: "添加供应商", Submit: "添加供应商", Width: 580}
	form.Body = func(c *ui.Context) {
		choose := func(selectedName string) {
			i := slices.Index(names, selectedName)
			if i < 0 {
				return
			}
			var next provider.Provider
			var selected provider.PresetDef
			if i > 0 {
				selected = presets[i-1]
				var err error
				next, err = provider.FromPreset(selected.ID)
				if err != nil {
					form.Issue = core.ErrorText(err)
					return
				}
			}
			if preset.ID == selected.ID {
				return
			}
			current = selectedName
			p, preset = next, selected
			urls = addresses(&p)
			// Secrets are scoped to the selected endpoint.
			key, models, form.Issue = "", "", ""
		}
		widgets.Row(c, 34).Gap(6).Children(func() {
			title := current
			if preset.ID == "" {
				title = "搜索供应商预设"
			}
			widgets.Flex(widgets.PickValue(c, "供应商预设", "03-Providers", title, current, choices, choose))
			widgets.Segment(c, "自定义供应商", "自定义", preset.ID == "", func() { choose(names[0]) })
		})
		c = c.Key(preset.ID)
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "显示名称", "供应商名称", &p.Name) })
			widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "供应商 ID", "留空自动生成", &p.ID) })
		})
		if !preset.NoKey {
			widgets.Input(c, "API Key", widgets.Fallback(preset.KeyHint, "输入密钥"), &key).Password()
		}
		urls.fields(c)
		widgets.Area(c, "模型 ID   /   每行一个，留空使用供应商列表", &models, 106)
	}
	form.Apply = func(context.Context) (string, error) {
		if strings.TrimSpace(p.Name) == "" {
			return "", fmt.Errorf("请填写显示名称")
		}
		if err := urls.apply(&p); err != nil {
			return "", err
		}
		p.Key = strings.TrimSpace(key)
		p.Models = widgets.SplitList(models)
		if preset.ID != "" && !preset.NoKey && p.Key == "" {
			return "", fmt.Errorf("请填写 API Key")
		}
		return provider.Add(p)
	}
	form.Success = func(id string) {
		d.selectAccount(id, "")
		d.Tell("已添加供应商")
	}
	return form
}

func (d *Manager) editAddresses(id string) {
	d.Host.Prepare("编辑配置", func(context.Context) (*core.Sheet, error) {
		p, err := provider.Find(id)
		if err != nil {
			return nil, err
		}
		before := addresses(p)
		name := p.Name
		oldName := name
		e := before
		if err := e.apply(p); err != nil {
			return nil, fmt.Errorf("此供应商包含专用协议或私有地址，请在原配置中编辑")
		}
		return &core.Sheet{Title: "编辑供应商", Body: func(c *ui.Context) {
			widgets.Input(c, "显示名称", "供应商名称", &name)
			e.fields(c)
			widgets.Paragraph(c, "保存后，原有密钥将用于这些地址。")
			current := ProviderInfo{ID: id, Name: p.Shown(), Host: p.Host(), Keys: p.KeyList()}
			widgets.LinkRow(c, "删除供应商", id, func() { d.confirmProviderDelete(current) })
		}, Apply: func(context.Context) (string, error) {
			latest, err := provider.Find(id)
			if err != nil {
				return "", err
			}
			if latest.Name != oldName || addresses(latest) != before || latest.ID != id {
				return "", core.ErrChanged
			}
			if err := e.apply(latest); err != nil {
				return "", err
			}
			latest.Name = strings.TrimSpace(name)
			return "", provider.Save(*latest)
		}}, nil
	})
}

func (d *Manager) refetchModels(p ProviderInfo) {
	d.Host.PromptSheet(&core.Sheet{Title: "重新拉取模型", Submit: "拉取", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "向 "+p.Host+" 请求最新模型列表并更新本机缓存。")
	}, Apply: func(ctx context.Context) (string, error) {
		live, err := provider.Find(p.ID)
		if err != nil {
			return "", err
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		ms, _, err := live.Refetch(ctx)
		return fmt.Sprintf("已读取 %d 个模型", len(ms)), err
	}, Success: d.Tell})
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
		live, err := provider.Find(p.ID)
		if err != nil {
			return "", err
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
