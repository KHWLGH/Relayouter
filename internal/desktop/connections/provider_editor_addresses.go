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

var providerAPIs = []widgets.NamedValue{
	{Value: "chat", Name: "Chat"}, {Value: "responses", Name: "Responses"},
	{Value: "anthropic", Name: "Anthropic"}, {Value: "gemini", Name: "Gemini"},
	{Value: "decide", Name: "System One"},
}

var workspaceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,62}$`)

func (v *providerEditor) displayAddress(raw string) bool {
	if raw == "" {
		return true
	}
	if v.preset != nil {
		raw = strings.ReplaceAll(raw, provider.WorkspaceID, "workspace")
	}
	decoded, err := url.PathUnescape(raw)
	return err == nil && editableAddress(v.before, raw) && !v.privateOption(decoded)
}

func (v *providerEditor) field(api string) *providerAddress {
	for i := range v.fields {
		if v.fields[i].api == api {
			return &v.fields[i]
		}
	}
	return nil
}

func (v *providerEditor) initialAPI() string {
	if len(v.fields) == 1 {
		return v.fields[0].api
	}
	urls := addresses(v.before)
	for _, api := range []string{v.before.BaseAPI, "chat", "responses", "anthropic", "gemini", "decide"} {
		if primaryURL(urls, api) != "" {
			return api
		}
	}
	return "chat"
}

func (a *providerAddress) input(c *ui.Context, v *providerEditor, form *core.Sheet, primary bool) {
	c = c.Key(a.api)
	if a.api == "decide" && v.preset != nil && strings.Contains(a.text, provider.WorkspaceID) {
		providerField(c, "工作空间 ID", "密钥所属的百炼工作空间", &v.workspace).Password()
		return
	}
	if !a.private && a.api != "remote" && a.api != "vertex" {
		widgets.Row(c, 42).Gap(8).Children(func() {
			if primary {
				label := widgets.Label(c, "API 地址", 13, widgets.Body).Width(64)
				if v.preset != nil {
					widgets.Tip(c, label, a.title)
				}
			} else {
				widgets.Label(c, a.title, 13, widgets.Body).Width(146)
			}
			in := widgets.Flex(providerInput(c, a.title, a.hint, &a.text))
			if !primary || v.preset != nil {
				in.Label(i18n.F("输入%s", i18n.T(a.title)))
			} else if v.adding {
				in.OnPaste(func(text string) bool { return v.pasteSetup(form, text) })
			}
			a.maskInput(in, v)
			if primary && v.preset == nil {
				v.undoField(c, form)
			}
		})
		return
	}
	widgets.Row(c, 29).MarginTop(4).Children(func() {
		widgets.Flex(widgets.Label(c, a.title, 13, widgets.Body))
		if a.private {
			verb := "更换"
			if a.replace {
				verb = "撤销"
			}
			widgets.Button(c, verb, false, func() {
				a.replace = !a.replace
				a.text = ""
			}).Height(25).Label(i18n.T(verb + a.title))
		}
	})
	if a.private && !a.replace {
		widgets.Row(c, 34).PaddingX(9).Background(widgets.Soft).Radius(5).Children(func() {
			widgets.Label(c, "已保留专用地址", 13, widgets.Body)
		})
		return
	}
	hint := a.hint
	if a.private {
		hint = "新地址，留空移除"
	}
	in := providerInput(c, a.title, hint, &a.text).Label(i18n.F("输入%s", i18n.T(a.title))).FillWidth()
	a.maskInput(in, v)
}

func (a *providerAddress) maskInput(in ui.Element, v *providerEditor) {
	if strings.ContainsAny(a.text, "@?#") || v.privateOption(a.text) || containsCredential(v.before, a.text) {
		in.Password()
	}
}

// A typed, unsaved base can follow the protocol picker. A saved endpoint
// or a second protocol with its own address never moves with it.
func (v *providerEditor) chooseAPI(api string) {
	from, to := v.field(v.baseAPI), v.field(api)
	if to == nil || from == to {
		return
	}
	raw := provider.WithScheme(from.text, "https")
	if !to.private && !from.private && to.text == "" && raw != "" && raw != from.initial && v.displayAddress(raw) {
		v.rememberFill()
		to.text = providerBase(raw, api)
		from.text = from.initial
	}
	v.baseAPI = api
}

func primaryURL(e endpoints, api string) string {
	switch api {
	case "chat":
		return e.chat
	case "responses":
		return e.responses
	case "anthropic":
		return e.anthropic
	case "gemini":
		return e.gemini
	case "decide":
		return e.decide
	}
	return ""
}

func (v *providerEditor) mainAddress(c *ui.Context, form *core.Sheet) {
	if v.before.IsVertex() {
		ui.Row(c).FillWidth().Gap(10).Children(func() {
			widgets.Flex(ui.Column(c)).Children(func() { providerField(c, "Google Cloud 项目 ID", "使用 API Key 时可选", &v.project) })
			widgets.Flex(ui.Column(c)).Children(func() { providerField(c, "区域", "global", &v.location) })
		})
	}
	if len(v.fields) > 1 && v.preset == nil {
		widgets.Row(c, 40).Gap(8).Children(func() {
			widgets.Label(c, "主协议", 13, widgets.Body).Width(64)
			widgets.ChoiceBar(c, "主协议", v.baseAPI, providerAPIs, false, v.chooseAPI).PaddingX(0)
		})
	}
	if v.preset != nil && len(v.preset.Regions) > 0 {
		v.regionField(c, form)
	}
	if v.localServer() {
		initial := provider.AddressOf(primaryURL(addresses(v.before), v.baseAPI))
		widgets.Row(c, 42).Gap(6).Children(func() {
			widgets.Label(c, "服务器地址", 13, widgets.Body).Width(66)
			in := widgets.Flex(providerInput(c, "输入服务器地址", initial, &v.server))
			in.OnChange(func() { form.Issue = core.ErrorText(v.moveServer()) })
			if strings.ContainsAny(v.server, "@?#") || v.privateOption(v.server) || containsCredential(v.before, v.server) {
				in.Password()
			}
			if v.server != initial {
				widgets.Button(c, "还原", false, func() {
					v.server = initial
					form.Issue = core.ErrorText(v.moveServer())
				}).Label(i18n.T("还原服务器地址"))
			}
		})
		providerHint(c, "只需填写主机和端口。各协议沿用原路径，可在更多地址中单独调整。")
	} else {
		main := v.field(v.baseAPI)
		main.input(c, v, form, true)
		if v.preset != nil || main.private {
			v.undoField(c, form)
		}
	}
}

func (v *providerEditor) moreAddresses(c *ui.Context, form *core.Sheet) {
	if len(v.fields) > 1 {
		if v.preset == nil && v.baseAPI != "decide" {
			widgets.Row(c, 42).Gap(6).Children(func() {
				widgets.Flex(widgets.Label(c, "仅补齐空白的对话协议地址", 13, widgets.Body))
				widgets.Button(c, "从主地址补齐", false, func() {
					form.Issue = core.ErrorText(v.completeAPIs())
				})
				v.undoField(c, form)
			})
		} else {
			v.undoField(c, form)
		}
		for i := range v.fields {
			if v.fields[i].api != v.baseAPI || v.localServer() {
				v.fields[i].input(c, v, form, false)
			}
		}
		providerChoice(c, "图片与视频格式", v.options.media, []widgets.NamedValue{
			{Name: "自动"}, {Value: provider.MediaOpenAI, Name: "OpenAI"}, {Value: provider.MediaArk, Name: "火山方舟"},
		}, func(s string) { v.options.media = s })
	}
	if v.before.TakesAddresses() || v.adding && v.preset == nil {
		v.alternateFields(c, form)
	}
	if !v.before.DecideOnly() {
		widgets.SheetSwitch(c, "停用模型列表拉取", v.listOff, false, func(off bool) { v.listOff = off })
		widgets.Rule(c)
	}
	if v.adding {
		widgets.Area(c, "模型 ID   /   每行一个，留空使用默认列表", &v.modelIDs, 82)
	}
	if !v.adding {
		providerHint(c, "更改地址后，原有密钥和请求头将用于新地址。")
	}
}

// Unpack the concrete hostname only for an exact preset template. A custom
// endpoint must stay editable as an endpoint, even when it has a similar host.
func (v *providerEditor) restoreWorkspace() {
	if v.preset == nil {
		return
	}
	a := v.field("decide")
	if a == nil || a.private || a.text == "" {
		return
	}
	base := provider.DecideBase(a.text)
	for _, r := range v.preset.Regions {
		if base == r.Decide {
			return
		}
	}
	for _, r := range v.preset.Regions {
		prefix, suffix, ok := strings.Cut(r.Decide, provider.WorkspaceID)
		if !ok {
			continue
		}
		id, ok := strings.CutPrefix(base, prefix)
		if !ok {
			continue
		}
		if id, ok = strings.CutSuffix(id, suffix); ok && workspaceName.MatchString(id) {
			v.workspace, a.text = id, r.Decide
			return
		}
	}
}

func (v *providerEditor) region() *provider.Region {
	urls := v.draftURLs()
	decide := provider.DecideBase(urls.decide)
	for i, r := range v.preset.Regions {
		if urls.chat == r.Chat && urls.anthropic == r.Anthropic && urls.responses == r.Responses &&
			(r.Decide == "" || decide == r.Decide || v.field("decide").text == r.Decide) {
			return &v.preset.Regions[i]
		}
	}
	return nil
}

func (v *providerEditor) keysURL() string {
	if v.preset == nil {
		return ""
	}
	if len(v.preset.Regions) > 0 {
		if r := v.region(); r != nil && r.KeysURL != "" {
			return r.KeysURL
		}
	}
	return v.preset.KeysURL
}

func (v *providerEditor) regionField(c *ui.Context, form *core.Sheet) {
	var choices []widgets.NamedValue
	current := ""
	if r := v.region(); r != nil {
		current = r.ID
	}
	for _, r := range v.preset.Regions {
		choices = append(choices, widgets.NamedValue{Value: r.ID, Name: r.Name})
	}
	widgets.Row(c, 38).MarginTop(5).Gap(6).Children(func() {
		widgets.Label(c, "地区与套餐", 13, widgets.Body).Width(66)
		title := widgets.Fallback(widgets.NameOf(choices, current), "自定义地址")
		widgets.Flex(widgets.PickValue(c, "地区与套餐", "switch", title, current, choices, func(id string) {
			for _, region := range v.preset.Regions {
				if region.ID == id {
					form.Issue = core.ErrorText(v.replaceEndpoints(endpoints{
						chat: region.Chat, responses: region.Responses, anthropic: region.Anthropic,
						decide: widgets.Fallback(region.Decide, v.preset.Decide),
					}))
					return
				}
			}
		}))
	})
}

func (v *providerEditor) localServer() bool {
	return v.preset != nil && v.preset.Kind == provider.KindLocal && slices.Contains(serverAPIs, v.baseAPI) && !v.field(v.baseAPI).private
}

// Always project from the saved URLs, so restoring the original server
// restores even a mix of origins. Only move fields that still follow it.
func (v *providerEditor) moveServer() error {
	main := v.field(v.baseAPI)
	addr := provider.WithScheme(v.server, "http")
	// The main API can also be edited directly on the other addresses tab.
	// A different host there moves the server, while a path is its own edit.
	typed := provider.WithScheme(main.text, "http")
	at := provider.AddressOf(typed)
	edited := main.text != main.initial && typed != ""
	direct := edited && (at != provider.AddressOf(main.initial) || strings.TrimRight(typed, "/") == at)
	if direct {
		addr = typed
	}
	if !v.displayAddress(addr) || edited && !v.displayAddress(typed) {
		return errors.New("请填写不含凭据或查询参数的 HTTP 或 HTTPS 服务器地址")
	}
	p := *v.before
	origin := provider.AddressOf(primaryURL(addresses(&p), v.baseAPI))
	if addr != "" && provider.AddressOf(addr) != origin {
		if p.AtAddress(addr) != nil {
			return errors.New("请填写本地服务器的 HTTP 或 HTTPS 地址及有效端口")
		}
		for _, api := range serverAPIs {
			if f := v.field(api); f.private && !f.replace {
				return errors.New("含专用地址，请先在更多地址中更换或移除")
			}
		}
	}
	moved := addresses(&p)
	for _, api := range serverAPIs {
		f := v.field(api)
		if !f.private && (f.text == f.initial || edited && f == main) {
			f.text = primaryURL(moved, api)
			f.initial = f.text
		}
	}
	// Keep an explicit path separate from the preset's reset value so it
	// follows later server edits, including a retry after failed validation.
	if path := strings.TrimPrefix(typed, at); edited && strings.Trim(path, "/") != "" {
		main.text = provider.AddressOf(main.initial) + path
	}
	if direct {
		v.server = provider.AddressOf(main.initial)
	}
	return nil
}

var serverAPIs = []string{"chat", "responses", "anthropic", "decide"}

// Never copy a protected endpoint into an ordinary editable text field.
func (v *providerEditor) replaceEndpoints(next endpoints) error {
	for _, api := range serverAPIs {
		if v.field(api).private || !v.displayAddress(primaryURL(next, api)) {
			return errors.New("含专用地址，请逐项更换协议地址")
		}
	}
	v.rememberFill()
	for _, api := range serverAPIs {
		v.field(api).text = primaryURL(next, api)
	}
	if v.field(v.baseAPI).text == "" {
		for _, api := range serverAPIs {
			if v.field(api).text != "" {
				v.baseAPI = api
				break
			}
		}
	}
	return nil
}
