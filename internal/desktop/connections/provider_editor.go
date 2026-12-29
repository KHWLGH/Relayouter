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
	return e
}

// Keep private URLs out of the catalog. Encode each protocol separately so
// moving an address between protocols also invalidates a pending action.
func (e endpoints) digest() endpointDigest {
	data, _ := json.Marshal([]string{
		e.chat, e.responses, e.anthropic, e.gemini, e.decide, e.decisions, e.models, e.media, e.vertex,
	})
	return sha256.Sum256(data)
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
	for header, secret := range p.Headers {
		if redact.SecretHeader(header) && len(secret) >= 4 && strings.Contains(decoded, secret) {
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
	title, hint, text string
	target            *string
	private, replace  bool
}

func (a *providerAddress) field(c *ui.Context) {
	if !a.private {
		widgets.Input(c, a.title, a.hint, &a.text)
		return
	}
	widgets.Row(c, 36).MarginTop(6).Children(func() {
		widgets.Flex(widgets.Label(c, a.title, 14, widgets.Body))
		verb := "更换"
		if a.replace {
			verb = "撤销"
		}
		widgets.Button(c.Key(a.title), verb, false, func() {
			a.replace = !a.replace
			a.text = ""
		})
	})
	if a.replace {
		ui.TextInput(c.Key(a.title), &a.text).Label(a.title).Placeholder("新地址，留空移除").Height(38).FillWidth().
			PaddingX(10).Border(1, widgets.Line).Background(widgets.Soft).Radius(4)
	} else {
		widgets.Row(c, 38).PaddingX(10).Background(widgets.Soft).Radius(4).Children(func() {
			widgets.Label(c, "已保留专用地址", 13, widgets.Body)
		})
	}
}

type providerEditor struct {
	before            *provider.Provider
	name, id, key     string
	modelIDs          string
	project, location string
	icon              providerIconDraft
	urls              endpoints
	fields            []providerAddress
	primary           int
	expanded, listOff bool
}

func newProviderEditor(p *provider.Provider) *providerEditor {
	v := &providerEditor{
		before: p, name: p.Name, id: p.ID, urls: addresses(p), listOff: p.ListOff,
	}
	if p.Account != nil {
		v.name = p.DisplayName
		return v
	}
	v.icon = newProviderIcon(p)
	add := func(title, hint string, target *string) {
		field := providerAddress{title: title, hint: hint, target: target, private: !editableAddress(p, *target)}
		if !field.private {
			field.text = *target
		}
		v.fields = append(v.fields, field)
	}
	switch {
	case p.IsVertex():
		if p.Vertex != nil {
			v.project, v.location = p.Vertex.Project, p.Vertex.Location
		}
		add("Vertex API 地址", "仅 API Key 可自定义，留空使用 Google", &v.urls.vertex)
	case p.IsRemoteMagpie():
		add("远程 Magpie 地址", "http://主机:端口", &v.urls.chat)
	default:
		add("OpenAI Chat", "https://…/v1", &v.urls.chat)
		add("OpenAI Responses", "https://…/v1", &v.urls.responses)
		add("Anthropic Messages", "https://…", &v.urls.anthropic)
		add("Google Gemini", "https://…/v1beta", &v.urls.gemini)
		v.primary = len(v.fields)
		add("决策 API · System One", "https://…/v1", &v.urls.decide)
		add("OpenAI Decisions", "https://…/v1", &v.urls.decisions)
		add("模型列表地址", "完整的模型列表 URL", &v.urls.models)
		add("媒体 API 地址", "图片与视频的 API 根地址", &v.urls.media)
		v.expanded = p.Decide != "" || p.Decisions != "" || p.ModelsURL != "" || p.MediaURL != ""
	}
	if v.primary == 0 {
		v.primary = len(v.fields)
	}
	return v
}

func (v *providerEditor) endpointRows(c *ui.Context, fields []providerAddress) {
	for start := 0; start < len(fields); start += 2 {
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			for i := start; i < min(start+2, len(fields)); i++ {
				widgets.Flex(ui.Column(c)).Children(func() { fields[i].field(c) })
			}
		})
	}
}

func (v *providerEditor) addressFields(c *ui.Context) {
	if v.before.IsVertex() {
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "Google Cloud 项目 ID", "项目 ID 或使用 API Key", &v.project) })
			widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "区域", "global", &v.location) })
		})
	}
	v.endpointRows(c, v.fields[:v.primary])
	if v.primary < len(v.fields) {
		label := "更多地址"
		if v.expanded {
			label = "收起更多地址"
		}
		widgets.Row(c, 38).Gap(8).MarginTop(6).Children(func() {
			widgets.Button(c, label, false, func() { v.expanded = !v.expanded })
			widgets.Flex(widgets.Label(c, "决策、模型列表与媒体 API", 13, widgets.Body))
		})
		if v.expanded {
			v.endpointRows(c, v.fields[v.primary:])
		}
	}
	if !v.before.DecideOnly() {
		widgets.Checked(c, "停用模型列表拉取，仅使用手动填写的模型", &v.listOff)
	}
}

func (v *providerEditor) apply(p *provider.Provider) error {
	if p.Account != nil {
		p.DisplayName = strings.TrimSpace(v.name)
		return nil
	}
	if strings.TrimSpace(v.name) == "" {
		return errors.New("请填写显示名称")
	}
	v.urls = addresses(p)
	for _, field := range v.fields {
		if !field.private || field.replace {
			*field.target = strings.TrimSpace(field.text)
		}
	}
	if p.IsVertex() {
		vertex := provider.Vertex{}
		if p.Vertex != nil {
			vertex = *p.Vertex
		}
		vertex.Project, vertex.Location = strings.TrimSpace(v.project), strings.TrimSpace(v.location)
		p.Vertex = &vertex
	}
	if err := v.urls.apply(p); err != nil {
		return err
	}
	p.Name, p.ListOff = strings.TrimSpace(v.name), v.listOff
	return v.icon.apply(p)
}

func (v *providerEditor) save() error {
	before := v.before
	p, err := provider.Find(before.ID)
	if err != nil {
		return err
	}
	if p.ID != before.ID || p.Forgot || p.Hidden || (p.Account != nil) != (before.Account != nil) ||
		p.Preset != before.Preset || p.Name != before.Name || p.DisplayName != before.DisplayName ||
		p.Icon != before.Icon || p.IconFrom != before.IconFrom || p.ListOff != before.ListOff ||
		addresses(p) != addresses(before) || !sameVertex(p.Vertex, before.Vertex) {
		return core.ErrChanged
	}
	if p.Account == nil && (p.Key != before.Key || !slices.Equal(p.Keys, before.Keys) || !maps.Equal(p.Headers, before.Headers)) {
		return core.ErrChanged
	}
	if err := v.apply(p); err != nil {
		return err
	}
	return provider.Save(*p)
}

func sameVertex(a, b *provider.Vertex) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func (d *Manager) AddProvider() {
	if d.Providers.Data == nil {
		d.Host.Prepare("添加供应商", func(ctx context.Context) (*core.Sheet, error) {
			return d.providerSheet(provider.Presets()), ctx.Err()
		})
		return
	}
	d.Host.PromptSheet(d.providerSheet(d.Providers.Data.Presets))
}

func (d *Manager) providerSheet(presets []provider.PresetDef) *core.Sheet {
	v := newProviderEditor(&provider.Provider{})
	var preset provider.PresetDef
	choices := []widgets.NamedValue{{Name: "自定义供应商"}}
	for _, p := range presets {
		choices = append(choices, widgets.NamedValue{Value: p.ID, Name: p.Name + "   /   " + p.ID})
	}
	form := &core.Sheet{Title: "添加供应商", Submit: "添加供应商", Width: 580}
	choose := func(id string) {
		if preset.ID == id {
			return
		}
		var next provider.Provider
		var selected provider.PresetDef
		if id != "" {
			i := slices.IndexFunc(presets, func(p provider.PresetDef) bool { return p.ID == id })
			if i < 0 {
				return
			}
			selected = presets[i]
			var err error
			next, err = provider.FromPreset(id)
			if err != nil {
				form.Issue = core.ErrorText(err)
				return
			}
		}
		// Keep keys, typed URLs and uploaded pictures scoped to their preset.
		v, preset, form.Issue = newProviderEditor(&next), selected, ""
	}
	form.Body = func(c *ui.Context) {
		widgets.Row(c, 34).Gap(6).Children(func() {
			title := widgets.Fallback(preset.Name, "搜索供应商预设")
			widgets.Flex(widgets.PickValue(c, "供应商预设", "03-Providers", title, preset.ID, choices, choose))
			widgets.Segment(c, "自定义供应商", "自定义", preset.ID == "", func() { choose("") })
		})
		c = c.Key(preset.ID)
		d.providerIconField(c, form, v.id, &v.icon)
		widgets.Rule(c)
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "显示名称", "供应商名称", &v.name) })
			widgets.Flex(ui.Column(c)).Children(func() { widgets.Input(c, "供应商 ID", "留空自动生成", &v.id) })
		})
		hint := "输入密钥，本机或内网服务可留空"
		if preset.NoKey || v.before.IsVertex() {
			hint = "可选"
		}
		widgets.Input(c, "API Key", widgets.Fallback(preset.KeyHint, hint), &v.key).Password()
		v.addressFields(c)
		widgets.Area(c, "模型 ID   /   每行一个，留空使用默认列表", &v.modelIDs, 92)
	}
	form.Apply = func(context.Context) (string, error) {
		p := *v.before
		p.ID, p.Key, p.Models = strings.TrimSpace(v.id), strings.TrimSpace(v.key), widgets.SplitList(v.modelIDs)
		if err := v.apply(&p); err != nil {
			return "", err
		}
		return provider.Add(p)
	}
	form.Success = func(id string) {
		d.selectAccount(id, "")
		d.Tell("已添加供应商")
	}
	return form
}

func (d *Manager) editAddresses(id string) {
	d.Host.Prepare("编辑配置", func(ctx context.Context) (*core.Sheet, error) {
		p, err := provider.Find(id)
		if err != nil {
			return nil, err
		}
		if p.ID != id || p.Hidden || p.Forgot {
			return nil, core.ErrChanged
		}
		v := newProviderEditor(p)
		form := &core.Sheet{Title: "编辑供应商", Width: 580}
		form.Body = func(c *ui.Context) {
			if p.Account != nil {
				widgets.KeyValue(c, "订阅供应商", p.Name)
				widgets.Input(c, "显示名称", "留空恢复默认名称", &v.name)
			} else {
				d.providerIconField(c, form, id, &v.icon)
				widgets.Rule(c)
				widgets.Input(c, "显示名称", "供应商名称", &v.name)
				v.addressFields(c)
				widgets.Paragraph(c, "更改 API 地址后，原有密钥将用于新地址。")
			}
			widgets.KeyValue(c, "供应商 ID", id)
			if p.Account == nil {
				current := ProviderInfo{ID: id, Name: p.Shown(), Host: p.Host(), Icon: p.Icon, Keys: p.KeyList()}
				widgets.LinkRow(c, "删除供应商", p.Shown(), func() { d.confirmProviderDelete(current) })
			}
		}
		form.Apply = func(context.Context) (string, error) { return "", v.save() }
		return form, ctx.Err()
	})
}
