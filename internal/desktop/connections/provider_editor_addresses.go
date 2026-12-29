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
	for _, api := range []string{v.before.BaseAPI, "chat", "anthropic", "responses", "gemini", "decide"} {
		if primaryURL(urls, api) != "" {
			return api
		}
	}
	return "chat"
}

func (a *providerAddress) input(c *ui.Context, v *providerEditor, form *core.Sheet) {
	c = c.Key(a.api)
	if a.api == "decide" && v.preset != nil && strings.Contains(a.text, provider.WorkspaceID) {
		providerField(c, "工作空间 ID", "密钥所属的百炼工作空间", &v.workspace).Password()
		return
	}
	if !a.private && v.preset == nil && a.api == v.baseAPI {
		widgets.Row(c, 42).Gap(8).Children(func() {
			widgets.Label(c, "API 地址", 13, widgets.Body).Width(64)
			in := widgets.Flex(providerInput(c, a.title, a.hint, &a.text))
			if v.adding {
				in.OnPaste(func(text string) bool { return v.pasteSetup(form, text) })
			}
			a.maskInput(in, v)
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
			}).Height(25).Label(verb + a.title)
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
	in := providerInput(c, a.title, hint, &a.text).Label("输入" + a.title).FillWidth()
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
		widgets.Row(c, 40).Gap(6).Children(func() {
			widgets.Flex(widgets.Label(c, "主协议", 13, widgets.Body))
			widgets.ChoiceBar(c, "主协议", v.baseAPI, providerAPIs, false, v.chooseAPI)
		})
	}
	if v.preset != nil && len(v.preset.Regions) > 0 {
		v.regionField(c, form)
	}
	v.field(v.baseAPI).input(c, v, form)
	if v.preset != nil && v.preset.Kind == provider.KindLocal {
		widgets.Button(c, "同步主机和端口到其他协议", false, func() {
			form.Issue = core.ErrorText(v.moveServer())
		}).MarginTop(6)
	}
	v.undoField(c, form)
}

func (v *providerEditor) moreAddresses(c *ui.Context, form *core.Sheet) {
	if len(v.fields) > 1 {
		if v.preset == nil && v.baseAPI != "decide" {
			widgets.Row(c, 42).Gap(6).Children(func() {
				widgets.Flex(widgets.Label(c, "仅补齐空白的对话协议地址", 13, widgets.Body))
				widgets.Button(c, "从主地址补齐", false, func() {
					form.Issue = core.ErrorText(v.completeAPIs())
				})
			})
		}
		v.undoField(c, form)
		var extra []*providerAddress
		for i := range v.fields {
			if v.fields[i].api != v.baseAPI {
				extra = append(extra, &v.fields[i])
			}
		}
		for pair := range slices.Chunk(extra, 2) {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				for _, field := range pair {
					widgets.Flex(ui.Column(c)).Children(func() { field.input(c, v, form) })
				}
			})
		}
		providerChoice(c, "图片与视频格式", v.options.media, []widgets.NamedValue{
			{Name: "自动"}, {Value: provider.MediaOpenAI, Name: "OpenAI"}, {Value: provider.MediaArk, Name: "火山方舟"},
		}, func(s string) { v.options.media = s })
	}
	if !v.before.DecideOnly() {
		widgets.SwitchRow(c, "停用模型列表拉取", v.listOff, false, func(off bool) { v.listOff = off })
	}
	if v.adding {
		widgets.Area(c, "模型 ID   /   每行一个，留空使用默认列表", &v.modelIDs, 82)
	}
	if !v.adding {
		providerHint(c, "更改地址后，原有密钥和请求头将用于新地址。")
	}
}

func (v *providerEditor) regionField(c *ui.Context, form *core.Sheet) {
	urls := v.draftURLs()
	var choices []widgets.NamedValue
	current := ""
	for _, r := range v.preset.Regions {
		choices = append(choices, widgets.NamedValue{Value: r.ID, Name: r.Name})
		if urls.chat == r.Chat && urls.anthropic == r.Anthropic && urls.responses == r.Responses &&
			(r.Decide == "" || urls.decide == r.Decide || v.field("decide").text == r.Decide) {
			current = r.ID
		}
	}
	widgets.Row(c, 38).MarginTop(5).Gap(10).Children(func() {
		widgets.Label(c, "地区与套餐", 13, widgets.Body)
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

func (v *providerEditor) moveServer() error {
	urls := v.draftURLs()
	addr := primaryURL(urls, v.baseAPI)
	// The address may be a bare host:port. Keep each preset API's path.
	p := *v.before
	if addr == "" || !v.displayAddress(addr) || p.AtAddress(addr) != nil {
		return errors.New("请填写本地服务器的 HTTP 或 HTTPS 地址")
	}
	return v.replaceEndpoints(addresses(&p))
}

// Region and local-server changes only affect these four preset URLs.
// Never copy a protected endpoint into an ordinary editable text field.
func (v *providerEditor) replaceEndpoints(next endpoints) error {
	apis := []string{"chat", "responses", "anthropic", "decide"}
	for _, api := range apis {
		if v.field(api).private || !v.displayAddress(primaryURL(next, api)) {
			return errors.New("含专用地址，请逐项更换协议地址")
		}
	}
	v.rememberFill()
	for _, api := range apis {
		v.field(api).text = primaryURL(next, api)
	}
	if v.field(v.baseAPI).text == "" {
		for _, api := range apis {
			if v.field(api).text != "" {
				v.baseAPI = api
				break
			}
		}
	}
	return nil
}
