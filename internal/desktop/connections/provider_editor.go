package connections

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Keep a comparable snapshot for the balance and provider editors.
type endpoints struct {
	chat, responses, anthropic, gemini string
	decide, decisions, models, media   string
	vertex                             string
	alternates                         endpointDigest
}

type endpointDigest [sha256.Size]byte

func addresses(p *provider.Provider) endpoints {
	e := endpoints{
		chat: p.Chat, responses: p.Responses, anthropic: p.Anthropic, gemini: p.Gemini,
		decide: p.Decide, decisions: p.Decisions, models: p.ModelsURL, media: p.MediaURL,
	}
	if p.Vertex != nil {
		e.vertex = p.Vertex.BaseURL
	}
	if len(p.Addresses) != 0 {
		data, _ := json.Marshal(p.Addresses)
		e.alternates = sha256.Sum256(data)
	}
	return e
}

// Keep private URLs out of the catalog. Encode each protocol separately so
// moving an address between protocols also invalidates a pending action.
func (e endpoints) digest() endpointDigest {
	data, _ := json.Marshal([]string{
		e.chat, e.responses, e.anthropic, e.gemini, e.decide, e.decisions, e.models, e.media, e.vertex,
	})
	return sha256.Sum256(append(data, e.alternates[:]...))
}

func editableAddress(p *provider.Provider, raw string) bool {
	if raw == "" {
		return true
	}
	if !core.PublicEndpoint(raw) || strings.ContainsAny(raw, "?#\r\n\t") {
		return false
	}
	decoded, err := url.PathUnescape(raw)
	if err != nil || containsCredential(p, decoded) || redact.Scrub(decoded) != decoded {
		return false
	}
	for _, secret := range []string{p.AccessKeyID, p.SecretAccessKey, p.SessionToken} {
		if len(secret) >= 4 && strings.Contains(decoded, secret) {
			return false
		}
	}
	for header, secret := range p.Headers {
		if (redact.SecretHeader(header) || provider.SecretHeader(header)) && len(secret) >= 4 && strings.Contains(decoded, secret) {
			return false
		}
	}
	return true
}

// Check only replacements. A private URL or a transport managed by a
// preset must survive edits to other protocols, the name or the artwork.
func (e endpoints) apply(p *provider.Provider) error {
	old := addresses(p)
	for _, change := range [][2]string{
		{old.chat, e.chat}, {old.responses, e.responses}, {old.anthropic, e.anthropic},
		{old.gemini, e.gemini}, {old.decide, e.decide}, {old.decisions, e.decisions},
		{old.models, e.models}, {old.media, e.media}, {old.vertex, e.vertex},
	} {
		if change[0] != change[1] && !editableAddress(p, change[1]) {
			return errors.New("请使用 HTTP 或 HTTPS 地址，凭据请填写在密钥栏")
		}
	}
	if p.IsRemoteMagpie() && e.chat != old.chat {
		// Magpie derives all four APIs from the same gateway address.
		if e.chat == "" {
			return errors.New("请填写远程 Magpie 地址")
		}
		e.responses, e.anthropic, e.decide = "", "", ""
	}
	p.Chat, p.Responses, p.Anthropic, p.Gemini = e.chat, e.responses, e.anthropic, e.gemini
	p.Decide, p.Decisions, p.ModelsURL, p.MediaURL = e.decide, e.decisions, e.models, e.media
	if p.IsVertex() && p.Vertex != nil {
		p.Vertex.BaseURL = e.vertex
	}
	return nil
}

type providerAddress struct {
	api, title, hint, text string
	initial                string
	target                 *string
	private, replace       bool
}

type providerEditor struct {
	target            fieldTarget
	before            *provider.Provider
	preset            *provider.PresetDef
	name, id, key     string
	probeIDs          []string // immutable selection on a protocol-detection request
	modelPanel        *providerModelPanel
	preview           connectionModelPreview
	project, location string
	workspace         string
	server            string
	icon              providerIconDraft
	urls              endpoints
	fields            []providerAddress
	initialAddresses  []string
	alternates        []*providerAlternate
	tab, baseAPI      string
	adding, listOff   bool
	unredacted        bool
	options           providerOptions
	fill              providerQuickFill
}

func newProviderEditor(p *provider.Provider) *providerEditor {
	v := &providerEditor{
		before: p, name: p.Name, id: p.ID, urls: addresses(p), listOff: p.ListOff,
		unredacted: p.Unredacted, options: newProviderOptions(p),
	}
	if p.Account != nil {
		v.name = p.DisplayName
		return v
	}
	v.preset = provider.Preset(p.Preset)
	v.icon = newProviderIcon(p)
	add := func(api, title, hint string, target *string) {
		field := providerAddress{api: api, title: title, hint: hint, target: target, private: !v.displayAddress(*target)}
		if !field.private {
			field.text, field.initial = *target, *target
		}
		v.fields = append(v.fields, field)
	}
	switch {
	case p.IsVertex():
		if p.Vertex != nil {
			v.project, v.location = p.Vertex.Project, p.Vertex.Location
		}
		add("vertex", "Vertex API 地址", "仅 API Key 可自定义，留空使用 Google", &v.urls.vertex)
	case p.IsRemoteMagpie():
		add("remote", "远程 Magpie 地址", "http://主机:端口", &v.urls.chat)
	default:
		add("chat", "OpenAI Chat", "https://…/v1", &v.urls.chat)
		add("responses", "OpenAI Responses", "https://…/v1", &v.urls.responses)
		add("anthropic", "Anthropic Messages", "https://…", &v.urls.anthropic)
		add("gemini", "Google Gemini", "https://…/v1beta", &v.urls.gemini)
		add("decide", "System One 决策 API", "https://…/v1", &v.urls.decide)
		add("decisions", "OpenAI Decisions", "https://…/v1", &v.urls.decisions)
		add("models", "模型列表地址", "完整的模型列表 URL", &v.urls.models)
		add("media", "媒体 API 地址", "图片与视频的 API 根地址", &v.urls.media)
	}
	v.baseAPI = v.initialAPI()
	if v.localServer() {
		v.server = provider.AddressOf(v.field(v.baseAPI).initial)
	}
	v.restoreWorkspace()
	v.initialAddresses = v.addressInputs()
	for _, raw := range p.Addresses {
		v.alternates = append(v.alternates, &providerAlternate{original: raw})
	}
	return v
}

func (v *providerEditor) addressURL(field providerAddress) string {
	scheme := "https"
	if field.api == "remote" || v.preset != nil && v.preset.Kind == provider.KindLocal {
		scheme = "http"
	}
	return provider.WithScheme(field.text, scheme)
}

// Keep the field targets stable for the icon picker. Each pass starts
// with the saved URLs, so undoing a replacement also undoes a failed Save.
func (v *providerEditor) draftURLs() endpoints {
	v.urls = addresses(v.before)
	for _, field := range v.fields {
		if !field.private || field.replace {
			*field.target = v.addressURL(field)
		}
	}
	if v.preset != nil && v.workspace != "" {
		v.urls.decide = strings.ReplaceAll(v.urls.decide, provider.WorkspaceID, strings.TrimSpace(v.workspace))
	}
	return v.urls
}

func (v *providerEditor) apply(p *provider.Provider) error {
	return v.applyForm(p, true)
}

func (v *providerEditor) applyForm(p *provider.Provider, saving bool) error {
	next := *p
	next.Unredacted = v.unredacted
	if p.Account != nil {
		next.DisplayName = strings.TrimSpace(v.name)
		if err := v.options.applyNetwork(&next); err != nil {
			return err
		}
		*p = next
		return nil
	}
	if saving && strings.TrimSpace(v.name) == "" {
		return errors.New("请填写显示名称")
	}
	next.Name, next.ListOff = strings.TrimSpace(v.name), v.listOff
	if next.IsVertex() {
		vertex := provider.Vertex{}
		if next.Vertex != nil {
			vertex = *next.Vertex
		}
		vertex.Project, vertex.Location = strings.TrimSpace(v.project), strings.TrimSpace(v.location)
		next.Vertex = &vertex
	}
	if v.localServer() {
		if err := v.moveServer(); err != nil {
			return err
		}
	}
	urls := v.draftURLs()
	if a := v.field("decide"); a != nil && v.preset != nil && strings.Contains(a.text, provider.WorkspaceID) && !workspaceName.MatchString(strings.TrimSpace(v.workspace)) {
		return errors.New("请填写有效的工作空间 ID")
	}
	for _, field := range v.fields {
		if field.private && !field.replace || !field.private && *field.target == field.initial {
			continue
		}
		decoded, _ := url.PathUnescape(*field.target)
		if v.privateOption(decoded) || v.privateOption(*field.target) {
			return errors.New("API 地址包含凭据，请改用密钥或请求头")
		}
	}
	if err := urls.apply(&next); err != nil {
		return err
	}
	if next.IsVertex() {
		if next.Key == "" && urls.vertex != "" {
			return errors.New("自定义 Vertex 地址需要 API Key，Google 凭据仅可用于官方地址")
		}
	} else if len(v.fields) > 1 && v.preset == nil {
		primary := v.field(v.baseAPI)
		chosen := v.adding || v.baseAPI != v.initialAPI()
		if *primary.target == "" && (chosen || primary.private || primary.initial != "") {
			return errors.New("请填写主协议地址，或将已有地址的协议选为主协议")
		}
		if chosen {
			next.BaseAPI = v.baseAPI
		}
	}
	if err := v.applyAlternates(&next); err != nil {
		return err
	}
	if err := v.options.apply(&next); err != nil {
		return err
	}
	if saving {
		if err := v.icon.apply(&next); err != nil {
			return err
		}
	}
	*p = next
	return nil
}

func (v *providerEditor) save() error {
	return v.saveContext(context.Background())
}

func (v *providerEditor) saveContext(ctx context.Context) error {
	// Key and account editors replace the same provider file. Read the
	// current provider under their lock so we preserve concurrent overrides.
	keySettingsMu.Lock()
	defer keySettingsMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	before := v.before
	plan := v.preview.plan
	var p *provider.Provider
	var err error
	if plan != nil {
		p, err = plan.base.currentModels(ctx)
	} else {
		p, err = provider.Find(before.ID)
	}
	if err != nil {
		return core.ErrChanged
	}
	if p.ID != before.ID || p.Forgot || p.Hidden || (p.Account != nil) != (before.Account != nil) ||
		p.Preset != before.Preset || p.Name != before.Name || p.DisplayName != before.DisplayName ||
		p.Icon != before.Icon || p.IconFrom != before.IconFrom || p.ListOff != before.ListOff || p.Unredacted != before.Unredacted ||
		p.BaseAPI != before.BaseAPI || addresses(p) != addresses(before) || !sameVertex(p.Vertex, before.Vertex) {
		return core.ErrChanged
	}
	if p.Account == nil && (p.Key != before.Key || !slices.Equal(p.Keys, before.Keys) ||
		!maps.Equal(p.Headers, before.Headers) || !sameProviderOptions(p, before)) {
		return core.ErrChanged
	}
	if p.Account != nil && !sameSubscriptionOptions(p, before) {
		return core.ErrChanged
	}
	next := *p
	if err := v.apply(&next); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if plan == nil {
		return providerSaveError(provider.Save(next))
	}
	if modelTargetDigest(&next) != v.preview.target || !maps.Equal(p.AccountProxies, before.AccountProxies) {
		return errors.New("连接已改变，请重新拉取模型")
	}
	err = plan.commitProvider(ctx, p, &next)
	if errors.Is(err, core.ErrChanged) {
		return core.ErrChanged
	}
	if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		return ctx.Err()
	}
	return providerSaveError(err)
}

// Magpie validation can quote a URL, an account, a file path or a server
// fingerprint. Keep errors in this sheet independent of the submitted data.
func providerSaveError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, errProviderHistory) {
		return errProviderHistory
	}
	message := err.Error()
	switch {
	case strings.Contains(message, "needs an API key"):
		return errors.New("请填写供应商的 API Key")
	case strings.Contains(message, "already added with that key"):
		return errors.New("该地址与密钥已添加，请检查已有供应商")
	case strings.Contains(message, "provider id"), strings.Contains(message, "pick another"):
		return errors.New("请使用未被占用的小写英文、数字和短横线作为供应商 ID")
	case strings.Contains(message, "workspace ID"):
		return errors.New("请在决策地址中填写工作空间 ID")
	case strings.Contains(message, "Vertex"), strings.Contains(message, "Google Cloud"), strings.Contains(message, "service account"), strings.Contains(message, "credentials file"):
		return errors.New("请检查 Vertex 项目、区域、凭据文件完整路径和服务账号")
	case strings.Contains(message, "endpoint"), strings.Contains(message, "base URL"):
		return errors.New("请检查供应商的 API 地址")
	case strings.Contains(message, "proxy"):
		return errors.New("请检查供应商和密钥使用的代理是否可用")
	}
	return errors.New("保存失败，请检查供应商设置与本机配置文件权限")
}

func sameVertex(a, b *provider.Vertex) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func (d *Manager) AddProvider() {
	d.AddProviderPreset("")
}

func (d *Manager) AddProviderPreset(id string) {
	if d.Providers.Data == nil {
		d.Host.Prepare("添加供应商", func(ctx context.Context) (*core.Sheet, error) {
			return d.newProviderSheet(provider.Presets(), id), ctx.Err()
		})
		return
	}
	d.Host.PromptSheet(d.newProviderSheet(d.Providers.Data.Presets, id))
}

func (d *Manager) newProviderSheet(presets []provider.PresetDef, initial string) *core.Sheet {
	v := newProviderEditor(&provider.Provider{})
	v.adding = true
	// The custom form has its own draft, even if its typed ID matches a preset.
	drafts := map[string]*providerEditor{"": v}
	var preset provider.PresetDef
	choices := presetOptions(presets)
	form := &core.Sheet{Title: "添加供应商", Submit: "添加供应商", Width: 580, Back: true}
	form.Dirty = func() bool {
		for _, draft := range drafts {
			if draft.dirty() {
				return true
			}
		}
		return false
	}
	form.Dismiss = func() {
		drafts = nil
		v = nil
	}
	choose := func(id string) {
		if preset.ID == id {
			return
		}
		var selected provider.PresetDef
		if id != "" {
			i := slices.IndexFunc(presets, func(p provider.PresetDef) bool { return p.ID == id })
			if i < 0 {
				return
			}
			selected = presets[i]
		}
		if drafts[id] == nil {
			next, err := provider.FromPreset(id)
			if err != nil {
				form.Issue = core.ErrorText(err)
				return
			}
			draft := newProviderEditor(&next)
			draft.adding = true
			drafts[id] = draft
		}
		v, preset, form.Issue = drafts[id], selected, ""
	}
	if initial != "" {
		choose(initial)
		if preset.ID == "" && form.Issue == "" {
			form.Issue = "此预设已不可用，请重新选择供应商"
		}
	}
	form.Body = func(c *ui.Context) {
		c = c.Key(preset.ID)
		v.tabs(c)
		if v.tab != "" {
			v.optionPage(c.Key(v.tab), form)
			return
		}
		widgets.Row(c, 42).MarginTop(4).Gap(6).Children(func() {
			presetField(c, choices, preset, choose)
			widgets.Segment(c, "自定义供应商", "自定义", preset.ID == "", func() { choose("") })
			if preset.ID == "" {
				widgets.Segment(c, "快捷填写", "快捷填写", v.fill.open, func() {
					v.fill.open = !v.fill.open
				})
			}
		})
		v.basicFields(c, form)
		d.keysLink(c, v.keysURL())
		d.newProviderModels(c, form, v)
		d.providerDetect(c, form, v)
		d.providerIconField(c, form, v)
		v.maskingField(c)
	}
	var notice string
	form.Apply = func(ctx context.Context) (string, error) {
		id, message, err := v.addProvider(ctx)
		notice = message
		return id, err
	}
	form.Success = func(id string) {
		d.selectAccount(id, "")
		d.Tell(notice)
	}
	return form
}

func (d *Manager) editAddresses(id string) {
	d.OpenProviderSettings(id, "")
}

func (d *Manager) OpenProviderSettings(id, tab string) {
	d.OpenProviderField(id, tab, "")
}

func editorProviderInfo(p *provider.Provider) ProviderInfo {
	return ProviderInfo{ID: p.ID, Name: p.Shown(), Host: p.Host(), Icon: p.Icon, Keys: p.KeyList(),
		off: p.Off, addressDigest: addresses(p).digest(), privateHost: containsCredential(p, p.Host())}
}

func (d *Manager) OpenProviderField(id, tab, field string) {
	d.Host.Prepare("编辑配置", func(ctx context.Context) (*core.Sheet, error) {
		p, err := provider.Find(id)
		if err != nil || p.ID != id || p.Hidden || p.Forgot {
			return nil, core.ErrChanged
		}
		v := newProviderEditor(p)
		v.tab = tab
		v.target = fieldTarget{name: field}
		current := editorProviderInfo(p)
		form := &core.Sheet{Title: "编辑供应商", Width: 580, Back: true, Dirty: v.dirty}
		form.Apply = func(ctx context.Context) (string, error) { return "", v.saveContext(ctx) }
		form.Body = func(c *ui.Context) {
			if p.Account != nil {
				v.subscriptionFields(c)
				return
			}
			v.tabs(c)
			if v.tab != "" {
				v.optionPage(c.Key(v.tab), form)
				return
			}
			v.basicFields(c, form)
			if len(current.Keys) == 1 {
				// Rotation also migrates key-scoped settings and gateway access.
				// Use the same management action as the key list.
				k := current.Keys[0]
				widgets.SheetLink(c, "替换密钥", k.Masked, func() { d.replaceKey(current, k) }).Disabled(form.Working || v.dirty())
			}
			d.keysLink(c, v.keysURL())
			v.preview.row(c, d, form, v)
			d.providerDetect(c, form, v)
			d.providerIconField(c, form, v)
			v.maskingField(c)
			widgets.Rule(c)
			widgets.SheetLink(c, "删除供应商", p.Shown(), func() { d.confirmProviderDelete(current) })
		}
		return form, ctx.Err()
	})
}
