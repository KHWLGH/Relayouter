package i18n

import (
	"strings"
	"unicode"
)

// Some upstream and native controls build captions from a number and a
// label. Look up the entire count template first so each language can put
// its number in the right place. Never parse an ID or round a counter.
func (d *dictionary) count(s string) string {
	var pattern strings.Builder
	var numbers [6]string
	n, start := 0, 0
	for i := 0; i < len(s); {
		if s[i] < '0' || s[i] > '9' {
			i++
			continue
		}
		if n == len(numbers) {
			return ""
		}
		pattern.WriteString(s[start:i])
		pattern.WriteString("%d")
		j := i
		for i < len(s) && (s[i] >= '0' && s[i] <= '9' || s[i] == ',' && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9') {
			i++
		}
		numbers[n] = s[j:i]
		n++
		start = i
	}
	if n == 0 {
		return ""
	}
	pattern.WriteString(s[start:])
	format := d.word(pattern.String())
	if format == "" || strings.Count(format, "%d") != n {
		return ""
	}
	var out strings.Builder
	for _, num := range numbers[:n] {
		part, rest, _ := strings.Cut(format, "%d")
		out.WriteString(part)
		out.WriteString(num)
		format = rest
	}
	out.WriteString(format)
	return out.String()
}

// Handle inline status labels assembled by upstream code. Unknown words
// are kept intact. Do not try to replace substrings inside a name or path.
func (d *dictionary) caption(s string) string {
	if len(s) > 8192 || strings.Contains(s, "://") || strings.Contains(s, `:\`) || strings.Contains(s, ":/") || strings.HasPrefix(s, "/") || strings.IndexFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) }) < 0 {
		return s
	}
	if v := d.count(s); v != "" {
		return v
	}
	for _, suffix := range []string{"趋势", "占比", "排序"} {
		if title, ok := strings.CutSuffix(s, suffix); ok && title != "" {
			if name := d.word(strings.TrimSpace(title)); name != "" {
				if pattern := d.word("%s" + suffix); pattern != "" {
					return strings.Replace(pattern, "%s", name, 1)
				}
			}
		}
	}
	for _, prefix := range []string{"已更新", "输入", "前往", "筛选", "搜索", "查找", "清除", "选择", "查看", "打开", "编辑", "复制", "删除", "添加", "移除", "切换", "启用", "停用", "更新", "取消", "刷新"} {
		if tail, ok := strings.CutPrefix(s, prefix); ok && tail != "" {
			noun := d.word(strings.TrimSpace(tail))
			if noun != "" {
				if pattern := d.word(prefix + "%s"); pattern != "" {
					return strings.Replace(pattern, "%s", noun, 1)
				}
				if action := d.word(prefix); action != "" {
					return action + " " + noun
				}
			}
		}
	}
	var out strings.Builder
	start := 0
	changed, unknown := false, false
	write := func(end int) {
		part := s[start:end]
		if t := d.word(part); t != "" {
			changed = changed || part != t
			out.WriteString(t)
		} else {
			if strings.ContainsFunc(part, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
				unknown = true
			}
			out.WriteString(part)
		}
	}
	for i, r := range s {
		if r == ' ' || r == '\n' || r == '\t' || r == '，' || r == '：' || r == '（' || r == '）' || r == '、' || r == '。' {
			write(i)
			start = i + len(string(r))
			if d.lang == "en" || d.lang == "de" || d.lang == "ko" {
				switch r {
				case '，', '、':
					out.WriteString(", ")
					continue
				case '：':
					out.WriteString(": ")
					continue
				case '（':
					out.WriteString(" (")
					continue
				case '）':
					out.WriteString(")")
					continue
				case '。':
					out.WriteString(". ")
					continue
				}
			}
			out.WriteRune(r)
		}
	}
	if start == 0 {
		return s
	}
	write(len(s))
	if !changed || unknown {
		return s
	}
	return strings.TrimSuffix(out.String(), " ")
}
