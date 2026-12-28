package preferences

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/pluginrt"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/settingsapi"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type Configuration struct {
	Fields        []Preference
	permissions   []permission
	future        bool
	plugins       []extension
	pluginIssue   string
	address       string
	lan           bool
	allowed       []string
	ruleCount     int
	enabled       bool
	providerIssue string
}

type permission struct {
	name string
	on   bool
}

type extension struct {
	name, id                    string
	enabled, builtin, essential bool
}

type Preference struct {
	Key, Category, Title, Value string
	// Only simple inline choices are kept, never proxy addresses or telemetry secrets.
	Inline any
}

func ReadSettings(ctx context.Context) (*Configuration, error) {
	s, err := settings.LoadChecked()
	if err != nil {
		return nil, err
	}
	v := &Configuration{address: gateway.Addr(), lan: s.LAN, allowed: s.AllowIPs, ruleCount: len(s.RedactRules), enabled: !s.MaskingOff}
	// Magpie keeps this machine-specific switch out of the general settings API.
	v.Fields = append(v.Fields, Preference{Key: "openInTray", Category: "通用", Title: "启动时仅显示托盘图标", Inline: s.OpenInTray})
	for _, key := range settingsapi.Keys {
		raw, ok := settingsapi.Value(s, key)
		if !ok {
			continue
		}
		meta := SettingLabels[key]
		f := Preference{Key: key, Category: widgets.Fallback(meta.Category, "通用"), Title: widgets.Fallback(meta.Title, key), Value: preferenceValue(key, raw)}
		if _, isBool := raw.(bool); isBool || len(settingsapi.Choices[key]) > 0 {
			f.Inline = raw
		}
		v.Fields = append(v.Fields, f)
	}
	if s.SessionReads != nil {
		v.future = s.SessionReads.All
	}
	for _, id := range sessions.Found() {
		v.permissions = append(v.permissions, permission{id, s.SessionReads.Reads(id)})
	}
	v.providerIssue = core.ErrorText(provider.FileError())
	f, _, err := pluginrt.Load()
	if err != nil {
		v.pluginIssue = core.ErrorText(err)
	} else {
		manifests := pluginrt.Registered()
		composed := pluginrt.Compose(manifests, f)
		for _, m := range manifests {
			for _, state := range composed {
				if state.ID == m.ID {
					v.plugins = append(v.plugins, extension{widgets.Fallback(m.Name, m.ID), m.ID, state.Enabled, true, m.Essential})
					break
				}
			}
		}
	}
	for _, p := range plugin.Load().Plugins {
		name := plugin.Name(p.Spec)
		v.plugins = append(v.plugins, extension{name, name, !p.Off, false, false})
	}
	return v, ctx.Err()
}

func proxyKey(k string) bool { return strings.HasSuffix(strings.ToLower(k), "proxy") }

func preferenceValue(key string, v any) string {
	if proxyKey(key) {
		if v == "" {
			return "默认"
		}
		return "已配置"
	}
	switch raw := v.(type) {
	case settings.OTel:
		return widgets.EnabledText(raw.Enabled)
	case bool:
		return widgets.EnabledText(raw)
	case []string:
		return fmt.Sprintf("%d 项", len(raw))
	case string:
		return widgets.Fallback(raw, "默认")
	}
	data, _ := json.Marshal(v)
	if string(data) == "null" || len(data) == 0 {
		return "默认"
	}
	return string(data)
}

func (d *Editor) OpenSettings(group string) {
	d.FindSetting(group, "")
}

func (d *Editor) FindSetting(group, query string) {
	d.settingsGroup = group
	d.settingsFilter = query
	d.Host.Visit("Advanced", "Magpie 设置")
}

func (d *Editor) SettingView(c *ui.Context, v *Configuration) {
	switch d.Sub {
	case "会话权限":
		widgets.ScrollPage(c, d.Sub, func() { d.permissions(c, v) })
	case "插件":
		widgets.ScrollPage(c, d.Sub, func() { d.plugins(c, v) })
	case "脱敏":
		widgets.ScrollPage(c, d.Sub, func() { d.maskTester(c, v) })
	case "备份":
		widgets.ScrollPage(c, d.Sub, func() { d.backups(c) })
	case "诊断":
		widgets.ScrollPage(c, d.Sub, func() {
			widgets.SectionLabel(c, "运行诊断")
			widgets.KeyValue(c, "Magpie 配置", "读取正常")
			widgets.KeyValue(c, "供应商配置", widgets.Fallback(v.providerIssue, "读取正常"))
			widgets.KeyValue(c, "插件配置", widgets.Fallback(v.pluginIssue, "读取正常"))
			widgets.KeyValue(c, "网关地址", v.address)
			state := "就绪"
			if d.Refreshing {
				state = "正在同步"
			} else if d.RefreshError != "" {
				state = d.RefreshError
			} else if d.ReadError != "" {
				state = d.ReadError
			}
			widgets.KeyValue(c, "用量索引", state)
			if d.Page != nil {
				widgets.KeyValue(c, "最近同步", d.Page.Updated.Local().Format("2006-01-02 15:04:05"))
			}
			widgets.LinkRow(c, "检查网关", "查看运行进程和接入状态", func() { d.Host.Visit("Gateway", "") })
			widgets.LinkRow(c, "重新同步", "重新读取本机账本", d.Host.Refresh)
		})
	default:
		d.magpieSettings(c, v)
	}
}

func (d *Editor) magpieSettings(c *ui.Context, v *Configuration) {
	group := widgets.Fallback(d.settingsGroup, "通用")
	separateSearch := d.ContentWidth < 675
	widgets.Row(c, 60).Gap(7).Children(func() {
		for _, tab := range settingsGroups {
			widgets.TabButton(c, tab, tab == group && d.settingsFilter == "", func() { d.settingsGroup = tab; d.settingsFilter = "" })
		}
		if !separateSearch {
			ui.Spacer(c)
			widgets.SearchField(c, "设置查找", &d.settingsFilter, "查找设置").Width(173)
		}
	})
	if separateSearch {
		widgets.SearchField(c, "设置查找", &d.settingsFilter, "查找设置").FillWidth().MarginBottom(13)
	}
	widgets.Rule(c)
	widgets.ScrollPage(c, group+d.settingsFilter, func() {
		if group == "隐私与安全" && d.settingsFilter == "" {
			widgets.LinkRow(c, "自定义规则", fmt.Sprintf("%d 条", v.ruleCount), d.EditRules)
			widgets.LinkRow(c, "测试脱敏", "在本机预览", func() { d.Host.Visit("Advanced", "脱敏") })
			widgets.LinkRow(c, "会话读取权限", "按 Agent 设置", func() { d.Host.Visit("Advanced", "会话权限") })
		}
		if group == "网络与共享" && d.settingsFilter == "" {
			widgets.KeyValue(c, "监听地址", v.address)
			widgets.KeyValue(c, "局域网共享", widgets.EnabledText(v.lan))
			widgets.LinkRow(c, "来源地址限制", widgets.Fallback(strings.Join(v.allowed, "、"), "无限制"), func() { d.editAllowed(v.allowed) })
			widgets.LinkRow(c, "网关密钥", "管理接入授权", func() { d.Host.Visit("Gateway", "网关密钥") })
		}
		fields := make([]Preference, 0, len(v.Fields))
		for _, field := range v.Fields {
			if d.settingsFilter == "" && field.Category != group || !widgets.Matches(d.settingsFilter, field.Key, field.Title, field.Category) {
				continue
			}
			fields = append(fields, field)
		}
		columns := 1
		if d.ContentWidth >= 960 {
			columns = 2
		}
		for i := 0; i < len(fields); i += columns {
			widgets.Row(c, 47).Gap(30).Children(func() {
				for col := 0; col < columns; col++ {
					widgets.Flex(ui.Column(c)).Children(func() {
						if i+col < len(fields) {
							d.settingRow(c, fields[i+col])
						}
					})
				}
			})
		}
		if len(fields) == 0 {
			widgets.Empty(c, "暂无匹配的设置")
		}
	})
}

func (d *Editor) settingRow(c *ui.Context, field Preference) {
	if field.Inline != nil {
		d.inlineSetting(c.Key(field.Key), field)
		return
	}
	widgets.Action(c, "设置 "+field.Key, func() { d.editPreference(field) }).FillWidth().Height(46).PaddingX(6).Gap(16).Children(func() {
		widgets.Label(c, field.Title, 14, widgets.Ink).Tooltip(field.Key)
		widgets.Flex(widgets.Label(c, field.Value, 14, widgets.Body)).TextAlign(ui.End).Tooltip(field.Value)
		widgets.Icon(c, "next", 16, widgets.Body)
	})
	widgets.Rule(c)
}

func saveSetting(key string, old any, value json.RawMessage) error {
	if !json.Valid(value) {
		return fmt.Errorf("请检查设置值格式")
	}
	latest, err := settings.LoadChecked()
	if err != nil {
		return err
	}
	if key == "openInTray" {
		if latest.OpenInTray != old {
			return core.ErrChanged
		}
		if err := json.Unmarshal(value, &latest.OpenInTray); err != nil {
			return err
		}
		return settings.Save(latest)
	}
	was, ok := settingsapi.Value(latest, key)
	if !ok || !reflect.DeepEqual(was, old) {
		return core.ErrChanged
	}
	data, err := settingsapi.Body(latest, key, value)
	if err != nil {
		return err
	}
	_, _, err = settingsapi.Apply(data, false)
	if err == nil && (key == "currency" || key == "totalCurrency" || key == "chineseUnits") {
		all := settings.Load()
		widgets.UsageUnits.Store(widgets.ReadUnits(&all))
	}
	return err
}

func (d *Editor) inlineSetting(c *ui.Context, f Preference) {
	if enabled, ok := f.Inline.(bool); ok {
		d.Host.Toggle(c, f.Title, enabled, func() error {
			value, _ := json.Marshal(!enabled)
			return saveSetting(f.Key, enabled, value)
		})
		return
	}
	widgets.Row(c, 46).PaddingX(6).Children(func() {
		widgets.Flex(widgets.Label(c, f.Title, 14, widgets.Ink)).Tooltip(f.Key)
		choices := settingsapi.Choices[f.Key]
		options := make([]widgets.NamedValue, 0, len(choices))
		for _, value := range choices {
			label := widgets.Fallback(value, "默认")
			switch f.Key {
			case "theme":
				label = widgets.Fallback(map[string]string{"light": "浅色", "dark": "深色", "system": "跟随系统"}[value], label)
			case "lang":
				label = widgets.Fallback(map[string]string{"system": "跟随系统", "en": "English", "zh": "简体中文", "zh-TW": "繁體中文", "ja": "日本語", "de": "Deutsch", "ko": "한국어"}[value], label)
			case "tray":
				label = widgets.Fallback(map[string]string{"panel": "快速面板", "window": "主窗口"}[value], label)
			case "currency", "totalCurrency", "trayCurrency":
				label = widgets.Fallback(map[string]string{"usd": "美元", "cny": "人民币", "provider": "跟随供应商"}[value], label)
			case "dayStart":
				label = fmt.Sprintf("%02s:00", value)
			case "contrast":
				label = widgets.Fallback(map[string]string{settings.ContrastMore: "高对比度", settings.ContrastNormal: "标准"}[value], label)
			case "codexWarmup", "claudeWarmup":
				label = widgets.Fallback(map[string]string{"off": "关闭", "week": "每周", "all": "全部"}[value], label)
			}
			options = append(options, widgets.NamedValue{Value: value, Name: label})
		}
		choose := func(value string) {
			d.Host.ChangeAfter("已更新"+f.Title, func() error {
				data := json.RawMessage(value)
				if _, isString := f.Inline.(string); isString {
					data, _ = json.Marshal(value)
				}
				return saveSetting(f.Key, f.Inline, data)
			}, func() {
				if f.Key == "dayStart" {
					d.Host.InvalidateUsage()
				}
			})
		}
		current := fmt.Sprint(f.Inline)
		busy := d.Saving || d.Settings.Busy
		if widgets.FitsChoices(c, options, 278) {
			widgets.ChoiceBar(c, f.Title, current, options, busy, choose)
		} else {
			widgets.SelectValue(c, f.Title, current, options, choose).Width(192).Disabled(busy)
		}
	})
	widgets.Rule(c)
}

func (d *Editor) editPreference(field Preference) {
	key := field.Key
	d.Host.Prepare(field.Title, func(context.Context) (*core.Sheet, error) {
		current, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		orig, ok := settingsapi.Value(current, key)
		if !ok {
			return nil, core.ErrChanged
		}
		data, err := json.Marshal(orig)
		if err != nil {
			return nil, err
		}
		text := string(data)
		var telemetry settings.OTel
		switch x := orig.(type) {
		case string:
			text = x
		case []string:
			text = strings.Join(x, "\n")
		case settings.OTel:
			telemetry = x
		}
		return &core.Sheet{Title: field.Title, Body: func(c *ui.Context) {
			widgets.KeyValue(c, "Magpie", key)
			widgets.Rule(c)
			switch orig.(type) {
			case []string:
				widgets.Area(c, "每行一项", &text, 250)
			case settings.OTel:
				widgets.Checked(c, "启用 OpenTelemetry", &telemetry.Enabled)
				widgets.Input(c, "采集地址", "", &telemetry.Endpoint).Password()
				widgets.Checked(c, "指标", &telemetry.Metrics)
				widgets.Checked(c, "会话", &telemetry.Sessions)
				widgets.Checked(c, "请求内容", &telemetry.Bodies)
				widgets.Checked(c, "记录完整内容", &telemetry.BodiesWhole)
			case string:
				e := widgets.Input(c, "设置值", "留空恢复默认", &text)
				if proxyKey(key) {
					e.Password()
				}
			default:
				widgets.Area(c, "设置值   /   JSON", &text, 155)
			}
		}, Apply: func(context.Context) (string, error) {
			value := json.RawMessage(text)
			switch orig.(type) {
			case string:
				value, _ = json.Marshal(text)
			case []string:
				var lines []string
				for _, v := range strings.Split(text, "\n") {
					if strings.TrimSpace(v) != "" {
						lines = append(lines, strings.TrimSpace(v))
					}
				}
				value, _ = json.Marshal(lines)
			case settings.OTel:
				value, _ = json.Marshal(telemetry)
			}
			return "", saveSetting(key, orig, value)
		}, Success: func(string) {
			d.Tell("已保存 Magpie 设置")
			if key == "timeZone" {
				d.Host.InvalidateUsage()
			}
		}}, nil
	})
}

func (d *Editor) editAllowed(old []string) {
	value := strings.Join(old, "\n")
	d.Host.PromptSheet(&core.Sheet{Title: "来源地址限制", Body: func(c *ui.Context) {
		widgets.Paragraph(c, "每行一个 IP 地址或 CIDR 网段。清空将允许所有来源地址通过此项检查。")
		widgets.Area(c, "允许的来源", &value, 220)
	}, Apply: func(context.Context) (string, error) {
		allowed, err := settings.CleanAllowIPs(widgets.SplitList(value))
		if err != nil {
			return "", err
		}
		current, err := settings.LoadChecked()
		if err != nil {
			return "", err
		}
		if !slices.Equal(current.AllowIPs, old) {
			return "", core.ErrChanged
		}
		current.AllowIPs = allowed
		return "", settings.Save(current)
	}})
}

func (d *Editor) permissions(c *ui.Context, v *Configuration) {
	widgets.SectionLabel(c, "会话读取权限")
	toggle := func(p permission, all bool) {
		name := p.name
		if all {
			name = "以后发现的 Agent"
		}
		widgets.Row(c, 48).Gap(12).Children(func() {
			widgets.Flex(widgets.Label(c, name, 15, widgets.Ink))
			on := p.on
			ui.Switch(c.Key(name), &on).Label("允许读取 " + name).Disabled(d.Saving || d.Settings.Busy).OnChange(func() {
				d.Host.ChangeAfter("已更新会话权限", func() error {
					next := !p.on
					s, err := settings.LoadChecked()
					if err != nil {
						return err
					}
					if all {
						if (s.SessionReads != nil && s.SessionReads.All) != p.on {
							return core.ErrChanged
						}
						return sessions.SetReads(&next, nil)
					}
					if s.SessionReads.Reads(p.name) != p.on {
						return core.ErrChanged
					}
					return sessions.SetReads(nil, map[string]bool{p.name: next})
				}, d.Host.InvalidateUsage)
			})
		})
		widgets.Rule(c)
	}
	toggle(permission{on: v.future}, true)
	for _, p := range v.permissions {
		toggle(p, false)
	}
}

func (d *Editor) EditRules() {
	d.Host.Prepare("自定义规则", func(context.Context) (*core.Sheet, error) {
		s, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		data, _ := json.MarshalIndent(s.RedactRules, "", "  ")
		text := string(data)
		if len(s.RedactRules) == 0 {
			text = "[]"
		}
		return &core.Sheet{Title: "自定义脱敏规则", Body: func(c *ui.Context) {
			widgets.Paragraph(c, "每条规则包含 kind、prefix 或 regex。保存时由 Magpie 校验规则。")
			widgets.Area(c, "规则   /   JSON 数组", &text, 355)
		}, Apply: func(context.Context) (string, error) {
			var list []redact.Rule
			dec := json.NewDecoder(strings.NewReader(text))
			dec.DisallowUnknownFields()
			if !json.Valid([]byte(text)) || dec.Decode(&list) != nil {
				return "", fmt.Errorf("请检查 JSON 数组与字段")
			}
			checked, err := redact.CheckRules(list)
			if err != nil {
				return "", err
			}
			latest, err := settings.LoadChecked()
			if err != nil {
				return "", err
			}
			if !reflect.DeepEqual(latest.RedactRules, s.RedactRules) {
				return "", core.ErrChanged
			}
			latest.RedactRules = checked
			return "", settings.Save(latest)
		}}, nil
	})
}

func (d *Editor) maskTester(c *ui.Context, v *Configuration) {
	widgets.TitleRow(c, "测试脱敏", "网关脱敏"+widgets.EnabledText(v.enabled)+"   /   使用本机文本规则", func() {
		widgets.Button(c, "自定义规则", false, d.EditRules)
		widgets.Button(c, "脱敏设置", false, func() { d.OpenSettings("隐私与安全") })
	})
	widgets.Rule(c)
	widgets.Area(c, "待检查文本", &d.sample, 175)
	widgets.Row(c, 69).Gap(10).Children(func() {
		widgets.Button(c, "预览结果", true, func() {
			sample := d.sample
			d.previewBusy = true
			go func() {
				s, err := settings.LoadChecked()
				var text string
				if err == nil {
					text = redact.Preview(sample, redact.Options{Secrets: s.Redact, Personal: s.RedactPersonal, Words: s.RedactWords,
						WordsWhole: s.RedactWordsWhole, WordsAnyCase: s.RedactWordsAnyCase, Rules: s.RedactRules, Kinds: s.RedactKinds,
						Shape: s.RedactShape, Actions: s.RedactActions, Allow: s.RedactAllow})
				}
				d.Win.Update(func() {
					d.previewBusy = false
					if err != nil {
						d.Tell(core.ErrorText(err))
						return
					}
					if d.sample == sample {
						d.masked = text
					}
				})
			}()
		}).Disabled(d.previewBusy || d.sample == "")
		widgets.Button(c, "清空", false, func() { d.sample = ""; d.masked = "" })
	})
	widgets.SectionLabel(c, "预览")
	widgets.Paragraph(c, d.masked)
}

func (d *Editor) plugins(c *ui.Context, v *Configuration) {
	widgets.TitleRow(c, "插件管理", "Magpie 内置与本机扩展", func() {
		widgets.Button(c, "安装插件", false, func() {
			var spec string
			d.Host.PromptSheet(&core.Sheet{Title: "安装插件", Submit: "安装", Body: func(c *ui.Context) { widgets.Input(c, "插件来源", "名称或仓库地址", &spec) }, Apply: func(ctx context.Context) (string, error) {
				_, err := plugin.Add(ctx, strings.TrimSpace(spec))
				return "", err
			}})
		})
	})
	if v.pluginIssue != "" {
		widgets.Paragraph(c, v.pluginIssue)
	}
	for _, builtin := range []bool{true, false} {
		heading := "已安装的扩展"
		if builtin {
			heading = "内置插件"
		}
		widgets.SectionLabel(c, heading)
		for _, p := range v.plugins {
			if p.builtin != builtin {
				continue
			}
			if p.essential {
				widgets.KeyValue(c, p.name, "核心组件")
				widgets.Rule(c)
				continue
			}
			d.Host.Toggle(c.Key(p.id), p.name, p.enabled, func() error {
				if p.builtin {
					return pluginrt.Set(p.id, !p.enabled)
				}
				return plugin.SetOff(p.id, p.enabled)
			})
		}
	}
}

func (d *Editor) InvalidateSettings() { d.Settings.Stale = true }
