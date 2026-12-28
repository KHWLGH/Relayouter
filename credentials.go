package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// Magpie accepts Gemini on a key in addition to the three protocols
// it tries automatically when translating a request.
var keyProtocols = []namedValue{
	{"", "跟随供应商"}, {string(provider.Chat), "OpenAI Chat"},
	{string(provider.Responses), "OpenAI Responses"}, {string(provider.Anthropic), "Anthropic Messages"},
	{string(provider.Gemini), "Gemini"},
}

func (d *desktop) addUpstreamKey(p providerInfo) {
	var name, key string
	var proto string
	d.promptSheet(&sheet{title: "添加上游密钥   /   " + p.name, submit: "添加", body: func(c *ui.Context) {
		keyValue(c, "发送到", p.host)
		input(c, "名称", "选填", &name)
		input(c, "API Key", "输入新的密钥", &key).Password()
		namedChoice(c, "协议", &proto, keyProtocols)
	}, apply: func(context.Context) (string, error) {
		if strings.TrimSpace(key) == "" {
			return "", fmt.Errorf("请输入密钥")
		}
		latest, err := provider.Find(p.id)
		if err != nil {
			return "", err
		}
		if latest.ID != p.id || latest.Host() != p.host {
			return "", errChanged
		}
		return "", provider.AddKey(p.id, name, key, provider.Protocol(proto))
	}})
}

// Resolve the displayed key against a fresh provider. A key may have
// moved from the first position to the regular list since it was shown.
func currentKey(p providerInfo, k provider.KeyInfo) (*provider.Provider, error) {
	live, err := provider.Find(p.id)
	if err != nil {
		return nil, err
	}
	if live.ID != p.id || live.Host() != p.host {
		return nil, errChanged
	}
	for _, key := range live.KeyList() {
		if key.ID == k.ID && key.Masked == k.Masked && key.On == k.On && key.Active == k.Active && key.Name == k.Name && key.Protocol == k.Protocol && key.Weight == k.Weight {
			return live, nil
		}
	}
	return nil, errChanged
}

func (d *desktop) upstreamRow(c *ui.Context, p providerInfo, k provider.KeyInfo, i int) {
	name := fallback(k.Name, fmt.Sprintf("密钥 %02d", i+1))
	keyID := stats.SessionID("provider", k.ID)
	narrow := d.contentWidth < 685
	enabled := func() {
		on := k.On
		ui.Switch(c.Key("启用 "+k.ID), &on).Label("启用 " + name).Tooltip(switchText(k.On) + "密钥").Disabled(d.saving || d.providers.busy).OnChange(func() {
			d.change("已"+switchText(k.On)+name, func() error {
				if _, err := currentKey(p, k); err != nil {
					return err
				}
				return provider.SetKeyOn(p.id, k.ID, !k.On)
			})
		})
	}
	actions := func() {
		link := "请求记录"
		if d.page != nil {
			if u, ok := d.page.Keys[keyID]; ok {
				link = number(u.Calls) + " 次"
			}
		}
		action(c, "上游请求 "+k.ID, func() {
			d.requests(stats.Query{Period: d.query.Period, Provider: p.id, UpstreamKey: keyID})
		}).Size(82, 33).Tooltip("查看此密钥的请求").Children(func() {
			label(c, link+" ↗", 13, body)
		})
		if narrow {
			ui.Spacer(c)
		}
		button(c, "替换", false, func() { d.replaceKey(p, k) })
		button(c, "编辑", false, func() { d.manageKey(p, k) })
	}
	row(c, 57).Gap(8).Children(func() {
		flex(action(c, "编辑密钥 "+k.ID, func() { d.manageKey(p, k) })).Justify(ui.Start).Height(49).PaddingX(6).Children(func() {
			flex(ui.Column(c)).Gap(3).Children(func() {
				label(c, name, 14, ink).FontWeight(600).Tooltip(name)
				label(c, k.Masked, 12, body).Font(tokens.Font.Mo)
			})
		})
		if k.Active {
			label(c, "首选", 13, ink).Width(62).TextAlign(ui.Center).FontWeight(650)
		} else if k.On {
			action(c, "首选 "+k.ID, func() {
				d.change("已将 "+name+" 设为首选", func() error {
					if _, err := currentKey(p, k); err != nil {
						return err
					}
					return provider.UseKey(p.id, k.ID)
				})
			}).Size(62, 32).Disabled(d.saving || d.providers.busy).Children(func() { label(c, "设为首选", 13, ink) })
		} else {
			label(c, "已停用", 13, body).Width(62).TextAlign(ui.Center)
		}
		if !narrow {
			actions()
		}
		enabled()
	})
	if narrow {
		row(c, 44).Gap(8).PaddingBottom(10).Children(actions)
	}
	rule(c)
}

func (d *desktop) replaceKey(p providerInfo, k provider.KeyInfo) {
	d.editText("替换 "+fallback(k.Name, k.Masked), "新密钥", "", true, func(v string) error {
		if v == "" {
			return fmt.Errorf("请输入新密钥")
		}
		if _, err := currentKey(p, k); err != nil {
			return err
		}
		_, _, err := provider.ReplaceKey(p.id, k.ID, v)
		return err
	})
}

// Apply the three editable fields with one provider.Save. Magpie stores
// weights as a whole part plus the full tenths when fractional.
func saveKeyDetails(p providerInfo, k provider.KeyInfo, name, weight, protocol string) error {
	n, err := provider.ParseWeight(weight)
	if err != nil {
		return fmt.Errorf("路由权重应在 0.1 到 1000 之间，最多一位小数")
	}
	proto := provider.Protocol(protocol)
	if !slices.ContainsFunc(keyProtocols, func(p namedValue) bool { return p.value == protocol }) {
		return fmt.Errorf("请选择支持的协议")
	}
	live, err := currentKey(p, k)
	if err != nil {
		return err
	}
	tenths := provider.WeightTenths(n)
	whole := tenths / 10
	if whole <= 1 {
		whole = 0
	}
	if tenths%10 == 0 {
		tenths = 0
	}
	name = strings.TrimSpace(name)
	if live.Key != "" && provider.KeyID(live.Key) == k.ID {
		live.KeyName, live.KeyProtocol, live.KeyWeight, live.KeyWeightTenths = name, proto, whole, tenths
	} else {
		i := slices.IndexFunc(live.Keys, func(v provider.KeyAccount) bool { return provider.KeyID(v.Key) == k.ID })
		if i < 0 {
			return errChanged
		}
		v := &live.Keys[i]
		v.Name, v.Protocol, v.Weight, v.WeightTenths = name, proto, whole, tenths
	}
	return provider.Save(*live)
}

func (d *desktop) manageKey(p providerInfo, k provider.KeyInfo) {
	name, proto := k.Name, string(k.Protocol)
	weight := "1"
	if k.Weight != 0 {
		weight = strconv.FormatFloat(k.Weight, 'f', -1, 64)
	}
	d.promptSheet(&sheet{title: "编辑上游密钥", body: func(c *ui.Context) {
		keyValue(c, p.name, k.Masked)
		input(c, "名称", "显示名称", &name)
		input(c, "路由权重", "默认 1", &weight)
		namedChoice(c, "协议", &proto, keyProtocols)
		if d.page != nil {
			if u, ok := d.page.Keys[stats.SessionID("provider", k.ID)]; ok {
				sectionLabel(c, periods[d.query.Period]+"用量")
				keyValue(c, "请求 / Token", number(u.Calls)+"   /   "+number(u.Tokens))
				keyValue(c, "预估费用", fmt.Sprintf("$%.4f", u.Cost))
			}
		}
		sectionLabel(c, "密钥管理")
		linkRow(c, "移除密钥", "从此供应商中删除", func() {
			d.confirm("移除密钥", "从 "+p.name+" 移除 "+fallback(k.Name, k.Masked)+"。", "移除", func() error {
				if _, err := currentKey(p, k); err != nil {
					return err
				}
				return provider.RemoveKey(p.id, k.ID)
			})
		})
	}, apply: func(context.Context) (string, error) { return "", saveKeyDetails(p, k, name, weight, proto) }})
}

func (d *desktop) editText(title, field, value string, private bool, save func(string) error) {
	d.promptSheet(&sheet{title: title, body: func(c *ui.Context) {
		e := input(c, field, "", &value)
		if private {
			e.Password()
		}
	}, apply: func(context.Context) (string, error) { return "", save(strings.TrimSpace(value)) }})
}

func (d *desktop) accountRow(c *ui.Context, p providerInfo, a provider.Login) {
	name := fallback(p.aliases[a.User], a.User)
	row(c, 58).Gap(10).Children(func() {
		flex(ui.Column(c)).Gap(3).Children(func() {
			label(c, display(name), 14, ink).FontWeight(600).Tooltip(a.User)
			label(c, fallback(a.Plan, enabledText(a.On)), 13, body)
		})
		if a.Active {
			label(c, "当前账号", 13, body)
		} else if a.On {
			button(c, "切换", false, func() { d.change("已切换账号", func() error { return provider.SwitchLogin(p.login, a.User) }) }).Disabled(d.saving || d.providers.busy)
		}
		button(c, "别名", false, func() {
			d.editText("账号别名", "显示名称", p.aliases[a.User], false, func(v string) error { return provider.SetAccountName(p.id, a.User, v) })
		})
		on := a.On
		ui.Switch(c.Key("登录 "+a.User), &on).Label("启用账号 " + name).Disabled(d.saving || d.providers.busy).OnChange(func() {
			d.change("已"+switchText(a.On)+"账号", func() error { return provider.SetLoginOn(p.login, a.User, !a.On) })
		})
	})
	rule(c)
}
