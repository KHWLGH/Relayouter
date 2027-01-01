package resources

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/tooldefaults"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Keep the service's JSON representation at the storage boundary. A missing
// default, an empty string, and a literal false all have different meanings.
type toolValueDraft struct {
	kind, text, original, decoded string
	empty, reveal                 bool
	choices                       []widgets.NamedValue
}

func newToolValue(a tooldefaults.Arg, raw string) toolValueDraft {
	d := toolValueDraft{text: raw, original: raw}
	if len(a.Types) == 1 {
		d.kind = a.Types[0]
	}
	switch {
	case len(a.Enum) > 0:
		for _, option := range a.Enum {
			label := string(option)
			if strings.HasPrefix(label, "\"") {
				var name string
				if json.Unmarshal(option, &name) == nil {
					label = widgets.Fallback(name, "空字符串")
				}
			}
			d.choices = append(d.choices, widgets.NamedValue{Value: string(option), Name: label})
		}
	case d.kind == "boolean":
		d.choices = []widgets.NamedValue{{Value: "true", Name: "是"}, {Value: "false", Name: "否"}}
	case d.kind == "string" && raw != "":
		if !strings.HasPrefix(raw, "\"") || json.Unmarshal([]byte(raw), &d.decoded) != nil {
			// A schema change must not silently convert an old value.
			d.kind = ""
		} else {
			d.text = d.decoded
			d.empty = d.text == ""
		}
	}
	return d
}

func (d *toolValueDraft) raw() string {
	if d.kind != "string" || len(d.choices) > 0 {
		return strings.TrimSpace(d.text)
	}
	if d.text == "" && !d.empty {
		return ""
	}
	if d.original != "" && d.text == d.decoded {
		return d.original
	}
	b, _ := json.Marshal(d.text)
	return string(b)
}

func (d *toolValueDraft) body(c *ui.Context) {
	if len(d.choices) > 0 {
		widgets.FormSection(c, "选择默认值", "")
		if d.text == "" || d.reveal {
			if d.kind == "boolean" && len(d.choices) == 2 {
				widgets.ChoiceTabs(c, "布尔值", d.text, d.choices, func(value string) { d.text, d.reveal = value, true })
			} else {
				widgets.SelectValue(c, "可选值", d.text, d.choices, func(value string) { d.text, d.reveal = value, true }).FillWidth()
			}
		} else {
			widgets.KeyValue(c, "已设置", "••••••")
		}
	} else {
		title, hint := "JSON 默认值", "输入符合参数定义的 JSON"
		switch d.kind {
		case "string":
			title, hint = "文本默认值", "直接填写文本，无需双引号"
		case "integer":
			title, hint = "整数默认值", "例如 10"
		case "number":
			title, hint = "数值默认值", "例如 0.5"
		}
		field := widgets.Input(c, title, hint, &d.text)
		if !d.reveal {
			field.Password()
		}
		if d.kind == "string" && d.text == "" {
			widgets.Checked(c, "使用空字符串", &d.empty)
		}
	}
	widgets.Checked(c, "显示默认值", &d.reveal)
	widgets.Row(c, 54).Gap(10).Children(func() {
		widgets.Button(c, "清除默认值", false, func() {
			d.text, d.empty = "", false
		}).Disabled(d.raw() == "")
		if d.original != "" && d.raw() == "" {
			widgets.Label(c, "确认后将清除", 13, widgets.Body)
		}
	})
}
