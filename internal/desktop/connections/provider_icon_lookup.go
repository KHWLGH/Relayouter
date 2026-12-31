package connections

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/netguard"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

var (
	errIconBase    = errors.New("请先填写可公开访问的 API 地址")
	errIconAddress = errors.New("请输入公网域名或 HTTPS 地址，去掉凭据、查询参数和片段")
	errIconLookup  = errors.New("未能提取图标，请重试或换用图片地址")
	errIconChanged = errors.New("名称或地址已更改，请重新提取图标")
)

// Only this input crosses the worker boundary. Never pass the provider, its
// headers or an API path into either of Magpie's guarded icon fetchers.
type providerIconSource struct {
	base, address, name string
}

type providerIconFetch func(context.Context, providerIconSource) (icon, failed string, err error)

func fetchProviderIcon(ctx context.Context, src providerIconSource) (string, string, error) {
	if src.address != "" {
		return provider.IconFromURL(ctx, src.address, src.name, "")
	}
	icon, err := provider.FaviconFor(ctx, src.base, src.name)
	return icon, "", err
}

func (e *providerEditor) iconSecret(text string) bool {
	if text == "" {
		return false
	}
	p := e.before
	if containsCredential(p, text) || e.privateOption(text) || redact.Scrub(text) != text {
		return true
	}
	contains := func(secret string) bool {
		return len(secret) >= 4 && strings.Contains(text, secret)
	}
	if contains(p.AccessKeyID) || contains(p.SecretAccessKey) || contains(p.SessionToken) {
		return true
	}
	for _, pair := range p.KeyAccessKeys {
		if contains(pair.ID) || contains(pair.Secret) {
			return true
		}
	}
	for header, value := range p.Headers {
		if (redact.SecretHeader(header) || provider.SecretHeader(header)) && contains(value) {
			return true
		}
	}
	return false
}

func (e *providerEditor) privateIconAddress(raw string) bool {
	decoded, err := url.PathUnescape(raw)
	return err != nil || strings.ContainsAny(decoded, "%\t\r\n\\@?#") || e.iconSecret(decoded)
}

// Reject private inputs before they can become a request or IconFrom. DNS
// resolution and every redirect remain subject to Magpie's guarded client.
func (e *providerEditor) iconURL(raw string, api bool) *url.URL {
	if raw == "" || len(raw) > 4096 || strings.Contains(raw, " ") || e.privateIconAddress(raw) {
		return nil
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Scheme != "https" && !(api && u.Scheme == "http") {
		return nil
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if ip, err := netip.ParseAddr(host); err == nil {
		if !netguard.Public(ip) {
			return nil
		}
	} else if provider.SiteOf(host) == "" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".lan") || strings.HasSuffix(host, ".home.arpa") {
		return nil
	}
	return u
}

func (e *providerEditor) validIconURL(raw string) bool {
	return e.iconURL(raw, false) != nil
}

func (e *providerEditor) iconEndpoint() string {
	if field := e.field(e.baseAPI); field != nil {
		if field.private && !field.replace {
			return ""
		}
		if raw := strings.TrimSpace(field.text); raw != "" {
			if field.api == "remote" {
				return provider.WithScheme(raw, "http")
			}
			return raw
		}
	}
	for _, api := range providerAPIs {
		field := e.field(api.Value)
		if field != nil && (!field.private || field.replace) && strings.TrimSpace(field.text) != "" {
			return strings.TrimSpace(field.text)
		}
	}
	return ""
}

// A change to just the API path also invalidates a pending lookup, even
// though the lookup itself only needs the origin.
type providerIconTarget struct {
	source   providerIconSource
	endpoint [sha256.Size]byte
}

func (e *providerEditor) iconTarget(address string) (providerIconTarget, error) {
	var t providerIconTarget
	name := strings.TrimSpace(e.name)
	if !e.iconSecret(name) {
		t.source.name = name
	}
	if address != "" {
		if !e.validIconURL(address) {
			return t, errIconAddress
		}
		t.source.address = address
		return t, nil
	}
	raw := e.iconEndpoint()
	u := e.iconURL(raw, true)
	if u == nil {
		return t, errIconBase
	}
	t.source.base = "https://" + u.Host
	t.endpoint = sha256.Sum256([]byte(u.String()))
	return t, nil
}

func loadProviderIcon(ctx context.Context, fetch providerIconFetch, src providerIconSource) (providerIconChoice, error) {
	if ctx.Err() != nil {
		return providerIconChoice{}, errIconLookup
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	icon, failed, err := fetch(ctx, src)
	// IconFromURL may succeed in storing a fallback letter tile while the
	// requested image failed. Both failure strings can contain private URLs.
	if err != nil || failed != "" || ctx.Err() != nil || !strings.HasPrefix(icon, "file:") {
		return providerIconChoice{}, errIconLookup
	}
	img, err := widgets.DecodeBrand(magpieapi.Icon(icon))
	if err != nil || ctx.Err() != nil {
		return providerIconChoice{}, errIconLookup
	}
	return providerIconChoice{icon: icon, from: src.address, preview: img}, nil
}

type providerIconJob struct {
	target providerIconTarget
	cancel context.CancelFunc
	done   chan struct{}
	choice providerIconChoice
	err    error
}

type providerIconOwner struct {
	sheet *core.Sheet
	draft *providerIconDraft
}

func (o *providerIconOwner) Close() error {
	// Tabs, presets and child sheets can temporarily unmount the picker.
	// Keep its input. During Save, Apply owns and finishes the lookup.
	if !o.sheet.Working && o.draft.pending != nil {
		o.draft.stopLookup()
	}
	return nil
}

func (v *providerIconDraft) stopLookup() {
	if v.pending != nil {
		v.pending.cancel()
		v.pending = nil
	}
	v.issue = nil
}

func (e *providerEditor) startIcon(parent context.Context, window ui.Services) {
	v := &e.icon
	v.stopLookup()
	v.address = strings.TrimSpace(v.address)
	target, err := e.iconTarget(v.address)
	if err != nil {
		v.issue = err
		return
	}
	ctx, cancel := context.WithCancel(parent)
	job := &providerIconJob{target: target, cancel: cancel, done: make(chan struct{})}
	v.pending = job
	fetch := v.fetch
	go func() {
		defer cancel()
		job.choice, job.err = loadProviderIcon(ctx, fetch, target.source)
		close(job.done)
		window.Invalidate()
	}()
}

func (v *providerIconDraft) acceptIcon(choice providerIconChoice, err error) {
	v.stopLookup()
	v.issue = err
	if err == nil {
		v.replace(choice)
	}
}

func (e *providerEditor) pollIcon() {
	v := &e.icon
	job := v.pending
	if job == nil {
		return
	}
	if current, err := e.iconTarget(strings.TrimSpace(v.address)); err != nil || current != job.target {
		v.stopLookup()
		v.issue = errIconChanged
		return
	}
	select {
	case <-job.done:
		v.acceptIcon(job.choice, job.err)
	default:
	}
}

// Save runs off the UI thread with the form frozen. Coalesce with a preview
// already in flight, or flush a newly typed URL. A saved IconFrom alone is
// never a reason to contact its site.
func (v *providerIconDraft) finishLookup(p *provider.Provider) error {
	if v.issue != nil {
		return v.issue
	}
	address := strings.TrimSpace(v.address)
	if v.pending == nil && (!v.extract || address == "" || address == v.from) {
		if v.from != "" && v.from != p.IconFrom && !newProviderEditor(p).validIconURL(v.from) {
			return errIconAddress
		}
		return nil
	}
	target, err := newProviderEditor(p).iconTarget(address)
	if err != nil {
		v.stopLookup()
		v.issue = err
		return err
	}
	if job := v.pending; job != nil {
		if job.target != target {
			v.stopLookup()
			v.issue = errIconChanged
			return v.issue
		}
		<-job.done
		v.acceptIcon(job.choice, job.err)
	} else {
		parent := v.parent
		if parent == nil {
			parent = context.Background()
		}
		v.acceptIcon(loadProviderIcon(parent, v.fetch, target.source))
	}
	return v.issue
}
