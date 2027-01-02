package widgets

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// ModelTier is present only on gateway options with an Agent-scoped tier.
type ModelTier struct {
	Agent, Scope                     string
	Fast, Ultra, UltraOK, Own, Extra bool
}

func (t ModelTier) next() (tier, action string) {
	if !t.Fast {
		return "priority", "开启快速"
	}
	if t.UltraOK && !t.Ultra {
		return "ultrafast", "开启极速"
	}
	return "", "关闭加速"
}

// Notice is used by both the permanent speed control and each lightning
// button. Decreasing the tier never requires a price confirmation.
func (t ModelTier) Notice(tier string) string {
	switch {
	case tier == "" || tier == "priority" && t.Fast || tier == "ultrafast" && t.Ultra:
		return ""
	case t.Extra:
		return i18n.T("Anthropic 会将加速请求计入额外用量。")
	case tier == "ultrafast":
		return i18n.T("极速可能产生额外费用。不支持极速的账号将使用快速模式。")
	case t.Own:
		return i18n.T("仅在供应商支持时使用快速模式，可能产生额外费用。")
	default:
		return i18n.T("加速可能产生额外费用。")
	}
}

type tierRequest struct {
	at         int
	value, key string
	tier       ModelTier
}

func (r *tierRequest) valid(rows []ModelOption) bool {
	if r.at < 0 || r.at >= len(rows) {
		return false
	}
	row := rows[r.at]
	return row.Value == r.value && row.Key == r.key && row.Tier == r.tier
}

func (p *ModelPicker) CancelTier() bool {
	if p.confirmTier == nil {
		return false
	}
	p.confirmTier, p.Focus = nil, true
	return true
}

func (p *ModelPicker) ConfirmingTier() bool { return p.confirmTier != nil }

var pickerBolt = Symbol("M13 2 4 14h7l-1 8 10-13h-8z")
var pickerDoubleBolt = Symbol("M9 3 2 13h5l-1 8 7-11H8z M19 3 12 13h5l-1 8 7-11h-5z")

func (p *ModelPicker) tierButton(c *ui.Context, v ModelView, at int, m ModelOption, height float32) {
	next, action := m.Tier.next()
	req := tierRequest{at: at, value: m.Value, key: m.Key, tier: m.Tier}
	label := i18n.T(action) + " " + m.Key
	tip := m.Tier.Agent + " · " + m.Name + "\n" + i18n.T(action)
	if next != "" {
		tip += "\n" + i18n.T("加速可能产生额外费用。")
	}
	button := RawTip(c, Action(c, "tier "+m.Value, func() {
		if v.Blocked || !req.valid(p.Rows) || p.filter != p.Search || p.confirmTier != nil {
			return
		}
		if next == "" {
			v.SaveTier(at, "")
			return
		}
		p.confirmTier = &req
	}).Label(label).Size(24, min(26, height)).Disabled(v.Blocked).KeepFocus(), tip)
	icon, color := pickerBolt, Body
	if m.Tier.Fast {
		if m.Tier.Ultra {
			icon = pickerDoubleBolt
		}
		button.Background(Ink)
		color = Reverse
	}
	button.Children(func() { ui.Icon(c, icon).Size(16, 16).TextColor(color) })
}

// Show the cost notice inside the existing picker. The search field and
// its Enter handler are absent until this explicit decision is complete.
func (p *ModelPicker) tierConfirmation(c *ui.Context, v ModelView, r *tierRequest) {
	if !r.valid(p.Rows) || v.SaveTier == nil || c.Shortcut(0, ui.KeyEscape) {
		p.CancelTier()
		return
	}
	next, action := r.tier.next()
	request := func(value string) {
		if !v.Blocked && p.confirmTier == r && r.valid(p.Rows) {
			p.CancelTier()
			v.SaveTier(r.at, value)
		}
	}
	notice := r.tier.Notice(next)
	panel := ui.Column(c.Key("model-tier-confirm")).FillWidth().Gap(5).PaddingX(6)
	if v.Height > 0 {
		panel.Height(v.Height - 1)
	} else {
		panel.MaxHeight(224)
	}
	panel.Children(func() {
		Row(c, 29).Gap(6).Children(func() {
			ui.Icon(c, pickerBolt).Size(16, 16).TextColor(Ink)
			Heading(c, "模型加速")
			RawTip(c, Flex(RawLabel(c, r.tier.Agent, 13, Body)).TextAlign(ui.End).TruncateMiddle(), r.tier.Agent)
		})
		RawTip(c, RawLabel(c, r.key, 13, Ink).FillWidth().FontWeight(600).TruncateMiddle(), r.key)
		ui.Text(c, notice).FillWidth().Font(c.Theme().Font).FontSize(13).TextColor(Body)
		Row(c, 38).Gap(6).Children(func() {
			if r.tier.Fast {
				Button(c, "关闭加速", false, func() { request("") }).Disabled(v.Blocked)
			}
			ui.Spacer(c)
			Button(c, "取消", false, func() { p.CancelTier() })
			Button(c, action, true, func() { request(next) }).Disabled(v.Blocked)
		})
	})
}
