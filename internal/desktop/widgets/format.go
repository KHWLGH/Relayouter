package widgets

import (
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func ContextWindow(n int) string {
	switch {
	case n <= 0:
		return ""
	case n%1000000 == 0:
		return strconv.Itoa(n/1000000) + "M"
	case n%1000 == 0:
		return strconv.Itoa(n/1000) + "K"
	default:
		return strconv.Itoa(n)
	}
}

func ContextAgentName(id string) string {
	name, wsl, _ := strings.Cut(id, "@wsl:")
	switch name {
	case "scripts":
		name = "脚本"
	case "claude":
		name = "Claude Code"
	case "codex":
		name = "Codex"
	case "claude-desktop":
		name = "Claude Desktop"
	}
	if wsl != "" {
		name += "（" + wsl + "）"
	}
	return Display(name)
}

func SessionName(s sessions.Session) string {
	title := Fallback(s.Nickname, Fallback(s.Title, i18n.T("未命名会话")))
	return strings.Join(strings.Fields(title), " ")
}

func SessionLast(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	t = t.In(DisplayZone())
	now := time.Now().In(t.Location())
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch {
	case !t.Before(day) && t.Before(day.AddDate(0, 0, 1)):
		return t.Format("15:04")
	case !t.Before(day.AddDate(0, 0, -1)) && t.Before(day):
		return i18n.T("昨天") + " " + t.Format("15:04")
	case t.Year() == now.Year():
		return t.Format("01/02 15:04")
	default:
		return t.Format("2006/01/02")
	}
}

func SessionCost(cost float64, unpriced bool) string {
	return EstimatedCost(cost, unpriced, "")
}

func FormatDuration(sec int64) string {
	h, m := sec/3600, sec%3600/60
	switch {
	case h > 0:
		return i18n.F("%d 小时 %d 分", h, m)
	case m > 0:
		return i18n.F("%d 分钟", m)
	default:
		return i18n.F("%d 秒", sec)
	}
}
