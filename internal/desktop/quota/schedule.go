package quota

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (d *Dashboard) canScheduleWarm(q provider.SubscriptionQuota) bool {
	return q.From == "" && q.User != "" && (q.Provider == "codex" || q.Provider == "claude") && slices.ContainsFunc(d.warmAccounts[q.Provider], func(user string) bool { return strings.EqualFold(user, q.User) })
}

type scheduleTarget struct {
	id   string
	key  string
	warm bool
}

type scheduleValue struct{ at, zone, defaultAt, defaultZone string }

func (t scheduleTarget) read(s settings.Settings) scheduleValue {
	if !t.warm {
		k := settings.CheckinKey(t.key)
		return scheduleValue{s.CheckinAtOf[k], s.ClockZones[settings.ClockCheckinOf(k)], widgets.Fallback(s.CheckinAt, "每天开始时"), s.ClockZones[settings.ClockCheckin]}
	}
	user := strings.ToLower(strings.TrimSpace(t.key))
	times, all, at, one := s.CodexWarmAts, settings.ClockCodexWarm, s.CodexWarmAtOf[user], settings.ClockCodexWarmOf(user)
	if t.id == "claude" {
		times, all, at, one = s.ClaudeWarmAts, settings.ClockClaudeWarm, s.ClaudeWarmAtOf[user], settings.ClockClaudeWarmOf(user)
	}
	return scheduleValue{at, s.ClockZones[one], widgets.Fallback(strings.Join(times, "、"), "未设置定时预热"), s.ClockZones[all]}
}

func (t scheduleTarget) current() bool {
	if t.warm {
		for _, login := range provider.Logins(t.id) {
			if strings.EqualFold(login.User, t.key) && login.Lapsed == "" {
				return true
			}
		}
		return false
	}
	return slices.ContainsFunc(provider.CheckinAccounts(), func(a provider.CheckinAccount) bool { return settings.CheckinKey(a.By) == settings.CheckinKey(t.key) })
}

func (t scheduleTarget) save(before scheduleValue, at, zone string) error {
	s, err := settings.LoadChecked()
	if err != nil {
		return err
	}
	if t.read(s) != before {
		return core.ErrChanged
	}
	if at == "" || at == "off" {
		zone = ""
	}
	if !t.warm {
		return provider.SetCheckinAt(t.key, at, zone)
	}
	switch t.id {
	case "codex":
		return provider.SetCodexWarmAt(t.key, at, zone)
	case "claude":
		return provider.SetClaudeWarmAt(t.key, at, zone)
	default:
		return core.ErrChanged
	}
}

func (d *Dashboard) editSchedule(q provider.SubscriptionQuota, warm bool) {
	t := scheduleTarget{id: q.Provider, key: q.CheckinBy, warm: warm}
	title, name := "供应商签到时间", widgets.Fallback(q.Name, q.Provider)
	if warm {
		title, name, t.key = "账号预热时间", d.CardName(q), q.User
	}
	on := d.checkinAuto[q.CheckinBy]
	d.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		s, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		if !t.current() {
			return nil, core.ErrChanged
		}
		initial := t.read(s)
		return scheduleSheet(title, name, initial, warm, on, func(at, zone string) error {
			if !t.current() {
				return core.ErrChanged
			}
			return t.save(initial, at, zone)
		}), ctx.Err()
	})
}

func scheduleSheet(title, name string, initial scheduleValue, warm, on bool, save func(string, string) error) *core.Sheet {
	opts := []widgets.NamedValue{{Name: "跟随全局"}, {Value: "custom", Name: "单独设置"}}
	subtitle := "适用于此供应商的所有自动签到账号"
	hint := "仅改变每日首次签到时间，不会开启自动签到。"
	if !on {
		hint = "此供应商尚未开启自动签到。保存时间后仍需单独开启。"
	}
	if warm {
		subtitle = "仅适用于此账号"
		opts = append(opts, widgets.NamedValue{Value: "off", Name: "取消定时"})
		hint = "预热会发送请求并消耗额度。取消定时不影响额度重置时的自动预热。"
	}
	mode, text := "", "09:00"
	zone := initial.zone
	switch initial.at {
	case "":
		zone = initial.defaultZone
	case "off":
		mode = "off"
	default:
		mode, text = "custom", initial.at
	}
	z := widgets.NewZoneField(zone)
	value := func() (string, string) {
		if mode != "custom" {
			return mode, ""
		}
		h, m, ok := settings.Clock(strings.TrimSpace(text))
		if !ok {
			return "", z.Value()
		}
		return fmt.Sprintf("%02d:%02d", h, m), z.Value()
	}
	validate := func() string {
		if mode == "custom" {
			if at, _ := value(); at == "" {
				return "请使用 24 小时制时间，例如 09:00"
			}
			return z.Problem()
		}
		return ""
	}
	return &core.Sheet{Title: title, Saved: "已更新" + title, Validate: validate, Dirty: func() bool {
		at, zone := value()
		return validate() != "" || at != initial.at || zone != initial.zone
	}, Body: func(c *ui.Context) {
		widgets.DetailHeader(c, "额度", name, subtitle, "")
		widgets.FormSection(c, "执行时间", hint)
		widgets.ChoiceTabs(c, "定时方式", mode, opts, func(id string) { mode = id })
		if mode == "custom" {
			widgets.Input(c, "每日时间", "09:00", &text)
			z.Field(c, "执行时区")
		}
		widgets.FormSection(c, "保存后", "")
		at, zone := value()
		if validate() != "" {
			return
		}
		if mode == "" {
			at, zone = initial.defaultAt, initial.defaultZone
		}
		if at == "off" {
			widgets.KeyValue(c, "此账号", "不定时预热")
			return
		}
		widgets.KeyValue(c, "每日时间", at)
		widgets.KeyValue(c, "执行时区", widgets.Fallback(zone, "跟随系统"))
	}, Apply: func(ctx context.Context) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if hint := validate(); hint != "" {
			return "", errors.New(hint)
		}
		if mode == "custom" {
			if err := z.Check(); err != nil {
				return "", err
			}
		}
		at, zone := value()
		if at == initial.at && zone == initial.zone {
			return "", nil
		}
		return "", save(at, zone)
	}}
}
