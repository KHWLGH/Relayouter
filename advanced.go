package main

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
)

type configuration struct {
	fields        []preference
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
type preference struct {
	key, category, title, value string
	// Only simple inline choices are kept, never proxy addresses or telemetry secrets.
	inline any
}

func readSettings(ctx context.Context) (*configuration, error) {
	s, err := settings.LoadChecked()
	if err != nil {
		return nil, err
	}
	v := &configuration{address: gateway.Addr(), lan: s.LAN, allowed: s.AllowIPs, ruleCount: len(s.RedactRules), enabled: !s.MaskingOff}
	for _, key := range settingsapi.Keys {
		raw, ok := settingsapi.Value(s, key)
		if !ok {
			continue
		}
		meta := settingLabels[key]
		f := preference{key: key, category: fallback(meta.category, "通用"), title: fallback(meta.title, key), value: preferenceValue(key, raw)}
		if _, isBool := raw.(bool); isBool || len(settingsapi.Choices[key]) > 0 {
			f.inline = raw
		}
		v.fields = append(v.fields, f)
	}
	if s.SessionReads != nil {
		v.future = s.SessionReads.All
	}
	for _, id := range sessions.Found() {
		v.permissions = append(v.permissions, permission{id, s.SessionReads.Reads(id)})
	}
	v.providerIssue = errorText(provider.FileError())
	f, _, err := pluginrt.Load()
	if err != nil {
		v.pluginIssue = errorText(err)
	} else {
		manifests := pluginrt.Registered()
		composed := pluginrt.Compose(manifests, f)
		for _, m := range manifests {
			for _, state := range composed {
				if state.ID == m.ID {
					v.plugins = append(v.plugins, extension{fallback(m.Name, m.ID), m.ID, state.Enabled, true, m.Essential})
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
		return enabledText(raw.Enabled)
	case bool:
		return enabledText(raw)
	case []string:
		return fmt.Sprintf("%d 项", len(raw))
	case string:
		return fallback(raw, "默认")
	}
	data, _ := json.Marshal(v)
	if string(data) == "null" || len(data) == 0 {
		return "默认"
	}
	return string(data)
}

func (d *desktop) openSettings(group string) {
	d.settingsGroup = group
	d.settingsFilter = ""
	d.visit("Advanced", "Magpie 设置")
}
func (d *desktop) settingView(c *ui.Context, v *configuration) {
	switch d.sub {
	case "会话权限":
		scrollPage(c, d.sub, func() { d.permissions(c, v) })
	case "插件":
		scrollPage(c, d.sub, func() { d.plugins(c, v) })
	case "脱敏":
		scrollPage(c, d.sub, func() { d.maskTester(c, v) })
	case "备份":
		scrollPage(c, d.sub, func() { d.backups(c) })
	case "诊断":
		scrollPage(c, d.sub, func() {
			sectionLabel(c, "运行诊断")
			keyValue(c, "Magpie 配置", "读取正常")
			keyValue(c, "供应商配置", fallback(v.providerIssue, "读取正常"))
			keyValue(c, "插件配置", fallback(v.pluginIssue, "读取正常"))
			keyValue(c, "网关地址", v.address)
			state := "就绪"
			if d.refreshing {
				state = "正在同步"
			} else if d.refreshError != "" {
				state = d.refreshError
			} else if d.readError != "" {
				state = d.readError
			}
			keyValue(c, "用量索引", state)
			if d.page != nil {
				keyValue(c, "最近同步", d.page.Updated.Local().Format("2006-01-02 15:04:05"))
			}
			linkRow(c, "检查网关", "查看运行进程和接入状态", func() { d.visit("Gateway", "") })
			linkRow(c, "重新同步", "重新读取本机账本", d.refresh)
		})
	default:
		d.magpieSettings(c, v)
	}
}
func (d *desktop) magpieSettings(c *ui.Context, v *configuration) {
	group := fallback(d.settingsGroup, "通用")
	separateSearch := d.contentWidth < 675
	row(c, 60).Gap(7).Children(func() {
		for _, tab := range settingsGroups {
			tabButton(c, tab, tab == group && d.settingsFilter == "", func() { d.settingsGroup = tab; d.settingsFilter = "" })
		}
		if !separateSearch {
			ui.Spacer(c)
			searchField(c, "设置查找", &d.settingsFilter, "查找设置").Width(173)
		}
	})
	if separateSearch {
		searchField(c, "设置查找", &d.settingsFilter, "查找设置").FillWidth().MarginBottom(13)
	}
	rule(c)
	scrollPage(c, group+d.settingsFilter, func() {
		if group == "隐私与安全" && d.settingsFilter == "" {
			linkRow(c, "自定义规则", fmt.Sprintf("%d 条", v.ruleCount), d.editRules)
			linkRow(c, "测试脱敏", "在本机预览", func() { d.visit("Advanced", "脱敏") })
			linkRow(c, "会话读取权限", "按 Agent 设置", func() { d.visit("Advanced", "会话权限") })
		}
		if group == "网络与共享" && d.settingsFilter == "" {
			keyValue(c, "监听地址", v.address)
			keyValue(c, "局域网共享", enabledText(v.lan))
			linkRow(c, "来源地址限制", fallback(strings.Join(v.allowed, "、"), "无限制"), func() { d.editAllowed(v.allowed) })
			linkRow(c, "网关密钥", "管理接入授权", func() { d.visit("Gateway", "网关密钥") })
		}
		count := 0
		for _, field := range v.fields {
			if d.settingsFilter == "" && field.category != group || !matches(d.settingsFilter, field.key, field.title, field.category) {
				continue
			}
			count++
			if field.inline != nil {
				d.inlineSetting(c.Key(field.key), field)
				continue
			}
			action(c, "设置 "+field.key, func() { d.editPreference(field) }).FillWidth().Height(46).PaddingX(6).Gap(16).Children(func() {
				label(c, field.title, 14, ink).Tooltip(field.key)
				flex(label(c, field.value, 14, body)).TextAlign(ui.End).Tooltip(field.value)
				icon(c, "next", 16, body)
			})
			rule(c)
		}
		if count == 0 {
			empty(c, "暂无匹配的设置")
		}
	})
}

func saveSetting(key string, old any, value json.RawMessage) error {
	if !json.Valid(value) {
		return fmt.Errorf("请检查设置值格式")
	}
	latest, err := settings.LoadChecked()
	if err != nil {
		return err
	}
	was, ok := settingsapi.Value(latest, key)
	if !ok || !reflect.DeepEqual(was, old) {
		return errChanged
	}
	data, err := settingsapi.Body(latest, key, value)
	if err != nil {
		return err
	}
	_, _, err = settingsapi.Apply(data, false)
	if err == nil && (key == "currency" || key == "totalCurrency" || key == "chineseUnits") {
		all := settings.Load()
		usageUnits.Store(readUnits(&all))
	}
	return err
}

func (d *desktop) inlineSetting(c *ui.Context, f preference) {
	if enabled, ok := f.inline.(bool); ok {
		d.toggle(c, f.title, enabled, func() error {
			value, _ := json.Marshal(!enabled)
			return saveSetting(f.key, enabled, value)
		})
		return
	}
	row(c, 46).PaddingX(6).Children(func() {
		flex(label(c, f.title, 14, ink)).Tooltip(f.key)
		choices := settingsapi.Choices[f.key]
		options := make([]namedValue, 0, len(choices))
		for _, value := range choices {
			label := fallback(value, "默认")
			switch f.key {
			case "theme":
				label = fallback(map[string]string{"light": "浅色", "dark": "深色", "system": "跟随系统"}[value], label)
			case "lang":
				label = fallback(map[string]string{"system": "跟随系统", "en": "English", "zh": "简体中文", "zh-TW": "繁體中文", "ja": "日本語", "de": "Deutsch", "ko": "한국어"}[value], label)
			case "tray":
				label = fallback(map[string]string{"panel": "快速面板", "window": "主窗口"}[value], label)
			case "currency", "totalCurrency", "trayCurrency":
				label = fallback(map[string]string{"usd": "美元", "cny": "人民币", "provider": "跟随供应商"}[value], label)
			case "dayStart":
				label = fmt.Sprintf("%02s:00", value)
			case "contrast":
				label = fallback(map[string]string{settings.ContrastMore: "高对比度", settings.ContrastNormal: "标准"}[value], label)
			case "codexWarmup", "claudeWarmup":
				label = fallback(map[string]string{"off": "关闭", "week": "每周", "all": "全部"}[value], label)
			}
			options = append(options, namedValue{value, label})
		}
		selectValue(c, f.title, fmt.Sprint(f.inline), options, func(value string) {
			d.changeAfter("已更新"+f.title, func() error {
				data := json.RawMessage(value)
				if _, isString := f.inline.(string); isString {
					data, _ = json.Marshal(value)
				}
				return saveSetting(f.key, f.inline, data)
			}, func() {
				if f.key == "dayStart" {
					d.invalidateUsage()
				}
			})
		}).Width(213).Disabled(d.saving || d.settings.busy)
	})
	rule(c)
}

func (d *desktop) editPreference(field preference) {
	key := field.key
	d.prepare(field.title, func(context.Context) (*sheet, error) {
		current, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		orig, ok := settingsapi.Value(current, key)
		if !ok {
			return nil, errChanged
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
		return &sheet{title: field.title, body: func(c *ui.Context) {
			keyValue(c, "Magpie", key)
			rule(c)
			switch orig.(type) {
			case []string:
				area(c, "每行一项", &text, 250)
			case settings.OTel:
				checked(c, "启用 OpenTelemetry", &telemetry.Enabled)
				input(c, "采集地址", "", &telemetry.Endpoint).Password()
				checked(c, "指标", &telemetry.Metrics)
				checked(c, "会话", &telemetry.Sessions)
				checked(c, "请求内容", &telemetry.Bodies)
				checked(c, "记录完整内容", &telemetry.BodiesWhole)
			case string:
				e := input(c, "设置值", "留空恢复默认", &text)
				if proxyKey(key) {
					e.Password()
				}
			default:
				area(c, "设置值   /   JSON", &text, 155)
			}
		}, apply: func(context.Context) (string, error) {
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
		}, success: func(string) {
			d.tell("已保存 Magpie 设置")
			if key == "timeZone" {
				d.invalidateUsage()
			}
		}}, nil
	})
}

func (d *desktop) editAllowed(old []string) {
	value := strings.Join(old, "\n")
	d.promptSheet(&sheet{title: "来源地址限制", body: func(c *ui.Context) {
		paragraph(c, "每行一个 IP 地址或 CIDR 网段。清空将允许所有来源地址通过此项检查。")
		area(c, "允许的来源", &value, 220)
	}, apply: func(context.Context) (string, error) {
		allowed, err := settings.CleanAllowIPs(splitList(value))
		if err != nil {
			return "", err
		}
		current, err := settings.LoadChecked()
		if err != nil {
			return "", err
		}
		if !slices.Equal(current.AllowIPs, old) {
			return "", errChanged
		}
		current.AllowIPs = allowed
		return "", settings.Save(current)
	}})
}

func (d *desktop) permissions(c *ui.Context, v *configuration) {
	sectionLabel(c, "会话读取权限")
	toggle := func(p permission, all bool) {
		name := p.name
		if all {
			name = "以后发现的 Agent"
		}
		row(c, 48).Gap(12).Children(func() {
			flex(label(c, name, 15, ink))
			on := p.on
			ui.Switch(c.Key(name), &on).Label("允许读取 " + name).Disabled(d.saving || d.settings.busy).OnChange(func() {
				d.changeAfter("已更新会话权限", func() error {
					next := !p.on
					s, err := settings.LoadChecked()
					if err != nil {
						return err
					}
					if all {
						if (s.SessionReads != nil && s.SessionReads.All) != p.on {
							return errChanged
						}
						return sessions.SetReads(&next, nil)
					}
					if s.SessionReads.Reads(p.name) != p.on {
						return errChanged
					}
					return sessions.SetReads(nil, map[string]bool{p.name: next})
				}, d.invalidateUsage)
			})
		})
		rule(c)
	}
	toggle(permission{on: v.future}, true)
	for _, p := range v.permissions {
		toggle(p, false)
	}
}
func (d *desktop) editRules() {
	d.prepare("自定义规则", func(context.Context) (*sheet, error) {
		s, err := settings.LoadChecked()
		if err != nil {
			return nil, err
		}
		data, _ := json.MarshalIndent(s.RedactRules, "", "  ")
		text := string(data)
		if len(s.RedactRules) == 0 {
			text = "[]"
		}
		return &sheet{title: "自定义脱敏规则", body: func(c *ui.Context) {
			paragraph(c, "每条规则包含 kind、prefix 或 regex。保存时由 Magpie 校验规则。")
			area(c, "规则   /   JSON 数组", &text, 355)
		}, apply: func(context.Context) (string, error) {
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
				return "", errChanged
			}
			latest.RedactRules = checked
			return "", settings.Save(latest)
		}}, nil
	})
}
func (d *desktop) maskTester(c *ui.Context, v *configuration) {
	titleRow(c, "测试脱敏", "网关脱敏"+enabledText(v.enabled)+"   /   使用本机文本规则", func() {
		button(c, "自定义规则", false, d.editRules)
		button(c, "脱敏设置", false, func() { d.openSettings("隐私与安全") })
	})
	rule(c)
	area(c, "待检查文本", &d.sample, 175)
	row(c, 69).Gap(10).Children(func() {
		button(c, "预览结果", true, func() {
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
				d.win.Update(func() {
					d.previewBusy = false
					if err != nil {
						d.tell(errorText(err))
						return
					}
					if d.sample == sample {
						d.masked = text
					}
				})
			}()
		}).Disabled(d.previewBusy || d.sample == "")
		button(c, "清空", false, func() { d.sample = ""; d.masked = "" })
	})
	sectionLabel(c, "预览")
	paragraph(c, d.masked)
}
func (d *desktop) plugins(c *ui.Context, v *configuration) {
	titleRow(c, "插件管理", "Magpie 内置与本机扩展", func() {
		button(c, "安装插件", false, func() {
			var spec string
			d.promptSheet(&sheet{title: "安装插件", submit: "安装", body: func(c *ui.Context) { input(c, "插件来源", "名称或仓库地址", &spec) }, apply: func(ctx context.Context) (string, error) {
				_, err := plugin.Add(ctx, strings.TrimSpace(spec))
				return "", err
			}})
		})
	})
	if v.pluginIssue != "" {
		paragraph(c, v.pluginIssue)
	}
	for _, builtin := range []bool{true, false} {
		heading := "已安装的扩展"
		if builtin {
			heading = "内置插件"
		}
		sectionLabel(c, heading)
		for _, p := range v.plugins {
			if p.builtin != builtin {
				continue
			}
			if p.essential {
				keyValue(c, p.name, "核心组件")
				rule(c)
				continue
			}
			d.toggle(c.Key(p.id), p.name, p.enabled, func() error {
				if p.builtin {
					return pluginrt.Set(p.id, !p.enabled)
				}
				return plugin.SetOff(p.id, p.enabled)
			})
		}
	}
}
