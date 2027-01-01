package quota

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/allowance"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

const automaticResetTitle = "自动使用重置卡"

type resetPolicy struct {
	week, expiring       bool
	wait, lead, min, max time.Duration
}

func canSetAutoReset(q provider.SubscriptionQuota, target allowance.CapTarget) bool {
	return q.From == "" && q.Provider == "codex" && !target.Key && target.ID != "" &&
		q.User != "" && strings.EqualFold(q.User, target.Ref) && (q.Resets == nil || !q.Resets.ByWindow)
}

func readResetPolicy(q provider.SubscriptionQuota, target allowance.CapTarget) (resetPolicy, error) {
	if !canSetAutoReset(q, target) {
		return resetPolicy{}, core.ErrChanged
	}
	if _, ok := target.Current(q); !ok {
		return resetPolicy{}, core.ErrChanged
	}
	s, err := settings.LoadChecked()
	if err != nil {
		return resetPolicy{}, errors.New("无法读取重置卡设置，请检查本机配置。")
	}
	week, expiring := provider.CodexAutoResetWhen(target.Ref)
	least, most := s.ResetDays()
	return resetPolicy{week, expiring, s.ResetWait(), s.ResetLead(), least, most}, nil
}

func (p resetPolicy) explanation(when string) string {
	if when == provider.ResetCaseExpiring {
		return i18n.F("窗口已有消耗时，通常提前 %d 分钟使用即将过期的卡。如果当前受限且到期前无法恢复，可能更早使用。此条件不占每周用卡次数。", p.lead/time.Minute)
	}
	note := i18n.T("供应商周额度耗尽后，网关无其他可用账号或检测到付费积分消耗时可自动用卡，每个周额度周期最多一张。分流上限和 5 小时额度用尽不会单独触发。")
	if p.wait > 0 {
		note += "\n" + i18n.F("距周额度恢复不足 %d 小时时等待自然恢复。", p.wait/time.Hour)
	}
	return note
}

func (d *Dashboard) autoResetOptions(q provider.SubscriptionQuota, target allowance.CapTarget) {
	title := d.CardName(q)
	d.Host.Prepare(automaticResetTitle, func(ctx context.Context) (*core.Sheet, error) {
		policy, err := readResetPolicy(q, target)
		if err != nil {
			return nil, err
		}
		return &core.Sheet{Title: automaticResetTitle, Width: 500, Back: true, Body: func(c *ui.Context) {
			status := ""
			if q.Resets != nil {
				status = i18n.F("持有 %d 张", q.Resets.Count)
			}
			widgets.DetailHeader(c, "clock", title, "仅对当前 Codex 账号生效", status)
			widgets.FormSection(c, "使用条件", "两项独立生效。启用后，Magpie 可在条件满足时直接消耗重置卡，当前窗口的剩余额度不会结转。")
			option := func(when, name string, on bool) {
				widgets.SheetSwitch(c, name, on, d.Saving, func(next bool) {
					d.Host.PromptSheet(d.resetCaseSheet(q, target, &policy, when, name, title, next))
				})
				widgets.Paragraph(c, policy.explanation(when))
			}
			option(provider.ResetCaseWeek, "周额度耗尽", policy.week)
			option(provider.ResetCaseExpiring, "重置卡即将过期", policy.expiring)
			if policy.min > 0 || policy.max > 0 {
				widgets.FormSection(c, "可用卡的剩余有效期", "两项条件均受现有有效期范围限制。")
				if policy.min > 0 {
					widgets.KeyValue(c, "至少", i18n.F("%d 天", policy.min/(24*time.Hour)))
				}
				if policy.max > 0 {
					widgets.KeyValue(c, "至多", i18n.F("%d 天", policy.max/(24*time.Hour)))
				}
			}
		}}, ctx.Err()
	})
}

func (d *Dashboard) resetCaseSheet(q provider.SubscriptionQuota, target allowance.CapTarget, policy *resetPolicy, when, name, title string, on bool) *core.Sheet {
	before := *policy
	action, note := "关闭", "关闭后不再因这一条件自动用卡，其他条件和手动用卡不受影响。"
	if on {
		action, note = "开启", "保存后符合条件时可能立即自动消耗一张重置卡，无需再次确认。当前窗口的剩余额度不会结转，已消耗的卡无法撤回。"
	}
	return &core.Sheet{Title: action + "「" + name + "」", Submit: "确认" + action, Back: true, Resume: true, Transient: true,
		Body: func(c *ui.Context) {
			widgets.DetailHeader(c, "clock", title, "仅对当前 Codex 账号生效", "")
			widgets.FormSection(c, name, before.explanation(when))
			widgets.Paragraph(c, note)
		},
		Apply: func(ctx context.Context) (string, error) {
			live, err := readResetPolicy(q, target)
			if err != nil || live != before {
				return "", core.ErrChanged
			}
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if err := provider.SetCodexAutoResetCase(target.Ref, when, on); err != nil {
				return "", errors.New("无法保存自动用卡条件，请重新打开后确认。")
			}
			return "", nil
		},
		Success: func(string) {
			if when == provider.ResetCaseWeek {
				policy.week = on
			} else {
				policy.expiring = on
			}
			d.SavedNotice("已" + action + "「" + name + "」")
		},
	}
}
