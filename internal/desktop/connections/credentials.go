package connections

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// Magpie accepts Gemini on a key in addition to the three protocols
// it tries automatically when translating a request.
var keyProtocols = []widgets.NamedValue{
	{Value: "", Name: "跟随供应商"}, {Value: string(provider.Chat), Name: "OpenAI Chat"},
	{Value: string(provider.Responses), Name: "OpenAI Responses"}, {Value: string(provider.Anthropic), Name: "Anthropic Messages"},
	{Value: string(provider.Gemini), Name: "Gemini"},
}

func (d *Manager) addUpstreamKey(p ProviderInfo) {
	var name, key string
	var proto string
	d.Host.PromptSheet(&core.Sheet{Title: "添加上游密钥   /   " + p.Name, Submit: "添加", Body: func(c *ui.Context) {
		widgets.KeyValue(c, "发送到", p.Host)
		widgets.Input(c, "名称", "选填", &name)
		widgets.Input(c, "API Key", "输入新的密钥", &key).Password()
		widgets.NamedChoice(c, "协议", &proto, keyProtocols)
	}, Apply: func(context.Context) (string, error) {
		if strings.TrimSpace(key) == "" {
			return "", fmt.Errorf("请输入密钥")
		}
		latest, err := provider.Find(p.ID)
		if err != nil {
			return "", err
		}
		if latest.ID != p.ID || latest.Host() != p.Host {
			return "", core.ErrChanged
		}
		return "", provider.AddKey(p.ID, name, key, provider.Protocol(proto))
	}})
}

// Resolve the displayed key against a fresh provider. A key may have
// moved from the first position to the regular list since it was shown.
func currentKey(p ProviderInfo, k provider.KeyInfo) (*provider.Provider, error) {
	live, err := provider.Find(p.ID)
	if err != nil {
		return nil, err
	}
	if live.ID != p.ID || live.Host() != p.Host {
		return nil, core.ErrChanged
	}
	for _, key := range live.KeyList() {
		if key.ID == k.ID && key.Masked == k.Masked && key.On == k.On && key.Active == k.Active && key.Name == k.Name && key.Protocol == k.Protocol && key.Weight == k.Weight {
			return live, nil
		}
	}
	return nil, core.ErrChanged
}

func (d *Manager) upstreamRow(c *ui.Context, p ProviderInfo, k provider.KeyInfo, i int) {
	name := widgets.Fallback(k.Name, fmt.Sprintf("密钥 %02d", i+1))
	keyID := stats.SessionID("provider", k.ID)
	enabled := func() {
		on := k.On
		ui.Switch(c.Key("启用 "+k.ID), &on).Label("启用 " + name).Tooltip(widgets.SwitchText(k.On) + "密钥").Disabled(d.Saving || d.Providers.Busy).OnChange(func() {
			d.Host.Change("已"+widgets.SwitchText(k.On)+name, func() error {
				if _, err := currentKey(p, k); err != nil {
					return err
				}
				return provider.SetKeyOn(p.ID, k.ID, !k.On)
			})
		})
	}
	link := "请求记录"
	if d.Page != nil {
		if u, ok := d.Page.Keys[keyID]; ok {
			link = widgets.Number(u.Calls) + " 次"
		}
	}
	requests := func() {
		d.Host.Requests(stats.Query{Period: d.Query.Period, Provider: p.ID, UpstreamKey: keyID})
	}
	widgets.Row(c, 59).Gap(4).Children(func() {
		widgets.Flex(widgets.Action(c, "编辑密钥 "+k.ID, func() { d.manageKey(p, k) })).PopoverMenu(func(m *ui.Menu) {
			if m.Item("查看请求").Chosen() {
				requests()
			}
			if m.Item("编辑密钥").Chosen() {
				d.manageKey(p, k)
			}
			if m.Item("替换密钥").Chosen() {
				d.replaceKey(p, k)
			}
		}).Justify(ui.Start).Height(49).PaddingX(6).Children(func() {
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				widgets.Label(c, name, 14, widgets.Ink).FontWeight(600).Tooltip(name)
				widgets.Label(c, k.Masked, 12, widgets.Body).Font(widgets.Tokens.Font.Mo)
			})
		})
		widgets.Action(c, "上游请求 "+k.ID, requests).Width(73).Height(30).Gap(4).Tooltip("查看此密钥的请求").Children(func() {
			widgets.Icon(c, "02-Requests", 14, widgets.Body)
			widgets.Label(c, link, 12, widgets.Ink)
		})
		if k.Active {
			widgets.Label(c, "首选", 13, widgets.Ink).Width(62).TextAlign(ui.Center).FontWeight(650)
		} else if k.On {
			widgets.Action(c, "首选 "+k.ID, func() {
				d.Host.Change("已将 "+name+" 设为首选", func() error {
					if _, err := currentKey(p, k); err != nil {
						return err
					}
					return provider.UseKey(p.ID, k.ID)
				})
			}).Size(62, 32).Disabled(d.Saving || d.Providers.Busy).Children(func() { widgets.Label(c, "设为首选", 13, widgets.Ink) })
		} else {
			widgets.Label(c, "已停用", 13, widgets.Body).Width(62).TextAlign(ui.Center)
		}
		widgets.Quick(c, "switch", "替换密钥", func() { d.replaceKey(p, k) })
		widgets.Quick(c, "edit", "编辑密钥", func() { d.manageKey(p, k) })
		enabled()
	})
	widgets.Rule(c)
}

func (d *Manager) replaceKey(p ProviderInfo, k provider.KeyInfo) {
	d.Host.EditText("替换 "+widgets.Fallback(k.Name, k.Masked), "新密钥", "", true, func(v string) error {
		if v == "" {
			return fmt.Errorf("请输入新密钥")
		}
		if _, err := currentKey(p, k); err != nil {
			return err
		}
		_, _, err := provider.ReplaceKey(p.ID, k.ID, v)
		return err
	})
}

// Apply the three editable fields with one provider.Save. Magpie stores
// weights as a whole part plus the full tenths when fractional.
func saveKeyDetails(p ProviderInfo, k provider.KeyInfo, name, weight, protocol string) error {
	n, err := provider.ParseWeight(weight)
	if err != nil {
		return fmt.Errorf("路由权重应在 0.1 到 1000 之间，最多一位小数")
	}
	proto := provider.Protocol(protocol)
	if !slices.ContainsFunc(keyProtocols, func(p widgets.NamedValue) bool { return p.Value == protocol }) {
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
			return core.ErrChanged
		}
		v := &live.Keys[i]
		v.Name, v.Protocol, v.Weight, v.WeightTenths = name, proto, whole, tenths
	}
	return provider.Save(*live)
}

func (d *Manager) manageKey(p ProviderInfo, k provider.KeyInfo) {
	name, proto := k.Name, string(k.Protocol)
	weight := "1"
	if k.Weight != 0 {
		weight = strconv.FormatFloat(k.Weight, 'f', -1, 64)
	}
	d.Host.PromptSheet(&core.Sheet{Title: "编辑上游密钥", Body: func(c *ui.Context) {
		widgets.KeyValue(c, p.Name, k.Masked)
		widgets.Input(c, "名称", "显示名称", &name)
		widgets.Input(c, "路由权重", "默认 1", &weight)
		widgets.NamedChoice(c, "协议", &proto, keyProtocols)
		if d.Page != nil {
			if u, ok := d.Page.Keys[stats.SessionID("provider", k.ID)]; ok {
				widgets.SectionLabel(c, widgets.Periods[d.Query.Period]+"用量")
				widgets.KeyValue(c, "请求 / Token", widgets.Number(u.Calls)+"   /   "+widgets.Number(u.Tokens))
				widgets.KeyValue(c, "预估费用", fmt.Sprintf("$%.4f", u.Cost))
			}
		}
		widgets.SectionLabel(c, "密钥管理")
		widgets.LinkRow(c, "移除密钥", "从此供应商中删除", func() {
			d.Host.Confirm("移除密钥", "从 "+p.Name+" 移除 "+widgets.Fallback(k.Name, k.Masked)+"。", "移除", func() error {
				if _, err := currentKey(p, k); err != nil {
					return err
				}
				return provider.RemoveKey(p.ID, k.ID)
			})
		})
	}, Apply: func(context.Context) (string, error) { return "", saveKeyDetails(p, k, name, weight, proto) }})
}

func (d *Manager) accountRow(c *ui.Context, p ProviderInfo, a provider.Login) {
	name := widgets.Fallback(p.aliases[a.User], a.User)
	widgets.Row(c, 58).Gap(10).Children(func() {
		widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
			widgets.Label(c, widgets.Display(name), 14, widgets.Ink).FontWeight(600).Tooltip(a.User)
			widgets.Label(c, widgets.Fallback(a.Plan, widgets.EnabledText(a.On)), 13, widgets.Body)
		})
		if a.Active {
			widgets.Label(c, "当前账号", 13, widgets.Body)
		} else if a.On {
			widgets.Button(c, "切换", false, func() {
				d.Host.Change("已切换账号", func() error { return provider.SwitchLogin(p.login, a.User) })
			}).Disabled(d.Saving || d.Providers.Busy)
		}
		widgets.Quick(c, "edit", "设置账号别名", func() {
			d.Host.EditText("账号别名", "显示名称", p.aliases[a.User], false, func(v string) error { return provider.SetAccountName(p.ID, a.User, v) })
		})
		on := a.On
		ui.Switch(c.Key("登录 "+a.User), &on).Label("启用账号 " + name).Disabled(d.Saving || d.Providers.Busy).OnChange(func() {
			d.Host.Change("已"+widgets.SwitchText(a.On)+"账号", func() error { return provider.SetLoginOn(p.login, a.User, !a.On) })
		})
	})
	widgets.Rule(c)
}
