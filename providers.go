package main

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type providerCatalog struct {
	items, groupItems []item
	sources           map[string]providerInfo
	groups            map[string]provider.Group
	stored            map[string]provider.Group
	presets           []provider.PresetDef
}

type providerInfo struct {
	id, name, host, routing, login string
	off, ready                     bool
	keys                           []provider.KeyInfo
	accounts                       []provider.Login
	models                         []item
	picks, patterns                []string
	allModels                      []item
	allowed                        map[string]bool
	aliases                        map[string]string
	mode                           string
	plugin                         bool
}

func readProviders(ctx context.Context) (*providerCatalog, error) {
	defer filememo.Hold()()
	defer provider.Hold()()
	if err := provider.FileError(); err != nil {
		return nil, err
	}
	out := &providerCatalog{sources: map[string]providerInfo{}, groups: map[string]provider.Group{}, stored: map[string]provider.Group{}, presets: provider.Presets()}
	names := settings.Shared().ModelNames
	for _, p := range provider.All() {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if p.Forgot || p.Hidden {
			continue
		}
		info := providerInfo{id: p.ID, name: p.Shown(), host: p.Host(), routing: p.Routing, off: p.Off, ready: p.On()}
		if p.Account != nil {
			info.login = p.Account.Agent
			if p.IsPlugin() {
				info.login = p.ID
				info.plugin = true
			}
			info.accounts = provider.Logins(info.login)
			info.aliases = map[string]string{}
			for _, a := range info.accounts {
				info.aliases[a.User] = p.AccountName(a.User)
			}
			if p.Account.User != "" && !slices.ContainsFunc(info.accounts, func(l provider.Login) bool { return l.User == p.Account.User }) {
				info.accounts = append(info.accounts, provider.Login{User: p.Account.User, Plan: p.Account.Plan, On: !p.OwnPaused(), Active: true, Own: true})
			}
		} else {
			info.keys = p.KeyList()
		}
		models := p.Available()
		info.picks = p.PicksOf(models)
		info.mode = providerMode(&p)
		info.patterns = slices.Clone(p.Match)
		info.allowed = map[string]bool{}
		listed := map[string]bool{}
		for _, m := range models {
			info.allModels = append(info.allModels, item{m.ID, fallback(names[p.ID+"/"+m.ID], m.ID), m.Name})
			listed[m.ID] = true
		}
		for _, m := range p.ExposedOf(models) {
			note := m.Name
			if note == m.ID {
				note = ""
			}
			if m.Context > 0 {
				note = strings.TrimSpace(note + "   " + shortNum(m.Context) + " 上下文")
			}
			v := item{m.ID, fallback(names[p.ID+"/"+m.ID], m.ID), note}
			info.models = append(info.models, v)
			info.allowed[m.ID] = true
			if !listed[m.ID] {
				info.allModels = append(info.allModels, v)
			}
		}
		status := "可用"
		if info.off {
			status = "已停用"
		} else if p.ServesNone() {
			status = "仅看用量"
		} else if !info.ready {
			status = "待配置"
		}
		count := fmt.Sprintf("%d 个密钥", len(info.keys))
		if info.login != "" {
			count = fmt.Sprintf("%d 个账号", len(info.accounts))
		}
		out.items = append(out.items, item{info.id, info.name, count + "   /   " + status})
		out.sources[p.ID] = info
	}
	groups, err := provider.StoredGroups()
	if err != nil {
		return nil, err
	}
	for _, g := range groups {
		if !g.Hidden {
			out.stored[g.ID] = g
		}
	}
	for _, g := range provider.Groups() {
		if g.Hidden {
			continue
		}
		out.groups[g.ID] = g
		note := routeLabel(g.Routing)
		if g.Disabled {
			note = "已停用"
		}
		out.groupItems = append(out.groupItems, item{g.ID, fallback(g.Name, g.ID), fmt.Sprintf("%d 个成员   /   %s", len(g.Members), note)})
	}
	return out, nil
}

func (d *desktop) providerView(c *ui.Context, cat *providerCatalog) {
	if d.sub == "路由组" {
		d.groupView(c, cat)
		return
	}
	if len(cat.items) == 0 {
		empty(c, "从预设选择供应商，或接入自定义 API 地址")
		button(c, "添加第一家供应商", true, d.addProvider)
		return
	}
	d.split(c, &d.providerMenu, "供应商", cat.items, func(string) { d.modelQuery = "" }, func(id string) {
		p := cat.sources[id]
		titleRow(c, p.name, fallback(p.host, id), func() {
			button(c, "测试模型", false, func() { d.testModel(p) }).Disabled(!p.ready || len(p.models) == 0)
			if p.login == "" {
				button(c, "编辑配置", false, func() { d.editAddresses(p.id) })
			}
			enabled := !p.off
			ui.Switch(c.Key("供应商开关"), &enabled).Label("启用供应商").Tooltip(switchText(enabled) + "供应商").Disabled(d.saving || d.providers.busy).OnChange(func() {
				d.change("已"+switchText(!p.off)+p.name, func() error {
					live, err := provider.Find(p.id)
					if err != nil {
						return err
					}
					if live.ID != p.id || live.Off != p.off {
						return errChanged
					}
					return provider.SetOff(p.id, !p.off)
				})
			})
		})
		credentials := "上游密钥"
		if p.login != "" {
			credentials = "订阅账号"
		}
		models := d.providerTab == "可用模型"
		row(c, 45).Gap(13).Children(func() {
			tabButton(c, credentials, !models, func() { d.providerTab = "" })
			tabButton(c, "可用模型", models, func() { d.providerTab = "可用模型" })
			ui.Spacer(c)
			action(c, "供应商请求记录", func() { d.requests(stats.Query{Period: d.query.Period, Provider: p.id}) }).Height(32).Gap(4).Children(func() {
				label(c, "请求记录", 14, ink)
				icon(c, "next", 15, ink)
			})
		})
		rule(c)
		if models {
			d.providerModels(c, p)
			return
		}
		scrollPage(c, credentials, func() {
			row(c, 56).Gap(8).Children(func() {
				if p.login != "" {
					label(c, fmt.Sprintf("%d 个账号", len(p.accounts)), 14, body)
					ui.Spacer(c)
					button(c, "账号额度", false, func() { d.selectTab("额度") })
					button(c, "＋ 登录账号", false, func() { d.startSignIn(p.login, p.name, p.plugin) })
				} else {
					label(c, fmt.Sprintf("共 %d 把密钥", len(p.keys)), 14, body)
					ui.Spacer(c)
					button(c, "＋ 添加密钥", false, func() { d.addUpstreamKey(p) })
				}
			})
			rule(c)
			for _, a := range p.accounts {
				d.accountRow(c.Key(a.User), p, a)
			}
			for i, k := range p.keys {
				d.upstreamRow(c.Key(k.ID), p, k, i)
			}
			row(c, 53).Gap(12).Children(func() {
				label(c, "路由策略", 14, body)
				ui.Spacer(c)
				selectValue(c, "路由策略", p.routing, routes[:10], func(strategy string) {
					d.change("已更新路由策略", func() error {
						live, err := provider.Find(p.id)
						if err != nil {
							return err
						}
						if live.Routing != p.routing {
							return errChanged
						}
						return provider.SetRouting(p.id, strategy)
					})
				}).Width(196).Disabled(d.saving || d.providers.busy)
			})
			rule(c)
			d.showUsage(c, p.id, false)
		})
	})
}

// Keep the original stored endpoint when it contains a private query, token
// or user information. Only public addresses enter the form.
type endpoints struct{ chat, responses, anthropic, gemini string }

func publicEndpoint(s string) bool {
	if s == "" {
		return true
	}
	u, err := url.Parse(s)
	return err == nil && u.User == nil && u.RawQuery == "" && u.Fragment == "" && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
}
func addresses(p *provider.Provider) endpoints {
	return endpoints{p.Chat, p.Responses, p.Anthropic, p.Gemini}
}
func (e endpoints) apply(p *provider.Provider) error {
	for _, s := range []string{e.chat, e.responses, e.anthropic, e.gemini} {
		if !publicEndpoint(s) {
			return fmt.Errorf("请使用 HTTP 或 HTTPS 地址，凭据请填写在密钥栏")
		}
	}
	p.Chat, p.Responses, p.Anthropic, p.Gemini = e.chat, e.responses, e.anthropic, e.gemini
	return nil
}
func (e *endpoints) fields(c *ui.Context) {
	input(c, "OpenAI Chat", "https://…/v1", &e.chat)
	input(c, "OpenAI Responses", "https://…/v1", &e.responses)
	input(c, "Anthropic Messages", "https://…", &e.anthropic)
	input(c, "Google Gemini", "https://…/v1beta", &e.gemini)
}

func (d *desktop) addProvider() {
	if d.providers.data == nil {
		return
	}
	var p provider.Provider
	var preset provider.PresetDef
	var urls endpoints
	var key, models string
	presets := d.providers.data.presets
	names := []string{"自定义供应商"}
	for _, v := range presets {
		names = append(names, v.Name+"   /   "+v.ID)
	}
	current := names[0]
	form := &sheet{title: "添加供应商", submit: "添加供应商", width: 580}
	form.body = func(c *ui.Context) {
		ui.Combobox(c.Key("供应商预设"), &current, names).Label("供应商预设").FontSize(14).FillWidth().Height(36).Background(soft).Border(1, line).OnChange(func() {
			i := slices.Index(names, current)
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
					form.issue = errorText(err)
					return
				}
			}
			if preset.ID == selected.ID {
				return
			}
			p, preset = next, selected
			urls = addresses(&p)
			// Secrets are scoped to the selected endpoint.
			key, models, form.issue = "", "", ""
		})
		c = c.Key(preset.ID)
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			flex(ui.Column(c)).Children(func() { input(c, "显示名称", "供应商名称", &p.Name) })
			flex(ui.Column(c)).Children(func() { input(c, "供应商 ID", "留空自动生成", &p.ID) })
		})
		if !preset.NoKey {
			input(c, "API Key", fallback(preset.KeyHint, "输入密钥"), &key).Password()
		}
		urls.fields(c)
		area(c, "模型 ID   /   每行一个，留空使用供应商列表", &models, 106)
	}
	form.apply = func(context.Context) (string, error) {
		if strings.TrimSpace(p.Name) == "" {
			return "", fmt.Errorf("请填写显示名称")
		}
		if err := urls.apply(&p); err != nil {
			return "", err
		}
		p.Key = strings.TrimSpace(key)
		p.Models = splitList(models)
		if preset.ID != "" && !preset.NoKey && p.Key == "" {
			return "", fmt.Errorf("请填写 API Key")
		}
		return provider.Add(p)
	}
	form.success = func(id string) {
		d.providerMenu = collection{selected: id}
		d.providerTab = ""
		d.tell("已添加供应商")
	}
	d.promptSheet(form)
}

func (d *desktop) editAddresses(id string) {
	d.prepare("编辑配置", func(context.Context) (*sheet, error) {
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
		return &sheet{title: "编辑供应商", body: func(c *ui.Context) {
			input(c, "显示名称", "供应商名称", &name)
			e.fields(c)
			paragraph(c, "保存后，原有密钥将用于这些地址。")
			linkRow(c, "删除供应商", id, func() {
				d.confirm("删除 "+oldName, "删除此供应商及其上游密钥。使用它的模型和路由组可能无法继续工作。", "删除", func() error { return provider.Delete(id) })
			})
		}, apply: func(context.Context) (string, error) {
			latest, err := provider.Find(id)
			if err != nil {
				return "", err
			}
			if latest.Name != oldName || addresses(latest) != before || latest.ID != id {
				return "", errChanged
			}
			if err := e.apply(latest); err != nil {
				return "", err
			}
			latest.Name = strings.TrimSpace(name)
			return "", provider.Save(*latest)
		}}, nil
	})
}

func (d *desktop) refetchModels(p providerInfo) {
	d.promptSheet(&sheet{title: "重新拉取模型", submit: "拉取", body: func(c *ui.Context) {
		paragraph(c, "向 "+p.host+" 请求最新模型列表并更新本机缓存。")
	}, apply: func(ctx context.Context) (string, error) {
		live, err := provider.Find(p.id)
		if err != nil {
			return "", err
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		ms, _, err := live.Refetch(ctx)
		return fmt.Sprintf("已读取 %d 个模型", len(ms)), err
	}, success: d.tell})
}

func (d *desktop) testModel(p providerInfo) {
	names := make([]string, len(p.models))
	for i, m := range p.models {
		names[i] = m.id
	}
	if len(names) == 0 {
		return
	}
	model := names[0]
	d.promptSheet(&sheet{title: "测试模型   /   " + p.name, submit: "发送测试", body: func(c *ui.Context) {
		choice(c, "模型", &model, names)
		paragraph(c, "Magpie 会向供应商发送实际测试请求，可能产生用量费用。")
	}, apply: func(ctx context.Context) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, 75*time.Second)
		defer cancel()
		live, err := provider.Find(p.id)
		if err != nil {
			return "", err
		}
		results := live.TestModels(ctx, []string{model})
		if len(results) == 0 {
			return "", fmt.Errorf("此模型未返回测试结果")
		}
		result := results[0]
		if !result.OK {
			return "", fmt.Errorf("%s", redact.Scrub(fallback(result.Error, "模型测试失败")))
		}
		return fmt.Sprintf("成功    /    %s    /    HTTP %d    /    %s", result.Protocol, result.Status, seconds(result.Millis)), nil
	}, success: func(result string) {
		d.promptSheet(&sheet{title: "测试结果", body: func(c *ui.Context) { keyValue(c, "模型", model); paragraph(c, result) }})
	}})
}
