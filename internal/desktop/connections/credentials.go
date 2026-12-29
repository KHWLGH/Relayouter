package connections

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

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
		if key.ID == k.ID && key.Masked == k.Masked && key.On == k.On && key.Active == k.Active &&
			key.Name == k.Name && key.Protocol == k.Protocol && key.Weight == k.Weight && sameExpiry(key.OffUntil, k.OffUntil) {
			return live, nil
		}
	}
	return nil, core.ErrChanged
}

func (d *Manager) upstreamRow(c *ui.Context, p ProviderInfo, k provider.KeyInfo, i int) {
	name := widgets.Fallback(k.Name, fmt.Sprintf("密钥 %02d", i+1))
	keyID := stats.SessionID("provider", k.ID)
	canPause := p.canPauseKey(k)
	enabled := func() {
		on := k.On
		tip := widgets.SwitchText(k.On) + "密钥"
		if !canPause {
			tip = lastKeyHint
		} else if k.OffUntil != nil {
			tip = pauseStatus(k.OffUntil) + "，点击提前启用"
		}
		widgets.Tip(c, ui.Switch(c.Key("启用 "+k.ID), &on).Label("启用 "+name), tip).Disabled(d.Saving || d.Providers.Busy || !canPause).OnChange(func() {
			d.Host.Change("已"+widgets.SwitchText(k.On)+name, func() error {
				return p.setKeyEnabled(k, !k.On, 0)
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
			if k.On || k.OffUntil != nil {
				item := m.Submenu("临时停用", d.pauseMenu(name, func(pause time.Duration) error {
					return p.setKeyEnabled(k, false, pause)
				})).Disabled(d.Saving || d.Providers.Busy || !canPause)
				if !canPause {
					item.Tooltip(lastKeyHint)
				}
			}
			if m.Item("消费上限").Chosen() {
				d.EditSpendLimit(p.ID, k.ID, "", false)
			}
			if p.showKeyBalance(k.ID) && m.Item("手动余额").Chosen() {
				d.editKeyBalance(p, k)
			}
			if m.Item("替换密钥").Chosen() {
				d.replaceKey(p, k)
			}
		}).Justify(ui.Start).Height(49).PaddingX(6).Children(func() {
			widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
				widgets.Tip(c, widgets.Label(c, name, 14, widgets.Ink).FontWeight(600), name)
				widgets.Label(c, k.Masked, 12, widgets.Body).Font(widgets.Tokens.Font.Mo)
			})
		})
		widgets.Tip(c, widgets.Action(c, "上游请求 "+k.ID, requests).Width(73).Height(30).Gap(4), "查看此密钥的请求").Children(func() {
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
		} else if k.OffUntil != nil {
			until := k.OffUntil.Local()
			widgets.Tip(c, ui.Column(c).Width(62).Gap(3), pauseStatus(k.OffUntil)).Children(func() {
				widgets.Label(c, until.Format("01/02"), 12, widgets.Body).FillWidth().TextAlign(ui.Center)
				widgets.Label(c, until.Format("15:04")+" 恢复", 12, widgets.Body).FillWidth().TextAlign(ui.Center)
			})
		} else {
			widgets.Label(c, "已停用", 13, widgets.Body).Width(62).TextAlign(ui.Center)
		}
		if d.credentialWidth() >= 435 {
			widgets.Quick(c, "switch", "替换密钥", func() { d.replaceKey(p, k) })
		}
		widgets.Quick(c, "edit", "编辑密钥", func() { d.manageKey(p, k) })
		remove := widgets.IconAction(c, "trash", "移除密钥 "+name, func() { d.confirmKeyRemoval(p, k) })
		if canPause {
			widgets.Tip(c, remove.Disabled(d.Saving || d.Providers.Busy), "移除密钥 "+name)
		} else {
			widgets.Tip(c, remove.Disabled(true), "仅剩一把可用密钥，请先启用其他密钥或删除供应商")
		}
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
		if k.OffUntil != nil {
			widgets.KeyValue(c, "状态", pauseStatus(k.OffUntil))
		}
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "名称", "显示名称", &name) })
			ui.Column(c).Width(124).Children(func() { widgets.Input(c, "路由权重", "默认 1", &weight) })
		})
		widgets.NamedChoice(c, "协议", &proto, keyProtocols)
		widgets.Row(c, 52).PaddingTop(6).Gap(8).Children(func() {
			widgets.Heading(c, "密钥管理")
			ui.Spacer(c)
			if k.On || k.OffUntil != nil {
				if !p.canPauseKey(k) {
					widgets.Tip(c, widgets.Label(c, "仅此密钥可用", 13, widgets.Body), lastKeyHint)
					return
				}
				b := widgets.IconButton(c, "clock", "临时停用", false, nil)
				if k.Active {
					widgets.Tip(c, b, "下一把启用的密钥将成为首选，这把密钥到期后恢复为备用")
				}
				b.PopoverMenuButton(d.pauseMenu("密钥", func(pause time.Duration) error {
					return p.setKeyEnabled(k, false, pause)
				}))
			}
		})
		widgets.Rule(c)
		limit := "设置每日、每月或累计上限"
		if value, ok := p.keyLimits[k.ID]; ok {
			limit = limitLabel(value)
		}
		widgets.LinkRow(c, "消费上限", limit, func() { d.EditSpendLimit(p.ID, k.ID, "", false) })
		if p.KeyBalanceAuth || k.BalanceAuth != nil {
			note := "使用供应商默认设置"
			if k.BalanceAuth != nil {
				note = "已设置独立查询令牌"
			}
			widgets.LinkRow(c, "独立余额账号", note, func() { d.editBalanceAuth(p, k) })
		}
		if p.showKeyBalance(k.ID) {
			note := "查看或移除已保存的金额"
			if p.OwnBalance {
				note = "校准金额、重置周期与赠款"
			}
			widgets.LinkRow(c, "手动余额", note, func() { d.editKeyBalance(p, k) })
		}
		if d.Page != nil {
			if u, ok := d.Page.Keys[stats.SessionID("provider", k.ID)]; ok {
				widgets.SectionLabel(c, widgets.Periods[d.Query.Period]+"用量")
				widgets.KeyValue(c, "请求 / Token", widgets.Number(u.Calls)+"   /   "+widgets.Number(u.Tokens))
				widgets.KeyValue(c, "预估费用", fmt.Sprintf("$%.4f", u.Cost))
			}
		}
		if p.canPauseKey(k) {
			widgets.LinkRow(c, "移除密钥", "从此供应商中删除", func() { d.confirmKeyRemoval(p, k) })
		} else {
			widgets.KeyValue(c, "移除密钥", "请先启用其他密钥")
		}
	}, Apply: func(context.Context) (string, error) { return "", saveKeyDetails(p, k, name, weight, proto) }})
}

func (d *Manager) confirmKeyRemoval(p ProviderInfo, k provider.KeyInfo) {
	d.Host.Confirm("移除密钥", "从 "+p.Name+" 移除 "+widgets.Fallback(k.Name, k.Masked)+"。", "移除", func() error {
		if _, err := currentKey(p, k); err != nil {
			return err
		}
		return provider.RemoveKey(p.ID, k.ID)
	})
}
