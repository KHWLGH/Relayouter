package connections

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"golang.org/x/net/http/httpguts"
)

// Only replacements are ever bound to a text input. A saved value stays
// in the provider snapshot until the user explicitly deletes or replaces it.
type providerValue struct {
	text            string
	replace, remove bool
}

func (v providerValue) resolve(original string) (string, error) {
	if v.remove {
		return "", nil
	}
	if original != "" && !v.replace {
		return original, nil
	}
	value := strings.TrimSpace(v.text)
	if value == "" && v.replace {
		return "", errors.New("请填写替换值，或撤销更换")
	}
	return value, nil
}

type providerParam struct {
	name  string
	saved bool
	providerValue
}

type providerBehavior struct {
	auth, socket, media               string
	streamOff, streamOnly, passErrors bool
	passUA, http1, replay, compact    bool
	searches                          bool
}

func behaviorOf(p *provider.Provider) providerBehavior {
	return providerBehavior{
		auth: p.AuthHeader, socket: p.Socket, media: p.MediaAPI,
		streamOff: p.StreamOff, streamOnly: p.StreamOnly, passErrors: p.PassErrors,
		passUA: !p.MagpieUserAgent, http1: p.HTTP1, replay: p.ReplayReasoning,
		compact: p.NativeCompaction, searches: p.Searches,
	}
}

type providerOptions struct {
	providerBehavior
	headers, body    []*providerParam
	pass, reply      string
	proxyMode        string
	proxies          []widgets.NamedValue
	proxyDigests     map[string][sha256.Size]byte
	proxy            providerValue
	credentials      providerValue
	impersonate      providerValue
	accessID, secret providerValue
	session          providerValue
}

func proxyChoice(raw string) string {
	if raw == "" || raw == "direct" || settings.IsProxyRef(raw) {
		return raw
	}
	return "custom"
}

func savedProxyDigest(proxy settings.NamedProxy, all []settings.NamedProxy) [sha256.Size]byte {
	values := append(settings.GroupMembers(proxy, all), proxy)
	data, _ := json.Marshal(values)
	return sha256.Sum256(data)
}

func newProviderOptions(p *provider.Provider) providerOptions {
	o := providerOptions{
		providerBehavior: behaviorOf(p),
		pass:             strings.Join(p.PassHeaders, ", "), reply: strings.Join(p.ReplyHeaders, ", "),
		proxyMode: proxyChoice(p.Proxy),
		proxies: []widgets.NamedValue{
			{Name: "跟随全局设置"}, {Value: "direct", Name: "直连"}, {Value: "custom", Name: "自定义地址"},
		},
	}
	proxies := settings.Ref().Proxies
	o.proxyDigests = make(map[string][sha256.Size]byte, len(proxies))
	for _, proxy := range proxies {
		label := redact.Scrub(proxy.Name)
		if strings.ContainsAny(label, "@/\\") || containsCredential(p, label) {
			label = "已保存代理"
		}
		ref := settings.ProxyRef(proxy.ID)
		o.proxies = append(o.proxies, widgets.NamedValue{Value: ref, Name: label})
		o.proxyDigests[ref] = savedProxyDigest(proxy, proxies)
	}
	for _, name := range slices.Sorted(maps.Keys(p.Headers)) {
		o.headers = append(o.headers, &providerParam{name: name, saved: true})
	}
	for _, name := range slices.Sorted(maps.Keys(p.ExtraBody)) {
		o.body = append(o.body, &providerParam{name: name, saved: true})
	}
	return o
}

func sameProviderOptions(a, b *provider.Provider) bool {
	return behaviorOf(a) == behaviorOf(b) && a.Proxy == b.Proxy &&
		a.AccessKeyID == b.AccessKeyID && a.SecretAccessKey == b.SecretAccessKey && a.SessionToken == b.SessionToken &&
		slices.Equal(a.PassHeaders, b.PassHeaders) && slices.Equal(a.ReplyHeaders, b.ReplyHeaders) &&
		maps.EqualFunc(a.ExtraBody, b.ExtraBody, func(x, y json.RawMessage) bool { return bytes.Equal(x, y) })
}

func sameSubscriptionOptions(a, b *provider.Provider) bool {
	return a.Account.Agent == b.Account.Agent && a.Proxy == b.Proxy &&
		a.Socket == b.Socket && a.NativeCompaction == b.NativeCompaction &&
		a.TakesSocket() == b.TakesSocket() && a.CarriesCompaction() == b.CarriesCompaction()
}

// Used by URL validation and the icon lookup before an unsaved value
// could be written into a public address or sent as part of a lookup.
func (v *providerEditor) privateOption(text string) bool {
	if text == "" {
		return false
	}
	o := &v.options
	contains := func(value string) bool {
		value = strings.TrimSpace(value)
		return len(value) >= 4 && strings.Contains(text, value)
	}
	for _, value := range []string{o.credentials.text, o.impersonate.text, o.accessID.text, o.secret.text, o.session.text} {
		if contains(value) {
			return true
		}
	}
	if slices.ContainsFunc(provider.SplitKeys(v.key), contains) {
		return true
	}
	for _, pair := range v.before.KeyAccessKeys {
		if contains(pair.ID) || contains(pair.Secret) {
			return true
		}
	}
	for _, raw := range []string{v.before.Proxy, o.proxy.text} {
		if !strings.Contains(raw, "@") {
			continue
		}
		if u, err := url.Parse(provider.WithScheme(raw, "http")); err == nil && u.User != nil {
			password, _ := u.User.Password()
			if contains(password) || contains(u.User.Username()) {
				return true
			}
		}
	}
	for _, row := range o.headers {
		if redact.SecretHeader(row.name) || provider.SecretHeader(row.name) {
			for _, value := range []string{row.text, v.before.Headers[row.name]} {
				_, token, _ := strings.Cut(value, " ")
				if contains(value) || contains(token) {
					return true
				}
			}
		}
	}
	for _, row := range o.body {
		if provider.SecretHeader(row.name) {
			raw := row.text
			if row.saved && !row.replace {
				raw = string(v.before.ExtraBody[row.name])
			}
			if contains(strings.Trim(raw, "\"")) {
				return true
			}
		}
	}
	return false
}

func (o *providerOptions) apply(p *provider.Provider) error {
	if err := o.applyRequest(p); err != nil {
		return err
	}
	if err := o.applyAuth(p); err != nil {
		return err
	}
	if err := o.applyNetwork(p); err != nil {
		return err
	}
	if !slices.Contains(provider.AuthChoices, o.auth) {
		return errors.New("请选择有效的 Anthropic 认证头")
	}
	if o.streamOff && o.streamOnly {
		return errors.New("请只选择一种流式传输方式")
	}
	if o.http1 && !p.HTTP1 && !p.TakesHTTP1() {
		return errors.New("当前供应商不支持强制 HTTP/1.1")
	}
	if thirdPartyAuth(*p) {
		p.AuthHeader = o.auth
	}
	p.MediaAPI = o.media
	p.StreamOff, p.StreamOnly, p.PassErrors = o.streamOff, o.streamOnly, o.passErrors
	p.MagpieUserAgent, p.HTTP1, p.ReplayReasoning = !o.passUA, o.http1, o.replay
	p.Searches = o.searches
	return nil
}

// These provider-wide settings also round-trip through Magpie's
// accountSettings. Per-account overrides belong to the live provider.
func (o *providerOptions) applyNetwork(p *provider.Provider) error {
	proxy := o.proxyMode
	if proxy == "custom" {
		was := ""
		if proxyChoice(p.Proxy) == "custom" {
			was = p.Proxy
		}
		raw, err := o.proxy.resolve(was)
		if err != nil || raw == "" || raw != was && !validKeyProxy(raw) {
			return errors.New("请填写自定义代理地址，或选择跟随全局设置")
		}
		proxy = raw
	}
	if settings.CheckProxy(proxy) != nil {
		return errors.New("请检查已保存代理，或填写 HTTP、HTTPS、SOCKS5 代理地址")
	}
	if settings.IsProxyRef(proxy) {
		if digest, ok := keyProxyDigest(proxy); !ok || digest != o.proxyDigests[proxy] {
			return core.ErrChanged
		}
	}
	if p.TakesSocket() {
		socket, ok := provider.ParseSocket(o.socket)
		if !ok {
			return errors.New("请选择有效的 Responses WebSocket 模式")
		}
		p.Socket = socket
	}
	carries := p.CarriesCompaction()
	if carries || p.Account == nil {
		if o.compact && !p.NativeCompaction && !carries {
			return errors.New("当前地址不支持 Responses 原生压缩，请检查兼容选项")
		}
		p.NativeCompaction = o.compact
	}
	p.Proxy = proxy
	return nil
}

func (o *providerOptions) applyAuth(p *provider.Provider) error {
	var err error
	if p.IsVertex() {
		vertex := p.Vertex
		vertex.Credentials, err = o.credentials.resolve(vertex.Credentials)
		if err != nil {
			return err
		}
		vertex.Impersonate, err = o.impersonate.resolve(vertex.Impersonate)
		return err
	}
	vendor := provider.AsksAccessKey(*p)
	if vendor == "" || (o.accessID == providerValue{} && o.secret == providerValue{} && o.session == providerValue{}) {
		return nil
	}
	id, err := o.accessID.resolve(p.AccessKeyID)
	if err != nil {
		return err
	}
	secret, err := o.secret.resolve(p.SecretAccessKey)
	if err != nil {
		return err
	}
	token, err := o.session.resolve(p.SessionToken)
	if err != nil {
		return err
	}
	if id != p.AccessKeyID && p.SessionToken != "" && !o.session.replace {
		token = ""
	}
	if (id == "") != (secret == "") || token != "" && id == "" {
		return errors.New("请同时填写或移除访问密钥 ID 和密钥")
	}
	if id != "" && id != p.AccessKeyID && p.SecretAccessKey != "" && !o.secret.replace {
		return errors.New("更换访问密钥 ID 时请同时更换密钥")
	}
	p.AccessKeyID, p.SecretAccessKey, p.SessionToken = id, secret, token
	return nil
}

func (o *providerOptions) applyRequest(p *provider.Provider) error {
	pass, reply := widgets.SplitList(o.pass), widgets.SplitList(o.reply)
	if provider.RequestHeadersOK(pass) != "" {
		return errors.New("请求头透传列表有误，请移除密钥、Cookie、连接头或无效名称")
	}
	if provider.ReplyHeadersOK(reply) != "" {
		return errors.New("响应头透传列表有误，请移除保留头或无效名称")
	}
	headers := make(map[string]string, len(o.headers))
	seen := make(map[string]bool, len(o.headers))
	for _, row := range o.headers {
		if row.remove {
			continue
		}
		name := strings.TrimSpace(row.name)
		if name == "" && !row.saved && row.text == "" {
			continue
		}
		key := strings.ToLower(name)
		changed := !row.saved || row.replace
		if priorChanged, found := seen[key]; found && (priorChanged || changed) {
			return errors.New("额外请求头名称重复，大小写不同也视为同名")
		}
		seen[key] = changed
		if !changed {
			headers[name] = p.Headers[name]
			continue
		}
		value := strings.TrimSpace(row.text)
		if !httpguts.ValidHeaderFieldName(name) || value == "" || !httpguts.ValidHeaderFieldValue(row.text) {
			return errors.New("请检查额外请求头的名称和值，值须为非空单行文本")
		}
		headers[name] = value
	}
	body := make(provider.ExtraBody, len(o.body))
	for _, row := range o.body {
		if row.remove {
			continue
		}
		name := strings.TrimSpace(row.name)
		if name == "" && !row.saved && row.text == "" {
			continue
		}
		if _, exists := body[name]; exists {
			return errors.New("额外请求体字段重复")
		}
		if row.saved && !row.replace {
			body[name] = p.ExtraBody[name]
		} else {
			body[name] = json.RawMessage(strings.TrimSpace(row.text))
		}
	}
	if provider.ExtraBodyOK(body) != "" {
		return errors.New("请检查额外请求体的 JSON 值、保留字段与重复名称")
	}
	p.PassHeaders, p.ReplyHeaders, p.Headers, p.ExtraBody = pass, reply, headers, body
	return nil
}
