package preferences

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/yetone/magpie/relayouter/internal/clientprefs"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

// The JSON tags are also the control keys. Use the same allowlist for
// reading a row, checking its old value and routing its write.
var displayKeys = func() map[string]int {
	t := reflect.TypeFor[clientprefs.Display]()
	keys := make(map[string]int, t.NumField())
	for i := range t.NumField() {
		key, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		keys[key] = i
	}
	return keys
}()

func displayValue(p *clientprefs.Display, key string) any {
	return reflect.ValueOf(p).Elem().Field(displayKeys[key]).Interface()
}

func saveDisplaySetting(key string, old any, value json.RawMessage) error {
	return clientprefs.Edit(func(p *clientprefs.Display) error {
		if !reflect.DeepEqual(displayValue(p, key), old) {
			return core.ErrChanged
		}
		field := reflect.ValueOf(p).Elem().Field(displayKeys[key])
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) && field.Kind() != reflect.Pointer {
			return errors.New("请检查设置值格式")
		}
		// Decode into a fresh value so removing a provider from trayWindows
		// actually removes the old map entry.
		field.SetZero()
		return json.Unmarshal(value, field.Addr().Interface())
	})
}

func displayFields(p *clientprefs.Display) []Preference {
	if p == nil {
		return nil
	}
	fields := []Preference{{Key: "openInTray", Category: "托盘", Title: "启动时仅显示托盘图标", Inline: p.OpenInTray}}
	for _, key := range []string{
		"lang", "theme", "contrast", "reduceMotion", "uiFont", "codeFont",
		"tray", "trayUsageEvery", "trayNoNumber", "trayPace", "trayNoCost", "trayCurrency",
	} {
		meta := SettingLabels[key]
		f := Preference{Key: key, Category: meta.Category, Title: meta.Title, Inline: displayValue(p, key)}
		switch key {
		case "lang":
			f.aliases = "跟随系统 语言 語言 语言设置 界面語言 language locale system 简体中文 繁體中文 English 日本語 Deutsch 한국어 言語 Sprache 언어"
		case "trayUsageEvery":
			f.aliases = "缓存间隔（分） 分钟"
		case "theme":
			f.aliases = "深色模式 暗色模式 夜间模式 浅色模式 黑暗模式 外观 皮肤 dark light darkmode"
		case "reduceMotion":
			f.aliases = "动画 动效 animation"
		case "contrast":
			f.aliases = "高对比度 标准对比度 无障碍 看不清"
		}
		fields = append(fields, f)
	}
	return fields
}

func (d *Editor) SetDisplay(p *clientprefs.Display) {
	d.Display = p
	v := d.Settings.Data
	if v == nil {
		return
	}
	if v.displayIssue != "" {
		// Restore the omitted rows after the file is repaired on disk.
		v.Fields = slices.Insert(v.Fields, len(localFields()), displayFields(p)...)
		v.displayIssue = ""
		return
	}
	for i := range v.Fields {
		f := &v.Fields[i]
		if _, local := displayKeys[f.Key]; local {
			f.Inline = displayValue(p, f.Key)
		}
	}
}

func (d *Editor) TogglePin(on bool, message string) {
	d.Host.ChangeDisplay("onTop", message, func() error {
		return saveSetting("onTop", on, json.RawMessage(strconv.FormatBool(!on)))
	})
}
