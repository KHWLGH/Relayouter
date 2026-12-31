package preferences

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func warmupLabel(times []string) string {
	return widgets.Fallback(strings.Join(times, "、"), "未定时")
}

func warmupTimes(key string, s *settings.Settings) (*string, *[]string) {
	if key == settings.ClockCodexWarm {
		return &s.CodexWarmAt, &s.CodexWarmAts
	}
	return &s.ClaudeWarmAt, &s.ClaudeWarmAts
}

func saveWarmupTimes(key string, previous []string, text string) error {
	next := []string{}
	for _, value := range strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune("\n,，、", r) }) {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		h, m, ok := settings.Clock(value)
		if !ok {
			return fmt.Errorf("无法识别时间 %q，请填写 24 小时制时间，如 09:00", value)
		}
		next = append(next, fmt.Sprintf("%02d:%02d", h, m))
	}
	slices.Sort(next)
	next = slices.Compact(next)
	return settings.Edit(func(s *settings.Settings) error {
		first, list := warmupTimes(key, s)
		if !slices.Equal(*list, previous) {
			return core.ErrChanged
		}
		// Older Magpie clients only read the first time. A nil list with
		// a nonempty legacy value also brings a deleted time back on load.
		before := *s
		*list, *first = next, ""
		if len(next) != 0 {
			*first = next[0]
		}
		s.ClocksSetIn(before, "")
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
		return &core.Sheet{Title: f.Title, Dirty: func() bool { return text != initial }, Body: func(c *ui.Context) {
			widgets.Paragraph(c, "按本机时间每天预热。每行填写一个时间，如 06:00 或 18:30。清空可取消定时预热。")
			widgets.Area(c, "每日时间", &text, 148)
			widgets.Button(c, "清空时间", false, func() { text = "" }).Disabled(text == "").MarginTop(12)
		}, Apply: func(context.Context) (string, error) {
			return "", saveWarmupTimes(f.Key, original, text)
		}}, nil
	})
}
