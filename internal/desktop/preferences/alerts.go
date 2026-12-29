package preferences

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func (d *Editor) manualQuota() bool {
	if d.Settings.Data != nil {
		for _, field := range d.Settings.Data.Fields {
			if field.Key == "quotaReads" {
				return field.Inline == "asked"
			}
		}
	}
	return false
}

type alertLimit struct {
	unit, hint string
	maximum    int
	presets    []string
}

var alertLimits = map[string]alertLimit{
	"usageAlert":    {"%", "窗口已用比例达到这个百分比时提醒，每个周期提醒一次。", 100, []string{"0", "75", "85", "95"}},
	"balanceAlert":  {"", "余额降至此数值或更低时提醒，单位跟随供应商的货币或积分。支持小数。", 0, []string{"0", "5", "10", "20"}},
	"resetReminder": {" 小时", "长周期额度剩余较多，或有重置次数、积分即将到期时，提前多少小时提醒。", 168, []string{"0", "6", "12", "24"}},
	"turnDoneAlert": {" 秒", "内置网关处理的回复超过此时长，完成时发送桌面通知。", 86400, []string{"0", "30", "60", "180"}},
}

func (l alertLimit) label(value string) string {
	if value == "0" {
		return "关闭"
	}
	return value + l.unit
}

func (l alertLimit) parse(text string) (string, error) {
	text = strings.TrimSpace(text)
	if l.maximum > 0 {
		n, err := strconv.Atoi(text)
		if err != nil || n < 0 || n > l.maximum {
			return "", fmt.Errorf("请输入 0 到 %d 之间的整数", l.maximum)
		}
		return strconv.Itoa(n), nil
	}
	n, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsInf(n, 0) || math.IsNaN(n) || n < 0 {
		return "", fmt.Errorf("请输入大于或等于 0 的余额")
	}
	return strconv.FormatFloat(n, 'f', -1, 64), nil
}

func (d *Editor) alertRow(c *ui.Context, field Preference, limit alertLimit) {
	value := fmt.Sprint(field.Inline)
	edit := func() {
		text := value
		sheet := &core.Sheet{Title: field.Title, Submit: "保存"}
		sheet.SubmitLocal = func() {
			v, err := limit.parse(text)
			if err != nil {
				sheet.Issue = err.Error()
				return
			}
			d.Host.PromptSheet(nil)
			if v != value {
				d.chooseSetting(field, v)
			}
		}
		sheet.Body = func(c *ui.Context) {
			widgets.Paragraph(c, limit.hint)
			widgets.Input(c, field.Title+limit.unit, "填 0 关闭", &text).OnSubmit(sheet.SubmitLocal)
			widgets.Row(c, 54).Gap(6).Children(func() {
				for _, v := range limit.presets {
					widgets.Segment(c, field.Key+v, limit.label(v), text == v, func() {
						text = v
						sheet.Issue = ""
					})
				}
			})
		}
		d.Host.PromptSheet(sheet)
	}
	widgets.Tip(c, widgets.Action(c, "设置 "+field.Key, edit).FillWidth().Height(46).PaddingX(6).Gap(8), limit.hint).Disabled(d.Saving || d.Settings.Busy).Children(func() {
		widgets.Flex(widgets.Label(c, field.Title, 14, widgets.Ink))
		widgets.Label(c, limit.label(value), 14, widgets.Body).MaxWidth(164)
		widgets.Icon(c, "edit", 15, widgets.Body)
	})
	widgets.Rule(c)
}
