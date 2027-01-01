package widgets

import (
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
)

var zones = []NamedValue{
	{Name: "跟随系统"}, {Value: "UTC", Name: "UTC · 协调世界时"},
	{Value: "Asia/Shanghai", Name: "北京 / 上海"}, {Value: "Asia/Hong_Kong", Name: "香港"},
	{Value: "Asia/Taipei", Name: "台北"}, {Value: "Asia/Tokyo", Name: "东京"},
	{Value: "Asia/Singapore", Name: "新加坡"}, {Value: "Europe/London", Name: "伦敦"},
	{Value: "Europe/Berlin", Name: "柏林"}, {Value: "America/New_York", Name: "纽约"},
	{Value: "America/Los_Angeles", Name: "洛杉矶"}, {Value: "Australia/Sydney", Name: "悉尼"},
}

// ZoneField resolves custom names on submission, outside the paint loop.
// Keep imported IANA names even when they are not among the quick choices.
type ZoneField struct {
	choice, custom string
}

func NewZoneField(current string) ZoneField {
	for _, z := range zones {
		if z.Value == current {
			return ZoneField{choice: current}
		}
	}
	return ZoneField{choice: "custom", custom: current}
}

func (z *ZoneField) Value() string {
	if z.choice == "custom" {
		return strings.TrimSpace(z.custom)
	}
	return z.choice
}

func (z *ZoneField) Problem() string {
	if name := z.Value(); z.choice == "custom" && (name == "" || name == "Local" || strings.Contains(name, "..") || strings.ContainsAny(name, " \\:\t\r\n") || strings.HasPrefix(name, "/")) {
		return "请填写 IANA 时区名，例如 Asia/Shanghai"
	}
	return ""
}

func (z *ZoneField) Check() error {
	if h := z.Problem(); h != "" {
		return errors.New(h)
	}
	if name := z.Value(); name != "" && !settings.ValidTimeZone(name) {
		return errors.New("无法识别该时区，请检查名称或选择「跟随系统」")
	}
	return nil
}

// Locations is for the live preview on the statistics timezone form.
// Load the zone data once on the worker that prepares the form.
func (z *ZoneField) Locations() map[string]*time.Location {
	out := map[string]*time.Location{}
	for _, item := range zones {
		out[item.Value] = settings.Settings{TimeZone: item.Value}.Location()
	}
	if z.custom != "" && z.Check() == nil {
		out[z.custom] = settings.Settings{TimeZone: z.custom}.Location()
	}
	return out
}

func (z *ZoneField) Field(c *ui.Context, title string) {
	NamedChoice(c, title, &z.choice, append(zones, NamedValue{Value: "custom", Name: "其他时区…"}))
	if z.choice == "custom" {
		Input(c, "IANA 时区名", "例如 Europe/Paris", &z.custom)
	}
}
