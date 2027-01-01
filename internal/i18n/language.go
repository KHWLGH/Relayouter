// Package i18n translates interface copy at the presentation boundary. The
// catalog keys are the original Simplified Chinese labels, never persisted IDs.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/yetone/magpie/internal/uilang"
)

//go:embed *.json
var catalogs embed.FS

var current atomic.Pointer[dictionary]

type dictionary struct {
	lang   string
	column int
	labels map[string]*[5]string
}

var locales = [...]string{"en", "zh-TW", "ja", "de", "ko"}

// The default Chinese interface never decodes the catalogs. All other
// languages share the same immutable table across switches and windows.
var words = sync.OnceValue(func() map[string]*[5]string {
	all := make(map[string]*[5]string)
	files, err := catalogs.ReadDir(".")
	if err != nil {
		panic(err)
	}
	for _, file := range files {
		b, err := catalogs.ReadFile(file.Name())
		if err != nil {
			panic(err)
		}
		if err := json.Unmarshal(b, &all); err != nil {
			panic(file.Name() + ": " + err.Error())
		}
	}
	return all
})

func (d *dictionary) word(key string) string {
	if row := d.labels[key]; row != nil {
		return row[d.column]
	}
	return ""
}

func Pick(pref string) string { return uilang.Pick(pref, uilang.System) }

// Set publishes a complete catalog in one step. Readers (including tray
// notifications and background jobs) can keep using the old one until then.
func Set(pref string) {
	lang := Pick(pref)
	if lang == Lang() {
		return
	}
	if lang == "zh" {
		current.Store(nil)
		return
	}
	for i, code := range locales {
		if code == lang {
			current.Store(&dictionary{lang: lang, column: i, labels: words()})
			return
		}
	}
}

func Lang() string {
	if d := current.Load(); d != nil {
		return d.lang
	}
	return "zh"
}

// Localized reads an upstream multilingual field. Preserve the source if its
// author supplies no translation for the active locale.
func Localized(values map[string]string, fallback string) string {
	lang := Lang()
	for _, key := range tags[lang] {
		if v := values[key]; v != "" {
			return v
		}
	}
	if fallback != "" {
		return fallback
	}
	for _, key := range []string{"en", "en-US", "zh", "zh-CN"} {
		if v := values[key]; v != "" {
			return v
		}
	}
	return ""
}

var tags = map[string][]string{
	"zh":    {"zh", "zh-CN", "zh-Hans", "zh-Hans-CN"},
	"zh-TW": {"zh-TW", "zh-Hant", "zh-HK", "zh-Hant-TW", "zh"},
	"en":    {"en", "en-US", "en-GB"},
	"de":    {"de", "de-DE"},
	"ja":    {"ja", "ja-JP"},
	"ko":    {"ko", "ko-KR"},
}

func T(text string) string {
	d := current.Load()
	if d == nil || text == "" {
		return text
	}
	if v := d.word(text); v != "" {
		return v
	}
	return d.dynamic(text)
}

func F(format string, args ...any) string {
	// Some count templates have a separate singular entry. Keep any
	// following arguments intact (e.g. a file name or a size).
	if d := current.Load(); d != nil && len(args) != 0 && strings.HasPrefix(format, "%d ") && args[0] == 1 {
		if one := d.word("1" + format[2:]); one != "" {
			return fmt.Sprintf(one, args[1:]...)
		}
	}
	return fmt.Sprintf(T(format), args...)
}

// Action translates the verb in a control label such as "编辑 <name>".
// The suffix is an opaque name and may itself be a catalog key or a URL.
func Action(label string) string {
	d := current.Load()
	if d == nil {
		return label
	}
	if value := d.word(label); value != "" {
		return value
	}
	verb, name, ok := strings.Cut(label, " ")
	if ok && name != "" {
		switch verb {
		case "编辑", "打开", "分配", "资源操作", "检查连接", "移除项目", "移入回收站", "查看回收记录", "密钥管理", "启用", "停用", "禁用", "复制", "复制模型":
			if action := d.word(verb); action != "" {
				return action + " " + name
			}
		}
	}
	return d.dynamic(label)
}

func (d *dictionary) dynamic(s string) string {
	key := strings.TrimSpace(s)
	if key != "" && key != s {
		if v := d.word(key); v != "" {
			start := strings.Index(s, key)
			return s[:start] + v + s[start+len(key):]
		}
	}
	return d.caption(s)
}
