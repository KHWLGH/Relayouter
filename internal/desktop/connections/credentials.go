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
	"github.com/yetone/magpie/relayouter/internal/i18n"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

// Magpie accepts Gemini on a key in addition to the three protocols
// it tries automatically when translating a request.
var keyProtocols = []widgets.NamedValue{
	{Value: "", Name: "跟随供应商"}, {Value: string(provider.Chat), Name: "OpenAI Chat"},
	{Value: string(provider.Responses), Name: "OpenAI Responses"}, {Value: string(provider.Anthropic), Name: "Anthropic Messages"},
	{Value: string(provider.Gemini), Name: "Gemini"},
}

func currentKeyProvider(p ProviderInfo) (*provider.Provider, error) {
	live, err := p.requestTarget()
	if err != nil || live.Account != nil {
		return nil, core.ErrChanged
	}
	return live, nil
}

func sameKey(a, b provider.KeyInfo) bool {
	return a.ID != "" && a.ID == b.ID && a.Masked == b.Masked && a.On == b.On &&
		a.Active == b.Active && a.Name == b.Name && a.Protocol == b.Protocol &&
		a.Plan == b.Plan && a.Weight == b.Weight && sameExpiry(a.OffUntil, b.OffUntil) &&
		(a.AccessKey == b.AccessKey || a.AccessKey != nil && b.AccessKey != nil && *a.AccessKey == *b.AccessKey)
}

// A single row may still be current after edits to a different key.
func currentKey(p ProviderInfo, k provider.KeyInfo) (*provider.Provider, error) {
	live, err := currentKeyProvider(p)
	if err != nil {
		return nil, err
	}
	found := false
	for _, key := range live.KeyList() {
		if key.ID != k.ID {
			continue
		}
		if found || !sameKey(key, k) {
			return nil, core.ErrChanged
		}
		found = true
	}
	if !found {
		return nil, core.ErrChanged
	}
	return live, nil
}

func currentKeyList(p ProviderInfo) error {
	live, err := currentKeyProvider(p)
	if err != nil {
		return err
	}
	if !slices.EqualFunc(live.KeyList(), p.Keys, sameKey) {
		return core.ErrChanged
	}
	return nil
}

func (d *Manager) upstreamRows(c *ui.Context, p ProviderInfo, view *credentialList) {
	for i, k := range p.Keys {
		d.upstreamRow(c.Key(k.ID), p, k, i, view)
	}
}

func (d *Manager) upstreamRow(c *ui.Context, p ProviderInfo, k provider.KeyInfo, i int, view *credentialList) {
	note := view.keyStatus(p, k).summary
	display := keyForDisplay(k, i)
	if !keyMatches(view.query, display, note) {
		if view.read != nil && view.read.id == k.ID {
			view.hide()
		}
		if i == len(p.Keys)-1 && view.shown == 0 {
			widgets.Row(c, 42).Center().Children(func() {
				widgets.Label(c, "没有匹配的密钥", 13, widgets.Body)
			})
		}
		return
	}
	view.shown++
	name := display.Name
	busy := d.Saving || d.Providers.Busy
	canPause := p.canPauseKey(k)
	keyID := stats.SessionID("provider", k.ID)
	requests := func() {
		d.Host.Requests(stats.Query{Period: d.Query.Period, Provider: p.ID, UpstreamKey: keyID})
	}
	edit := func() { d.ManageKey(p, k) }
	replace := func() { d.replaceKey(p, k) }
	remove := func() { d.confirmKeyRemoval(p, k) }
	menu := func(m *ui.Menu) {
		if m.Item(i18n.T("测试密钥")).Disabled(busy).Chosen() {
			d.testUpstreamKeys(p, k.ID, view)
		}
		if m.Item(i18n.T("查看请求")).Chosen() {
			requests()
		}
		if k.On && !k.Active && m.Item(i18n.T("设为首选")).Disabled(busy).Chosen() {
			d.Host.Change("已设为首选密钥", func() error {
				if _, err := currentKey(p, k); err != nil {
					return err
				}
				return provider.UseKey(p.ID, k.ID)
			})
		}
		m.Separator()
		if m.Item(i18n.T("编辑密钥")).Disabled(busy).Chosen() {
			edit()
		}
		if m.Item(i18n.T("替换密钥")).Disabled(busy).Chosen() {
			replace()
		}
		if k.On || k.OffUntil != nil {
			item := m.Submenu(i18n.T("临时停用"), d.pauseMenu("密钥", func(pause time.Duration) error {
				return p.setKeyEnabled(k, false, pause)
			})).Disabled(busy || !canPause)
			if !canPause {
				item.Tooltip(lastKeyHint)
			}
		}
		if m.Item(i18n.T("消费上限")).Chosen() {
			d.EditSpendLimit(p.ID, k.ID, "", false)
		}
		if p.showKeyBalance(k.ID) && m.Item(i18n.T("手动余额")).Chosen() {
			d.editKeyBalance(p, k)
		}
		m.Separator()
		if m.Item(i18n.T("移除密钥")).Disabled(busy || !canPause).Chosen() {
			remove()
		}
	}
	width := d.credentialWidth()
	ui.Row(c.Key(k.ID)).FillWidth().MinHeight(57).PaddingY(4).Shrink(0).AlignItems(ui.Center).Gap(4).Children(func() {
		if view.selected != nil {
			view.selectionRow(c, k, name)
			return
		}
		widgets.Flex(widgets.Action(c, "编辑密钥 "+k.ID, edit)).PopoverMenu(menu).
			Justify(ui.Start).Padding(5, 7).Children(func() {
			widgets.Flex(ui.Column(c)).Gap(4).Children(func() {
				providerText(c, name, 14, 620, widgets.Ink)
				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
					widgets.Label(c, k.Masked, 12, widgets.Body).Font(widgets.Tokens.Font.Mo).Shrink(0)
					switch {
					case k.Active:
						widgets.Label(c, "首选", 12, widgets.Ink).FontWeight(600)
					case !k.On && k.OffUntil == nil:
						widgets.Label(c, "已停用", 12, widgets.Body)
					}
				})
			})
		})
		if width >= 440 && d.Page != nil {
			if u, ok := d.Page.Keys[keyID]; ok {
				count := widgets.Number(u.Calls) + " 次"
				widgets.Tip(c, widgets.TextAction(c, "上游请求 "+k.ID, requests).Height(30).MaxWidth(92), i18n.T("查看此密钥的请求，共")+" "+i18n.T(count)).Children(func() {
					widgets.Label(c, count, 12, widgets.Body)
				})
			}
		}
		d.keyAccessButtons(c, view, p, k)
		widgets.MoreMenu(c, "密钥管理 "+name, menu)
		tip := widgets.SwitchText(k.On) + "密钥"
		if !canPause {
			tip = lastKeyHint
		} else if k.OffUntil != nil {
			tip = pauseStatus(k.OffUntil) + "，点击提前启用"
		}
		on := k.On
		widgets.Tip(c, widgets.Switch(c.Key("启用 "+k.ID), &on).Label(i18n.T("启用")+" "+name), tip).Disabled(busy || !canPause).OnChange(func() {
			d.Host.Change("已"+widgets.SwitchText(k.On)+"密钥", func() error {
				return p.setKeyEnabled(k, !k.On, 0)
			})
		})
	})
	view.showKey(c, k)
	if k.OffUntil != nil {
		widgets.Label(c, pauseStatus(k.OffUntil), 12, widgets.Body).PaddingX(7).MarginBottom(6)
	}
	if note != "" {
		widgets.Tip(c, ui.Text(c, i18n.T(note)).FillWidth().PaddingX(7).MarginBottom(7).FontSize(12).TextColor(widgets.Body).LineHeight(1.4), note)
	}
	widgets.Rule(c)
}

// Apply the three editable fields with one provider.Save. Magpie stores
// weights as a whole part plus the full tenths when fractional.
func saveKeyDetails(p ProviderInfo, k provider.KeyInfo, name, weight, protocol string) error {
	n, err := provider.ParseWeight(weight)
	if err != nil {
		return fmt.Errorf("路由权重应在 0.1 到 1000 之间，最多一位小数")
	}
	proto := provider.Protocol(protocol)
	if proto != k.Protocol && !slices.ContainsFunc(keyProtocols, func(p widgets.NamedValue) bool { return p.Value == protocol }) {
		return fmt.Errorf("请选择支持的协议")
	}
	keySettingsMu.Lock()
	defer keySettingsMu.Unlock()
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
	return providerSaveError(provider.Save(*live))
}

func (d *Manager) ManageKey(p ProviderInfo, k provider.KeyInfo) {
	d.Host.Prepare("编辑上游密钥", func(ctx context.Context) (*core.Sheet, error) {
		live, err := currentKey(p, k)
		if err != nil {
			return nil, err
		}
		return d.keyDetailsSheet(p, k, live), ctx.Err()
	})
}

func (d *Manager) keyDetailsSheet(p ProviderInfo, k provider.KeyInfo, live *provider.Provider) *core.Sheet {
	name, proto := k.Name, string(k.Protocol)
	protocols := keyProtocols
	if !slices.ContainsFunc(protocols, func(v widgets.NamedValue) bool { return v.Value == proto }) {
		protocols = append(slices.Clone(protocols), widgets.NamedValue{Value: proto, Name: "保留原有协议"})
	}
	options := d.keySettings(p, k, live)
	routing := routingOfCredential(live, k.ID, live.Concurrency())
	query := failedKeyQuery(p.ID, k.ID)
	var history core.Dataset[stats.Page]
	originalWeight := k.Weight
	if originalWeight == 0 {
		originalWeight = 1
	}
	weight := strconv.FormatFloat(originalWeight, 'f', -1, 64)
	s := &core.Sheet{Title: "编辑上游密钥", Back: true}
	s.Dirty = func() bool {
		n, err := provider.ParseWeight(weight)
		return err != nil || n != originalWeight || strings.TrimSpace(name) != strings.TrimSpace(k.Name) || proto != string(k.Protocol)
	}
	canLeave := func() bool {
		if s.Dirty() {
			s.Issue = "请先保存或还原名称、权重和协议的更改"
			return false
		}
		s.Issue = ""
		return true
	}
	s.Body = func(c *ui.Context) {
		widgets.KeyValue(c, p.Name, k.Masked)
		keySettingsRow(c, options, func(next *core.Sheet) {
			if canLeave() {
				next.Issue = ""
				d.Host.PromptSheet(next)
			}
		})
		if k.OffUntil != nil {
			widgets.KeyValue(c, "状态", pauseStatus(k.OffUntil))
		}
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "名称", "显示名称", &name) })
			ui.Column(c).Width(124).Children(func() { widgets.Input(c, "路由权重", "默认 1", &weight) })
		})
		widgets.NamedChoice(c, "协议", &proto, protocols)
		widgets.Row(c, 52).PaddingTop(6).Gap(8).Children(func() {
			widgets.Heading(c, "密钥管理")
			ui.Spacer(c)
			widgets.IconButton(c, "switch", "替换密钥", false, func() { d.replaceKey(p, k) })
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
		d.keyFailureLink(c, query, &history, canLeave)
		target := keyTarget{info: p, key: k, ref: k.ID}
		d.credentialRoutingLinks(c, target, target.keyName(), routing, canLeave)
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
	}
	s.Apply = func(ctx context.Context) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return "", saveKeyDetails(p, k, name, weight, proto)
	}
	s.Opened = func() {
		// The history is a one-shot read. Allow prepared child sheets to
		// return here without loading it again.
		s.Opened = nil
		if index := d.Index; index != nil {
			core.LoadData(d.Runtime, &history, false, func(ctx context.Context) (*stats.Page, error) {
				return index.Read(ctx, query)
			})
		}
	}
	s.Dismiss = func() { core.DiscardData(&history) }
	return s
}

func (d *Manager) confirmKeyRemoval(p ProviderInfo, k provider.KeyInfo) {
	d.confirmKeyRemovals(p, []provider.KeyInfo{k})
}
