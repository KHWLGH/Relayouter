package connections

import (
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type providerQuickFill struct {
	open bool
	text string
	undo func()
}

func (v *providerEditor) rememberFill() {
	fields, api, workspace := slices.Clone(v.fields), v.baseAPI, v.workspace
	v.fill.undo = func() { v.fields, v.baseAPI, v.workspace = fields, api, workspace }
}

func (v *providerEditor) undoField(c *ui.Context, form *core.Sheet) {
	if v.fill.undo != nil {
		widgets.Tip(c, widgets.Button(c, "撤销", false, func() {
			v.fill.undo()
			v.fill.undo, form.Issue = nil, ""
		}).Label(i18n.T("撤销地址填写")), "撤销地址填写")
	}
}

// DetectBase is Magpie's offline URL normalizer, including whole endpoints
// copied from vendor documentation. It does not perform API detection.
func providerBase(raw, api string) string {
	base := provider.WithScheme(raw, "https")
	if api != "gemini" {
		if u, err := url.Parse(base); err == nil && strings.Trim(u.Path, "/") == "v1beta" {
			base = u.Scheme + "://" + u.Host
		}
	}
	if api == "decide" {
		base = provider.DecideBase(base)
	}
	return provider.DetectBase(base, provider.Protocol(api))
}

func (v *providerEditor) completeAPIs() error {
	from := v.field(v.baseAPI)
	base := provider.WithScheme(from.text, "https")
	if base == "" || from.private || !editableAddress(v.before, base) || v.privateOption(base) {
		return errors.New("请先填写可公开的主协议地址")
	}
	v.rememberFill()
	for _, api := range []string{"chat", "responses", "anthropic", "gemini"} {
		field := v.field(api)
		if !field.private && field.text == "" {
			field.text = providerBase(base, api)
		}
	}
	return nil
}

func (v *providerEditor) quickField(c *ui.Context, form *core.Sheet) {
	widgets.Row(c, 40).Gap(6).Children(func() {
		widgets.Flex(providerInput(c, "快捷填写内容", "粘贴 API 地址、cURL 或环境变量", &v.fill.text).Password()).
			OnPaste(func(text string) bool {
				v.fill.text = text
				return true
			})
		widgets.Button(c, "填入表单", false, func() { form.Issue = core.ErrorText(v.fillSetup(v.fill.text)) })
	})
}

// Read only the API address and one inference key from pasted examples.
// Never interpret shell syntax, read files or expand environment variables.
var (
	setupURL         = regexp.MustCompile(`(?i)https?://[^\s"'<>\x60\\]+`)
	setupEnv         = regexp.MustCompile(`(?i)(?:^|[\s"'{,;:])(?:(OPENAI|ANTHROPIC|CLAUDE|GEMINI|GOOGLE|GOOGLE_GEMINI)_)?(BASE[ _]URL|API_BASE|API_URL|API_BASE_URL|API_KEY|AUTH_TOKEN|API_TOKEN|APIKEY|KEY)["']?\s*(?:=|:|\s)\s*["']?([^\s"',;{}\\]+)`)
	setupAuth        = regexp.MustCompile(`(?i)(?:-H|--header)\s*["']?(?:authorization|x-api-key|api-key|x-goog-api-key)\s*:\s*(?:bearer\s+)?([^\s"'\\]+)`)
	setupPlaceholder = regexp.MustCompile(`(?i)^[$%<{\[]|^your[_-]|^api[_-]?key$|x{6,}|\.\.\.|…`)
)

func (v *providerEditor) pasteSetup(form *core.Sheet, text string) bool {
	if !isCurl(text) && !setupEnv.MatchString(text) && !strings.ContainsAny(strings.TrimSpace(text), "\r\n \t") {
		return false
	}
	form.Issue = core.ErrorText(v.fillSetup(text))
	return true
}

func isCurl(text string) bool {
	head := strings.TrimSpace(text)
	if i := strings.IndexAny(head, " \r\n\t"); i >= 0 {
		head = head[:i]
	}
	return strings.EqualFold(head, "curl") || strings.EqualFold(head, "curl.exe")
}

func setupAPI(prefix, raw, fallback string) string {
	switch strings.ToUpper(prefix) {
	case "ANTHROPIC", "CLAUDE":
		return "anthropic"
	case "GEMINI", "GOOGLE", "GOOGLE_GEMINI":
		return "gemini"
	case "OPENAI":
		fallback = "chat"
	}
	u := strings.ToLower(strings.TrimRight(raw, "/"))
	switch {
	case strings.HasSuffix(u, "/responses"):
		return "responses"
	case strings.HasSuffix(u, "/chat/completions"):
		return "chat"
	case strings.HasSuffix(u, "/messages"), strings.HasSuffix(u, "/anthropic"):
		return "anthropic"
	case strings.HasSuffix(u, "/v1beta"), strings.HasSuffix(u, ":generatecontent"), strings.HasSuffix(u, ":streamgeneratecontent"):
		return "gemini"
	case strings.HasSuffix(u, "/systemone"):
		return "decide"
	}
	return fallback
}

func (v *providerEditor) fillSetup(text string) error {
	text = strings.TrimSpace(text)
	invalid := errors.New("请填写不含凭据或查询参数的 API 地址，或粘贴单个供应商的示例")
	if !v.adding || v.preset != nil || text == "" || len(text) > 128<<10 {
		return invalid
	}
	var key, first, host string
	var origin *url.URL
	sameSite := func(raw string) bool {
		if strings.TrimSpace(raw) == "" {
			return true
		}
		raw = provider.WithScheme(raw, "https")
		u, err := url.Parse(raw)
		if err != nil || !v.displayAddress(raw) || u.Hostname() == "" {
			return false
		}
		if origin == nil {
			origin = u
		}
		return origin.Scheme == u.Scheme && provider.SameOrigin(origin.Scheme, origin.Host, u.Scheme, u.Host)
	}
	bases := map[string]string{}
	add := func(prefix, raw string) bool {
		api := setupAPI(prefix, raw, v.baseAPI)
		raw = provider.WithScheme(raw, "https")
		if raw == "" || strings.ContainsAny(raw, "$<>{}\\") || !sameSite(raw) {
			return false
		}
		if first == "" {
			first, host = api, origin.Host
		}
		base := providerBase(raw, api)
		if old, ok := bases[api]; ok && old != base {
			return false
		}
		bases[api] = base
		return true
	}
	switch {
	case isCurl(text):
		urls := setupURL.FindAllString(text, 2)
		if len(urls) != 1 || !add("", urls[0]) {
			return invalid
		}
		for _, auth := range setupAuth.FindAllStringSubmatch(text, -1) {
			if key != "" && key != auth[1] {
				return invalid
			}
			key = auth[1]
		}
	case setupEnv.MatchString(text):
		for _, match := range setupEnv.FindAllStringSubmatch(text, -1) {
			switch strings.ToUpper(match[2]) {
			case "API_KEY", "AUTH_TOKEN", "API_TOKEN", "APIKEY", "KEY":
				if key != "" && key != match[3] {
					return errors.New("检测到多把密钥，请逐个添加供应商")
				}
				key = match[3]
			default:
				if !add(match[1], match[3]) {
					return invalid
				}
			}
		}
		// Don't silently ignore a second site in an unrecognized variable.
		for _, raw := range setupURL.FindAllString(text, -1) {
			if !sameSite(strings.TrimRight(raw, ",;}")) {
				return invalid
			}
		}
	default:
		parts := strings.Fields(text)
		if len(parts) > 2 || !strings.Contains(parts[0], "://") && !strings.Contains(parts[0], ".") || !add("", parts[0]) {
			return invalid
		}
		if len(parts) == 2 {
			key = parts[1]
		}
	}
	if setupPlaceholder.MatchString(key) {
		key = ""
	}
	if first == "" && key == "" {
		return invalid
	}
	// Check the entire draft before writing anything, including an address
	// being replaced: a URL-only paste might otherwise reuse the old key.
	also, err := v.alternateURLs()
	if err != nil {
		return err
	}
	for _, field := range v.fields {
		if field.private && !field.replace {
			return invalid
		}
		also = append(also, field.text, bases[field.api])
	}
	for _, raw := range also {
		if !sameSite(raw) {
			return errors.New("快捷填写只接受同一站点的地址，请检查协议、主机和端口或另建供应商")
		}
		decoded, _ := url.PathUnescape(raw)
		if len(key) >= 4 && (strings.Contains(raw, key) || strings.Contains(decoded, key)) {
			return invalid
		}
	}
	v.rememberFill()
	if first != "" {
		v.baseAPI = first
	}
	for api, base := range bases {
		v.field(api).text = base
	}
	undo, oldName, oldKey := v.fill.undo, v.name, v.key
	if v.name == "" && host != "" {
		v.name = host
	}
	if key != "" {
		v.key = key
	}
	v.fill = providerQuickFill{undo: func() {
		undo()
		if v.name == host {
			v.name = oldName
		}
		if v.key == key {
			v.key = oldKey
		}
	}}
	return nil
}
