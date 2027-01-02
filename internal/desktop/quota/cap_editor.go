package quota

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

const capTitle = "分流上限"

// Every all-model window has to clear before routing resumes. A pool or
// model-specific window has its own recovery time, shown beside its meter.
func capEffect(windows []provider.QuotaWindow, saved capSettings, now time.Time) string {
	var back time.Time
	var all, some int
	unknown := false
	for _, w := range windows {
		if w.Extra {
			continue
		}
		hit := saved.rule(w).reached(w, saved.All, now)
		ahead := saved.Paced(w.CapID) && w.AheadUntil != nil && w.AheadUntil.After(now)
		if !hit && !ahead {
			continue
		}
		if w.CapsSome || len(saved.Models) > 0 {
			some++
			continue
		}
		all++
		if hit {
			if w.ResetsAt == nil {
				unknown = true
			} else if w.ResetsAt.After(back) {
				back = *w.ResetsAt
			}
		}
		if ahead && w.AheadUntil.After(back) {
			back = *w.AheadUntil
		}
	}
	switch {
	case all > 0 && unknown:
		return fmt.Sprintf("%d 个窗口限制所有模型，恢复时间待供应商更新。", all)
	case all > 0:
		return i18n.F("%d 个窗口限制所有模型，预计 %s 解除全模型限制。", all, back.In(widgets.DisplayZone()).Format("01/02 15:04"))
	case some > 0:
		return fmt.Sprintf("%d 个窗口限制部分模型，其他模型不受这些窗口影响。", some)
	}
	return ""
}

func (d *Dashboard) openCaps(q provider.SubscriptionQuota, target allowance.CapTarget) {
	p := &capPanel{target: target, card: q, name: d.CardName(q)}
	d.Host.Prepare(capTitle, func(ctx context.Context) (*core.Sheet, error) {
		saved, err := p.read()
		if err != nil {
			return nil, err
		}
		p.saved = saved
		return d.capSheet(p), ctx.Err()
	})
}

func (d *Dashboard) capSheet(p *capPanel) *core.Sheet {
	windows := p.windows()
	return &core.Sheet{Title: capTitle, Back: true, Width: 540, Body: func(c *ui.Context) {
		now := time.Now()
		subtitle := "仅影响此账号"
		if p.target.Key {
			subtitle = "仅影响此密钥"
		}
		if at := quotaReadAt(p.card); at != nil && !at.IsZero() {
			subtitle += "，读数更新于 " + at.In(widgets.DisplayZone()).Format("01/02 15:04")
		}
		widgets.DetailHeader(c, "额度", p.name, subtitle, "")
		if p.card.ReadError != "" || p.card.Error != "" || p.card.AsOf != nil {
			widgets.Paragraph(c, "当前读数可能已过期。以下效果按最近一次读数估算，请刷新后核对。")
		}
		edit := func(w provider.QuotaWindow) { d.Host.PromptSheet(d.capEditor(p, w)) }
		widgets.SheetLink(c, "账号默认上限", p.saved.rule(provider.QuotaWindow{}).label(""), func() { edit(provider.QuotaWindow{}) })
		scope := "全部模型"
		if len(p.saved.Models) > 0 {
			scope = strings.Join(p.saved.Models, "、")
		}
		widgets.SheetLink(c, "分流模型", scope, func() { d.Host.PromptSheet(d.capModels(p)) })
		if len(windows) > 0 {
			if effect := capEffect(windows, p.saved, now); effect != "" {
				widgets.Paragraph(c, effect)
			}
			widgets.FormSection(c, "按窗口设置", "选择窗口可单独设置上限。任一窗口达到上限时，网关会为受影响的模型改选可用账号。")
			for _, w := range windows {
				rule := p.saved.rule(w)
				name := windowCaption(w.LineName())
				note := rule.label(w.Unit)
				if rule.mode == followCap && p.saved.All > 0 {
					note += " " + provider.FormatCap(p.saved.All) + "%"
				}
				widgets.SheetLink(c, name, note, func() { edit(w) })
				capReading(c, w, rule, p.saved, now)
			}
		} else {
			widgets.Paragraph(c, "暂无可单独设置的窗口。账号默认上限会用于之后读取到的适用窗口。")
		}
		hint := "没有可用账号或备用供应商时，请求可能因达到上限而失败。"
		if p.saved.stop {
			hint = "此供应商设置为所有账号都达上限时停止请求，返回 429，不再尝试备用供应商。"
		} else if p.saved.fallback {
			hint = "所有账号都达上限时，网关会尝试此供应商的备用供应商，可能产生额外费用。"
		}
		if p.saved.careful {
			hint += "接近上限时会再次读取额度，无法确认时暂缓使用。"
		}
		widgets.FormSection(c, "分流效果", hint)
		widgets.Paragraph(c, "用量包含供应商记录的其他设备和应用消耗。读数可能滞后，直连供应商的请求仍可继续消耗额度。")
	}}
}

func capReading(c *ui.Context, w provider.QuotaWindow, rule capRule, saved capSettings, now time.Time) {
	share := rule.effective(w, saved.All)
	used := i18n.F("已用 %.1f%%", w.Used)
	if w.Limit > 0 {
		used += "（" + w.Count(false) + "）"
	}
	status := "未设上限"
	reached := rule.reached(w, saved.All, now)
	switch {
	case w.ResetsAt != nil && !w.ResetsAt.After(now):
		status = "已过重置时间"
	case reached && w.Extra:
		status = "额外用量达限"
	case reached && (w.CapsSome || len(saved.Models) > 0):
		status = "部分模型达限"
	case reached:
		status = "已达上限"
	case share > 0:
		status = "未达上限"
	}
	widgets.Row(c, 31).Gap(6).Children(func() {
		widgets.Tip(c, widgets.Flex(widgets.Label(c, used, 13, widgets.Body)), used)
		widgets.Label(c, status, 13, widgets.Ink).FontWeight(650)
	})
	ui.Box(c).Height(7).FillWidth().MarginBottom(6).Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, widgets.Line, 3)
		fill := r
		fill.W *= float32(min(100, max(0, w.Used)) / 100)
		p.Fill(fill, widgets.Ink, 3)
		if share > 0 && share <= 100 {
			x := r.X + r.W*float32(share/100)
			p.Line(x, r.Y-3, x, r.Y+r.H+3, 5, widgets.Paper)
			p.Line(x, r.Y-3, x, r.Y+r.H+3, 2, widgets.Ink)
		}
	})
	note := resetText(w, now)
	if note == "" && reached {
		note = "供应商未提供恢复时间"
	}
	if rule.mode == amountCap && w.Limit <= 0 {
		fallback := "不限制"
		if share > 0 {
			fallback = "账号默认 " + provider.FormatCap(share) + "%"
		}
		widgets.Paragraph(c, "缺少窗口总量，按量上限暂不生效。当前采用"+fallback+"。")
	}
	if saved.Paced(w.CapID) {
		pace := "同时按周期进度分流"
		if w.AheadUntil != nil && w.AheadUntil.After(now) {
			pace = "用量超前，预计 " + w.AheadUntil.In(widgets.DisplayZone()).Format("01/02 15:04") + " 追平"
		}
		widgets.Paragraph(c, pace)
	}
	if note != "" {
		widgets.Tip(c, widgets.Label(c, note, 13, widgets.Body).MarginBottom(7), note)
	}
}

func (d *Dashboard) capModels(p *capPanel) *core.Sheet {
	initial := strings.Join(p.saved.Models, "\n")
	text := initial
	var after capSettings
	return &core.Sheet{Title: "分流模型", Submit: "保存", Back: true, Resume: true, Transient: true,
		Dirty: func() bool { return text != initial },
		Body: func(c *ui.Context) {
			widgets.Paragraph(c, "达到自设上限时，仅分流列出的模型。留空表示全部模型。供应商额度、预算和 Claude 额外用量上限仍然有效。")
			widgets.Area(c, "模型 ID（每行一个）", &text, 152)
		},
		Apply: func(ctx context.Context) (string, error) {
			before, err := p.read()
			if err != nil || !before.same(p.saved) {
				return "", core.ErrChanged
			}
			var models []string
			for _, line := range strings.Split(text, "\n") {
				id := strings.TrimSpace(line)
				if id != "" && !slices.Contains(models, id) {
					models = append(models, id)
				}
			}
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if err := provider.SetAccountCapModels(p.card.Provider, p.target.Ref, models); err != nil {
				return "", errors.New("无法保存分流上限，请刷新额度后重新打开。")
			}
			after, err = p.read()
			return "", err
		},
		Success: func(string) {
			p.saved = after
			d.SavedNotice("已保存分流上限")
			d.RefreshQuotaCache()
		},
	}
}

func (d *Dashboard) capEditor(p *capPanel, w provider.QuotaWindow) *core.Sheet {
	initial := p.saved.rule(w)
	mode, share, amount := initial.mode, "80", ""
	if initial.mode == shareCap {
		share = provider.FormatCap(initial.n)
	} else if p.saved.All > 0 {
		share = provider.FormatCap(p.saved.All)
	}
	if initial.mode == amountCap {
		amount = capAmount(initial.n)
	}
	startShare, startAmount := share, amount
	windows := p.windows()
	opts := []widgets.NamedValue{}
	title, subtitle := "账号默认上限", "适用于跟随账号的每个窗口。单独设置的窗口保留原规则。"
	if w.CapID != "" {
		title = windowCaption(w.LineName())
		if !w.OwnCap {
			opts = append(opts, widgets.NamedValue{Value: followCap, Name: "跟随账号"})
		}
		subtitle = "只修改此窗口的上限。"
		if w.CapsSome {
			subtitle = "只影响此窗口计入的模型。"
		}
		if w.Extra {
			subtitle = "达限后仍可使用套餐内额度，避免继续消耗额外用量。"
		}
	}
	opts = append(opts, widgets.NamedValue{Value: noCap, Name: "不限制"}, widgets.NamedValue{Value: shareCap, Name: "按比例"})
	if w.CapID != "" && (w.Limit > 0 && w.Unit != "" || initial.mode == amountCap) {
		opts = append(opts, widgets.NamedValue{Value: amountCap, Name: "按量"})
	}
	read := func() (capRule, string) { return parseCapRule(w, mode, share, amount) }
	var after capSettings
	return &core.Sheet{Title: "编辑分流上限", Submit: "保存上限", Back: true, Resume: true, Transient: true, Width: 500,
		Dirty: func() bool {
			next, issue := read()
			if issue != "" {
				return mode != initial.mode || share != startShare || amount != startAmount
			}
			return next != initial
		},
		Validate: func() string { _, issue := read(); return issue },
		Body: func(c *ui.Context) {
			widgets.DetailHeader(c, "额度", title, p.name, initial.label(w.Unit))
			widgets.FormSection(c, "分流方式", subtitle)
			widgets.ChoiceTabs(c, "分流方式", mode, opts, func(next string) { mode = next })
			switch mode {
			case shareCap:
				widgets.Input(c, "已用比例（%）", "0.1 – 99.9，最多一位小数", &share)
				widgets.Row(c, 42).Gap(6).Children(func() {
					for _, n := range []string{"50", "70", "80", "90"} {
						widgets.Flex(widgets.Button(c, n+"%", false, func() { share = n }))
					}
				})
			case amountCap:
				widgets.Input(c, "已用数量（"+w.Unit+"）", "请输入大于 0 的数量", &amount)
			}
			next, issue := read()
			if issue != "" {
				return
			}
			effect := "使用至 " + next.label(w.Unit) + " 时分流。"
			switch mode {
			case followCap:
				effect = "清除此窗口的单独设置。账号默认上限为「" + p.saved.rule(provider.QuotaWindow{}).label("") + "」。"
			case noCap:
				effect = "不提前分流，供应商的额度限制仍然有效。"
				if w.CapID != "" && !w.OwnCap {
					effect = "此窗口不跟随账号上限。" + effect
				}
			case amountCap:
				if next.n > w.Limit {
					effect = "设定值超过窗口总量，供应商可能先限制使用。"
				}
				fallback := "回退到账号默认上限"
				if w.OwnCap {
					fallback = "暂停按量限制"
				}
				effect += "以后缺少总量时将" + fallback + "。"
			}
			if initial.mode == amountCap && mode == shareCap || initial.mode == shareCap && mode == amountCap {
				effect += "新规则将替换原有的" + initial.label(w.Unit) + "上限。"
			}
			widgets.FormSection(c, "保存后", effect)
			if w.CapID == "" {
				preview := p.saved
				preview.All = next.n
				inherited := 0
				for _, window := range windows {
					r := preview.rule(window)
					if r.mode == followCap || r.mode == amountCap && window.Limit <= 0 && !window.OwnCap {
						inherited++
					}
				}
				widgets.KeyValue(c, "跟随账号", fmt.Sprintf("%d / %d 个窗口", inherited, len(windows)))
				if note := capEffect(windows, preview, time.Now()); note != "" {
					widgets.Paragraph(c, note)
				}
			} else {
				capReading(c, w, next, p.saved, time.Now())
				if len(w.ForModels) > 0 {
					widgets.KeyValue(c, "适用模型", strings.Join(w.ForModels, "、"))
				}
			}
		},
		Apply: func(ctx context.Context) (string, error) {
			next, issue := read()
			if issue != "" {
				return "", errors.New(issue)
			}
			var err error
			after, err = p.save(ctx, w, next)
			return "", err
		},
		Success: func(string) {
			p.saved = after
			d.SavedNotice("已保存分流上限")
			d.RefreshQuotaCache()
		},
	}
}
