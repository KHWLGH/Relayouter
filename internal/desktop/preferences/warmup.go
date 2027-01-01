package preferences

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/settingsapi"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func warmupLabel(times []string) string {
	return widgets.Fallback(strings.Join(times, "、"), "未定时")
}

func quietHours(enabled bool, from, to string) (string, error) {
	if !enabled {
		return "", nil
	}
	start, end, ok := settings.ClockSpan(from + "-" + to)
	if !ok {
		return "", errors.New("请填写两个不同的时间，例如 23:00 到 06:00")
	}
	return fmt.Sprintf("%02d:%02d-%02d:%02d", start/60, start%60, end/60, end%60), nil
}

func (d *Editor) editQuietHours(f Preference) {
	d.Host.Prepare(f.Title, func(ctx context.Context) (*core.Sheet, error) {
		s, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		raw, _ := settingsapi.Value(s, f.Key)
		old := raw.(string)
		from, to, enabled := strings.Cut(old, "-")
		if !enabled {
			from, to = "01:00", "06:00"
		}
		zone := s.ClockZones[f.Key]
		z := widgets.NewZoneField(zone)
		validate := func() string {
			if _, err := quietHours(enabled, from, to); err != nil {
				return err.Error()
			}
			if enabled {
				return z.Problem()
			}
			return ""
		}
		return &core.Sheet{Title: f.Title, Saved: "已保存" + f.Title, Validate: validate, Body: func(c *ui.Context) {
			widgets.Paragraph(c, "在此时段暂停额度重置触发的自动预热。每天指定时间的预热仍会执行。")
			widgets.Checked(c, "启用静默时段", &enabled)
			if enabled {
				ui.Row(c).FillWidth().Gap(16).Children(func() {
					widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "开始时间", "01:00", &from) })
					widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "结束时间", "06:00", &to) })
				})
				z.Field(c, "静默时区")
				span, err := quietHours(true, from, to)
				if err != nil {
					return
				}
				label := widgets.Fallback(z.Value(), "按本机时间计算")
				if start, end, _ := settings.ClockSpan(span); end < start {
					label += "，次日结束"
				}
				modelHint(c, label+"。")
			}
		}, Dirty: func() bool {
			v, err := quietHours(enabled, from, to)
			return err != nil || v != old || enabled && z.Value() != zone
		}, Apply: func(context.Context) (string, error) {
			v, err := quietHours(enabled, from, to)
			if err != nil {
				return "", err
			}
			nextZone := ""
			if enabled {
				if err := z.Check(); err != nil {
					return "", err
				}
				nextZone = z.Value()
			}
			return "", settings.Edit(func(s *settings.Settings) error {
				cur, ok := settingsapi.Value(*s, f.Key)
				if !ok || cur != old || s.ClockZones[f.Key] != zone {
					return core.ErrChanged
				}
				switch f.Key {
				case settings.ClockCodexQuiet:
					s.CodexWarmQuiet = v
				case settings.ClockClaudeQuiet:
					s.ClaudeWarmQuiet = v
				default:
					return core.ErrChanged
				}
				s.SetClockZone(f.Key, nextZone)
				return nil
			})
		}}, ctx.Err()
	})
}

func warmupTimes(key string, s *settings.Settings) (*string, *[]string) {
	if key == settings.ClockCodexWarm {
		return &s.CodexWarmAt, &s.CodexWarmAts
	}
	return &s.ClaudeWarmAt, &s.ClaudeWarmAts
}

func parseWarmupTimes(text string) ([]string, error) {
	next := []string{}
	for i, value := range strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune("\n,，、", r) }) {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		h, m, ok := settings.Clock(value)
		if !ok {
			return nil, fmt.Errorf("第 %d 项请填写 24 小时制时间，例如 09:00", i+1)
		}
		next = append(next, fmt.Sprintf("%02d:%02d", h, m))
	}
	slices.Sort(next)
	return slices.Compact(next), nil
}

func saveWarmupTimes(key string, previous []string, text, oldZone, nextZone string) error {
	next, err := parseWarmupTimes(text)
	if err != nil {
		return err
	}
	return settings.Edit(func(s *settings.Settings) error {
		first, list := warmupTimes(key, s)
		if !slices.Equal(*list, previous) || s.ClockZones[key] != oldZone {
			return core.ErrChanged
		}
		// Older Magpie clients only read the first time. A nil list with
		// a nonempty legacy value also brings a deleted time back on load.
		*list, *first = next, ""
		if len(next) != 0 {
			*first = next[0]
		} else {
			nextZone = ""
		}
		s.SetClockZone(key, nextZone)
		return nil
	})
}

func (d *Editor) editWarmupTimes(f Preference) {
	d.Host.Prepare(f.Title, func(context.Context) (*core.Sheet, error) {
		s, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		_, entries := warmupTimes(f.Key, &s)
		original := *entries
		text := strings.Join(original, "\n")
		initial := text
		zone := s.ClockZones[f.Key]
		z := widgets.NewZoneField(zone)
		validate := func() string {
			if next, err := parseWarmupTimes(text); err != nil {
				return err.Error()
			} else if len(next) > 0 {
				return z.Problem()
			}
			return ""
		}
		return &core.Sheet{Title: f.Title, Saved: "已保存" + f.Title, Validate: validate, Dirty: func() bool { return text != initial || text != "" && z.Value() != zone }, Body: func(c *ui.Context) {
			widgets.Paragraph(c, "预热会发送请求并消耗额度。每行填写一个时间，如 06:00 或 18:30。清空后，单独设置了时间的账号仍会定时预热。")
			widgets.Area(c, "每日时间", &text, 148)
			next, err := parseWarmupTimes(text)
			if len(next) > 0 {
				z.Field(c, "预热时区")
			}
			widgets.Row(c, 48).Gap(8).Children(func() {
				label := "请检查时间"
				if err == nil {
					label = i18n.F("每天 %d 次（%s）", len(next), warmupLabel(next))
				}
				widgets.Tip(c, widgets.Flex(widgets.Label(c, label, 13, widgets.Body)), label)
				widgets.Button(c, "清空时间", false, func() { text = "" }).Disabled(text == "")
			})
		}, Apply: func(context.Context) (string, error) {
			if next, _ := parseWarmupTimes(text); len(next) > 0 {
				if err := z.Check(); err != nil {
					return "", err
				}
			}
			return "", saveWarmupTimes(f.Key, original, text, zone, z.Value())
		}}, nil
	})
}
