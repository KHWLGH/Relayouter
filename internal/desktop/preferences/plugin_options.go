package preferences

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// magpie.options is an example, not a schema. Project the actual values
// into controls and keep the whole object, including unknown fields.
type pluginOptions struct {
	initial, example, raw     string
	values                    map[string]any
	fields                    []optionField
	source, revealed, changed bool
	issue, base               string
	generation                int
}

type optionField struct {
	target               map[string]any
	key, label, kind     string
	text, initial, issue string
	secret               bool
}

func formatOptions(values map[string]any, pretty bool) string {
	if len(values) == 0 {
		return "{}"
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if pretty {
		enc.SetIndent("", "  ")
	}
	// All inputs come from decoded JSON or the primitive controls below.
	if enc.Encode(values) != nil {
		return ""
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func parsePluginOptions(text string) (map[string]any, string) {
	var values map[string]any
	if err := json.Unmarshal([]byte(text), &values); err != nil || values == nil {
		if e, ok := err.(*json.SyntaxError); ok && e.Offset > 0 {
			line := 1 + strings.Count(text[:e.Offset-1], "\n")
			return nil, fmt.Sprintf("请检查 JSON 第 %d 行的格式", line)
		}
		return nil, "插件选项需要 JSON 对象，使用 {} 清空选项"
	}
	if len(formatOptions(values, false)) > plugin.MaxOptions {
		return nil, "插件选项压缩后不能超过 1 MiB"
	}
	return values, ""
}

func newPluginOptions(saved, sample map[string]any) *pluginOptions {
	f := &pluginOptions{initial: formatOptions(saved, true)}
	if len(sample) > 0 {
		merged := completePluginOptions(saved, sample)
		if len(formatOptions(merged, false)) <= plugin.MaxOptions {
			f.example = formatOptions(merged, true)
		}
	}
	f.reset(f.initial)
	return f
}

// The example only supplies missing keys. Keep explicit false, null, lists
// and saved secrets, including inside objects shared with the stale check.
func completePluginOptions(saved, sample map[string]any) map[string]any {
	result := maps.Clone(sample)
	for k, v := range saved {
		own, ok := v.(map[string]any)
		if sub, nested := sample[k].(map[string]any); ok && nested {
			v = completePluginOptions(own, sub)
		}
		result[k] = v
	}
	return result
}

func (f *pluginOptions) reset(raw string) {
	f.generation++
	f.raw, f.source, f.revealed, f.changed = raw, false, false, false
	f.fields = nil
	f.values, f.issue = parsePluginOptions(raw)
	if f.issue == "" {
		f.base = formatOptions(f.values, false)
		f.addFields(f.values, "", 0, false)
	} else {
		// An old installation may predate the compact size limit. Keep
		// the draft accessible so the user can reduce it safely.
		f.source = true
	}
}

func (f *pluginOptions) addFields(values map[string]any, prefix string, depth int, sensitive bool) {
	for _, key := range slices.Sorted(maps.Keys(values)) {
		// The source editor remains available for very large objects.
		if len(f.fields) >= 64 {
			if len(f.fields) == 64 {
				f.fields = append(f.fields, optionField{kind: "extra", label: "其余字段保留在 JSON 中"})
			}
			return
		}
		label := prefix + widgets.Fallback(redact.Scrub(key), "（空字段名）")
		secret := sensitive || redact.SecretHeader(key) || provider.SecretHeader(key) ||
			strings.Contains(strings.ToLower(key), "passphrase") ||
			strings.Contains(key, "密钥") || strings.Contains(key, "密码") || strings.Contains(key, "令牌")
		field := optionField{target: values, key: key, label: label, secret: secret, kind: "json"}
		switch v := values[key].(type) {
		case map[string]any:
			if len(v) > 0 && depth < 4 {
				f.addFields(v, label+"  /  ", depth+1, secret)
				continue
			}
		case []any:
			if secret || len(v) == 0 {
				break
			}
			lines := make([]string, 0, len(v))
			for _, item := range v {
				line, ok := item.(string)
				if !ok || line == "" || strings.ContainsAny(line, "\r\n") || redact.Scrub(line) != line {
					break
				}
				lines = append(lines, line)
			}
			if len(lines) == len(v) {
				field.kind, field.text = "list", strings.Join(lines, "\n")
			}
		case string:
			field.kind = "text"
			field.initial = v
			field.secret = secret || redact.Scrub(v) != v
			if !field.secret {
				field.text = v
				if strings.ContainsAny(v, "\r\n") || len(v) > 140 {
					field.kind = "area"
				}
			}
		case bool:
			field.kind = "bool"
		case float64:
			if !secret || (!sensitive && !redact.SecretHeader(key) && strings.HasSuffix(strings.ToLower(key), "tokens")) {
				field.kind, field.text, field.secret = "number", fmt.Sprint(v), false
			}
		}
		f.fields = append(f.fields, field)
	}
}

func (f *pluginOptions) validate() string {
	if f.source || f.issue != "" {
		return f.issue
	}
	for _, field := range f.fields {
		if field.issue != "" {
			return field.issue
		}
	}
	return ""
}

func (f *pluginOptions) dirty() bool {
	return f.changed || f.raw != f.initial || !f.source && f.validate() != ""
}

func (f *pluginOptions) value() string {
	if f.source || !f.changed {
		return f.raw
	}
	return formatOptions(f.values, true)
}

func (f *pluginOptions) toSource() {
	f.raw = f.value()
	f.source, f.revealed, f.changed = true, false, false
	_, f.issue = parsePluginOptions(f.raw)
}

func (f *pluginOptions) change(v *optionField) {
	f.changed = true
	v.issue = ""
	switch v.kind {
	case "bool":
		v.target[v.key] = !v.target[v.key].(bool)
	case "list":
		lines := []any{}
		for _, line := range strings.Split(strings.ReplaceAll(v.text, "\r\n", "\n"), "\n") {
			if line != "" {
				lines = append(lines, line)
			}
		}
		v.target[v.key] = lines
	case "number":
		var n any
		if json.Unmarshal([]byte(v.text), &n) != nil {
			n = nil
		}
		if _, ok := n.(float64); !ok {
			v.issue = "请在「" + v.label + "」中填写有效数字"
			return
		}
		v.target[v.key] = n
	default:
		if v.secret && v.text == "" {
			v.target[v.key] = v.initial
		} else {
			v.target[v.key] = v.text
		}
	}
	f.issue = ""
	compact := formatOptions(f.values, false)
	f.changed = compact != f.base
	if len(compact) > plugin.MaxOptions {
		f.issue = "插件选项压缩后不能超过 1 MiB"
	}
}

func (f *pluginOptions) body(c *ui.Context, p extension) {
	pluginIdentity(c, p.icon, "插件", p.title(), "")
	showExample := f.example != "" && f.example != f.initial
	widgets.Row(c, 38).Gap(8).Children(func() {
		if f.source {
			widgets.Button(c, "按字段编辑", false, func() { f.reset(f.raw) }).Disabled(f.issue != "")
		} else {
			widgets.Button(c, "高级 JSON", false, f.toSource).Disabled(f.validate() != "")
		}
		widgets.Flex(ui.Box(c))
		if showExample {
			label := "填入插件示例"
			if f.initial != "{}" {
				label = "补充示例字段"
			}
			widgets.Button(c, label, false, func() { f.reset(f.example) }).Disabled(f.dirty())
		}
		widgets.Button(c, "还原", false, func() { f.reset(f.initial) }).Disabled(!f.dirty())
	})
	if showExample {
		ui.Text(c, i18n.T("示例仅补充缺少的字段，保存后生效。")).FillWidth().FontSize(13).TextColor(widgets.Body).MarginY(6)
	}
	if f.source {
		widgets.FormSection(c, "JSON 源码", "可能包含密钥。使用 {} 会清空所有选项，保存时按紧凑格式限制为 1 MiB。")
		if !f.revealed {
			widgets.Button(c, "显示并编辑源码", false, func() { f.revealed = true })
			return
		}
		ui.TextArea(c.Key("源码"), &f.raw).Label(i18n.T("插件选项 JSON")).FillWidth().Height(240).Padding(10).Font(widgets.Tokens.Font.Mo).
			FontSize(13).Border(1, widgets.Line).Radius(6).Background(widgets.Soft).AccessHidden(true).
			OnChange(func() { _, f.issue = parsePluginOptions(f.raw) })
		return
	}
	if len(f.fields) == 0 {
		hint := "插件没有提供示例。可参考插件说明，在「高级 JSON」中添加配置。"
		if showExample {
			hint = "点击「填入插件示例」预览作者提供的字段，再按需调整。"
		}
		widgets.FormSection(c, "尚未配置选项", hint)
		return
	}
	for i := range f.fields {
		field := &f.fields[i]
		f.control(c.Key(f.generation).Key(i), field)
	}
}

func (f *pluginOptions) control(c *ui.Context, v *optionField) {
	switch v.kind {
	case "bool":
		widgets.SheetSwitch(c, v.label, v.target[v.key].(bool), false, func(bool) { f.change(v) })
		widgets.Rule(c)
	case "json":
		widgets.Tip(c, widgets.Label(c, v.label, 14, widgets.Ink).FillWidth().MarginTop(12), v.label)
		widgets.Label(c, "在「高级 JSON」中编辑", 13, widgets.Body).MarginY(4)
	case "extra":
		widgets.Paragraph(c, v.label)
	default:
		widgets.Tip(c, widgets.Label(c, v.label, 14, widgets.Ink).FillWidth().MarginTop(12).MarginBottom(6), v.label)
		var input ui.Element
		if v.kind == "area" || v.kind == "list" {
			if v.kind == "list" {
				widgets.Label(c, "每行一项，忽略空行", 13, widgets.Body).MarginBottom(5)
			}
			input = ui.TextArea(c, &v.text).Height(102).Padding(9)
		} else {
			input = ui.TextInput(c, &v.text).Height(36).PaddingX(10)
			if v.secret {
				input.Password().AccessHidden(true).Placeholder(i18n.T("输入新值，留空保留原值"))
			} else if v.kind == "number" {
				input.Placeholder(i18n.T("数字"))
			}
		}
		input.Label(i18n.T("编辑 ")+v.label).FillWidth().Border(1, widgets.Line).Radius(6).Background(widgets.Soft).OnChange(func() { f.change(v) })
	}
}
