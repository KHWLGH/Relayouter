package preferences

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/settingsapi"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type modelLimit struct {
	unit, fallback, hint string
	minimum, maximum     int
	presets              []int
}

var modelLimits = map[string]modelLimit{
	"imageTimeout":    {"分钟", fmt.Sprintf("%d 分钟", settings.ImageTimeoutDefault), "等待供应商生成并返回图片的最长时间。", 1, settings.ImageTimeoutMost, []int{10, 15, 30, 60}},
	"classifyTimeout": {"秒", fmt.Sprintf("%d 秒", settings.ClassifyTimeoutDefault), "等待路由组分类模型判断请求意图的最长时间。", 1, settings.ClassifyTimeoutMost, []int{5, 10, 30, 60}},
	"groupFirstToken": {"秒", "不限时", "路由成员未及时返回首个词元时，尝试下一位成员。路由组自己的设置优先。", 1, 0, []int{5, 15, 30, 60}},
	"groupPatience":   {"秒", "60 秒", "所有成员都忙时的最长等待时间。路由组自己的设置优先。", 1, 240, []int{-1, 15, 30, 120}},
	"refusalRetries":  {"次", "所有剩余成员", "供应商拒绝回复时，最多再尝试多少个账号或路由成员。填 0 直接返回拒绝结果。", 0, 0, []int{0, 1, 2, 3}},
	"retryAfterCap":   {"秒", "不限制", "限制告知客户端的重试等待时间。供应商账号的实际冷却时间不变。", 1, 0, []int{60, 300, 900}},
	"keepHeldAfter":   {"秒", "3 秒", "流式请求等待切换账号或空闲位置时，多久后开始发送保活消息。开始后，错误在流内返回。", 1, 0, []int{-1, 10, 30}},
	"retryCount":      {"次", "按错误类型", "最后一个可用账号或成员请求失败后原地重试的次数。默认繁忙时重试 2 次，遇到 429 时重试 3 次。供应商自己的设置优先。", 0, settings.RetryCountMost, []int{0, 1, 3, 5}},
}

func limitValue(raw any) string {
	switch v := raw.(type) {
	case int:
		if v != 0 {
			return strconv.Itoa(v)
		}
	case *int:
		if v != nil {
			return strconv.Itoa(*v)
		}
	}
	return ""
}

func (n modelLimit) label(v string) string {
	switch {
	case v == "" || v == "0" && n.minimum == 1:
		return "默认 " + n.fallback
	case v == "-1":
		return settingDisplayValue("关闭")
	}
	return v + " " + n.unit
}

func (n modelLimit) parse(text string, old any) (json.RawMessage, error) {
	text = strings.TrimSpace(text)
	if text == "" || text == "0" && n.minimum == 1 {
		if _, optional := old.(*int); optional {
			return json.RawMessage("null"), nil
		}
		return json.RawMessage("0"), nil
	}
	value, err := strconv.Atoi(text)
	if err != nil || value < n.minimum || n.maximum > 0 && value > n.maximum {
		if text == "-1" && n.presets[0] == -1 {
			return json.RawMessage("-1"), nil
		}
		if n.maximum > 0 {
			return nil, fmt.Errorf("请输入 %d 到 %d 之间的整数，或留空恢复默认", n.minimum, n.maximum)
		}
		return nil, fmt.Errorf("请输入不小于 %d 的整数，或留空恢复默认", n.minimum)
	}
	return json.RawMessage(strconv.Itoa(value)), nil
}

func (d *Editor) editModelLimit(f Preference, n modelLimit) {
	d.Host.Prepare(f.Title, func(ctx context.Context) (*core.Sheet, error) {
		s, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		old, ok := settingsapi.Value(s, f.Key)
		if !ok {
			return nil, core.ErrChanged
		}
		initial := limitValue(old)
		if n.minimum == 1 && initial == "0" {
			initial = ""
		}
		text := initial
		options := []widgets.NamedValue{{Name: "默认"}}
		for _, v := range n.presets {
			id := strconv.Itoa(v)
			options = append(options, widgets.NamedValue{Value: id, Name: n.label(id)})
		}
		validate := func() string {
			if _, err := n.parse(text, old); err != nil {
				return err.Error()
			}
			return ""
		}
		return &core.Sheet{Title: f.Title, Saved: "已保存" + f.Title, Validate: validate, Dirty: func() bool { return text != initial }, Body: func(c *ui.Context) {
			widgets.Paragraph(c, n.hint)
			widgets.ChoiceBar(c, "常用值", text, options, false, func(v string) { text = v })
			if text != "-1" || n.presets[0] != -1 {
				widgets.Input(c, "自定义（"+n.unit+"）", "默认 "+n.fallback, &text)
			}
			if text == "-1" && n.presets[0] == -1 {
				modelHint(c, map[string]string{"keepHeldAfter": "不提前发送保活消息。", "groupPatience": "成员都忙时不等待。"}[f.Key])
			}
		}, Apply: func(context.Context) (string, error) {
			v, err := n.parse(text, old)
			if err != nil {
				return "", err
			}
			return "", saveSetting(f.Key, old, v)
		}}, ctx.Err()
	})
}

func validateCodes(text string) error {
	if _, err := settings.ParseCodes(text); err != nil {
		return errors.New("请输入 400 至 599 的 HTTP 状态码或范围，例如 429, 500-599")
	}
	return nil
}
