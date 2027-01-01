package preferences

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

func splitWaysOut(values []string) (regions, addresses string) {
	var codes, ips []string
	for _, v := range values {
		if len(v) == 2 && !strings.Contains(v, ":") {
			codes = append(codes, v)
		} else {
			ips = append(ips, v)
		}
	}
	return strings.Join(codes, ", "), strings.Join(ips, "\n")
}

// Keep Magpie's two-letter region format and IP/CIDR parser. Split common
// pasted lists as well as individual entries, preserving the user's order.
func parseWaysOut(regions, addresses string) (values []string, count int, issue string) {
	seen := map[string]bool{}
	for i, text := range []string{regions, addresses} {
		for j, v := range strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(",，、;；", r) }) {
			if i == 0 {
				v = strings.ToUpper(v)
				if len(v) != 2 || strings.Contains(v, ":") || !settings.WayOut(v) {
					return nil, 0, fmt.Sprintf("第 %d 个地区请填写两位字母代码，例如 JP", j+1)
				}
			} else if len(v) == 2 || !settings.WayOut(v) {
				return nil, 0, fmt.Sprintf("第 %d 项请填写 IP 地址或 CIDR 网段", j+1)
			}
			if !seen[v] {
				seen[v] = true
				values = append(values, v)
				if i == 0 {
					count++
				}
			}
		}
	}
	return values, count, ""
}

func waysOutSheet(old []string, hold bool) *core.Sheet {
	originalRegions, originalIPs := splitWaysOut(old)
	regions, addresses := originalRegions, originalIPs
	dirty := func() bool { return regions != originalRegions || addresses != originalIPs }
	validate := func() string { _, _, issue := parseWaysOut(regions, addresses); return issue }
	return &core.Sheet{Dirty: dirty, Validate: validate, Body: func(c *ui.Context) {
		note := "检测到不符合条件的出口时，仅发出提醒。"
		if hold {
			note = "检测到不符合条件的出口时，将暂停 Claude 订阅请求。"
		}
		modelHint(c, "自定义列表会替代 Anthropic 支持的地区列表。地区或 IP 匹配任意一项即可。"+note)
		widgets.Input(c, "允许的地区代码", "例如 US, JP, SG", &regions)
		widgets.Area(c, "允许的 IP 或网段（每行一项）", &addresses, 90)
		widgets.Row(c, 48).Gap(8).Children(func() {
			next, count, issue := parseWaysOut(regions, addresses)
			summary := "跟随 Anthropic"
			if issue != "" {
				summary = "请检查列表"
			} else if len(next) > 0 {
				summary = fmt.Sprintf("%d 个地区 · %d 项地址", count, len(next)-count)
			}
			widgets.Flex(widgets.Label(c, summary, 13, widgets.Body))
			widgets.Button(c, "恢复默认", false, func() { regions, addresses = "", "" }).Disabled(regions == "" && addresses == "")
		})
		modelHint(c, "支持 IPv4、IPv6 与 CIDR 网段，例如 192.0.2.0/24。保存时自动合并重复项。")
		modelHint(c, "需要后台检测时，可在「隐私与安全」中开启「后台检测 Claude 出口地区」。")
	}, Apply: advancedSave(validate, func(s *settings.Settings) error {
		if !slices.Equal(old, s.ClaudeWaysOut) || hold != s.ClaudeRegionHold {
			return core.ErrChanged
		}
		if dirty() {
			s.ClaudeWaysOut, _, _ = parseWaysOut(regions, addresses)
		}
		return nil
	})}
}

func codePreview(retry, pass string) string {
	r, err := settings.ParseCodes(retry)
	if err != nil {
		return ""
	}
	p, err := settings.ParseCodes(pass)
	if err != nil {
		return ""
	}
	var retried, passed, overlap int
	for code := 400; code <= 599; code++ {
		listed := settings.CodesHave(r, code)
		if settings.CodesHave(p, code) {
			passed++
			if listed {
				overlap++
			}
		} else if listed {
			retried++
		}
	}
	summary := "由 Magpie 判断是否重试"
	if len(r) > 0 {
		summary = fmt.Sprintf("可重试 %d 个状态码", retried)
	}
	if passed > 0 {
		summary += fmt.Sprintf("，直接返回 %d 个", passed)
	}
	if overlap > 0 {
		summary += fmt.Sprintf("（含 %d 个重叠项）", overlap)
	}
	return summary + "。"
}

func statusCodesSheet(key, oldRetry, oldPass string) *core.Sheet {
	retry, pass := oldRetry, oldPass
	validate := func() string {
		if err := validateCodes(retry); err != nil {
			return "重试规则 · " + err.Error()
		}
		if err := validateCodes(pass); err != nil {
			return "直返规则 · " + err.Error()
		}
		return ""
	}
	return &core.Sheet{Saved: "已保存 HTTP 状态码规则", Dirty: func() bool { return retry != oldRetry || pass != oldPass }, Validate: validate, Body: func(c *ui.Context) {
		modelHint(c, "状态码用逗号或空格分隔。直接返回优先于重试，供应商单独设置的规则优先于全局规则。")
		row := func(k string) {
			title, placeholder, value := "触发重试", "留空由 Magpie 判断", &retry
			examples := []string{"429", "500-599", "429, 500-599"}
			if k == "passCodes" {
				title, placeholder, value = "直接返回", "留空不额外指定", &pass
				examples = []string{"400", "401, 403", "400-499"}
			}
			widgets.Input(c, title+"的状态码", placeholder, value)
			options := append([]widgets.NamedValue{{Name: "默认"}}, widgets.Values(examples)...)
			widgets.ChoiceBar(c, title+"规则", *value, options, false, func(v string) { *value = v })
		}
		if key == "passCodes" {
			row("passCodes")
			row("retryCodes")
		} else {
			row("retryCodes")
			row("passCodes")
		}
		ui.Box(c).Height(6)
		if summary := codePreview(retry, pass); summary != "" {
			modelHint(c, summary)
		}
		modelHint(c, "可填写 400–599 之间的状态码或范围。实际重试还受重试次数和错误类型限制。")
	}, Apply: advancedSave(validate, func(s *settings.Settings) error {
		if s.RetryCodes != oldRetry || s.PassCodes != oldPass {
			return core.ErrChanged
		}
		s.RetryCodes, s.PassCodes = strings.TrimSpace(retry), strings.TrimSpace(pass)
		return settings.RetryRulesOK(s.RetryCount, s.RetryCodes, s.PassCodes)
	})}
}
