package connections

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// This belongs only to the open connection editor. It is deliberately
// independent of the picks, even if a model draft is open behind the sheet.
type connectionModelPreview struct {
	ids   []string
	query string
}

func (s *connectionModelPreview) row(c *ui.Context, d *Manager, form *core.Sheet, v *providerEditor) {
	if !v.listOff && !v.before.IsVertex() && !v.before.IsBedrock() && !v.before.DecideOnly() {
		widgets.SheetLink(c, "预览模型列表", "使用当前填写的连接信息", func() {
			review, err := s.review(v)
			form.Issue = core.ErrorText(err)
			if err == nil {
				d.Host.PromptSheet(review)
			}
		}).Disabled(form.Working)
	}
	if len(s.ids) == 0 {
		return
	}
	widgets.Row(c, 40).Gap(6).Children(func() {
		widgets.Label(c, i18n.F("上次预览 (%d)", len(s.ids)), 13, widgets.Body)
		widgets.Flex(providerInput(c, "搜索模型", "搜索模型", &s.query))
		widgets.IconButton(c, "close", "关闭预览", false, func() { *s = connectionModelPreview{} })
	})
	ids := s.ids
	if query := strings.ToLower(strings.TrimSpace(s.query)); query != "" {
		ids = nil
		for _, id := range s.ids {
			if strings.Contains(strings.ToLower(id), query) {
				ids = append(ids, id)
			}
		}
	}
	if len(ids) > 0 {
		modelReviewList(c, ids)
	} else {
		providerHint(c, "没有匹配的模型")
	}
}

// Only offer a credentialed preview if every list target can be identified
// before asking for consent. Some vendor-specific list operations go to
// dedicated hosts rather than the protocol bases. A custom ModelsURL takes
// precedence and is asked exactly at the supplied address.
func (v *providerEditor) listTargets(p *provider.Provider) ([]string, error) {
	unsupported := errors.New("此连接需要先保存，再从「可用模型」拉取")
	if v.adding || p.Account != nil || p.IsVertex() || p.IsBedrock() || p.SignsWithAccessKey() || !p.ListAsks() || p.Proxy != v.before.Proxy ||
		len(p.Resolve) > 0 || p.ClientCert != "" || p.ClientKey != "" || p.ServerCA != "" || p.ServerPin != "" || p.InsecureTLS {
		return nil, unsupported
	}
	if !p.Ready() {
		return nil, errors.New("请填写供应商的 API Key")
	}
	keys := p.KeysOn()
	for _, key := range keys {
		// A key-specific plan can substitute another vendor endpoint.
		if key.Plan != "" {
			return nil, unsupported
		}
	}
	if len(keys) == 1 && keys[0].Protocol != "" {
		*p = p.WithKey(keys[0])
	}
	var targets []string
	if u := strings.TrimSpace(p.ModelsURL); u != "" {
		targets = []string{u}
	} else {
		if p.IsAzure() || p.IsCloudflareAI() || p.IsCline() || p.IsKilo() || p.Preset == "fireworks-nexus" {
			return nil, unsupported
		}
		for _, api := range p.Speaks() {
			targets = append(targets, p.Base(api))
		}
		if p.DashScope() {
			if root := p.DashScopeRoot(); root != "" {
				targets = append(targets, root)
			}
		}
	}
	if len(targets) == 0 {
		return nil, unsupported
	}
	targets = distinctRefs(append(targets, p.Addresses...))
	for _, raw := range targets {
		if !v.displayAddress(raw) || v.privateIconAddress(raw) || strings.ContainsAny(raw, " \\") || strings.ContainsFunc(raw, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
			return nil, errors.New("请检查协议地址，移除凭据和查询参数")
		}
	}
	return targets, nil
}

const previewAuthorization = "允许向以上地址发送当前密钥和请求头"

func (s *connectionModelPreview) review(v *providerEditor) (*core.Sheet, error) {
	p := *v.before
	if err := v.applyForm(&p, false); err != nil {
		return nil, err
	}
	changed := addresses(&p) != addresses(v.before)
	targets, err := v.listTargets(&p)
	if err != nil {
		return nil, err
	}
	n := len(p.KeysOn())
	authorize := changed && (n > 0 || len(p.Headers) > 0)
	var agreed bool
	valid := func() string {
		if authorize && !agreed {
			return "地址已变更，请核对后授权"
		}
		return ""
	}
	var result []string
	return &core.Sheet{
		Title: "预览模型列表", Submit: "拉取模型", Back: true, Resume: true, Transient: true, Validate: valid,
		Body: func(c *ui.Context) {
			widgets.Paragraph(c, "仅预览返回的模型，不会保存连接、更新模型缓存或更改自选。")
			widgets.RawParagraph(c, i18n.F("请求会使用 %d 把已启用的密钥和当前请求头。请核对以下地址。", n))
			for _, raw := range targets {
				widgets.RawParagraph(c, raw)
			}
			if authorize {
				widgets.Checked(c, previewAuthorization, &agreed).Label(i18n.T(previewAuthorization))
			}
		},
		Apply: func(ctx context.Context) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			if issue := valid(); issue != "" {
				return "", errors.New(issue)
			}
			if !v.detectCurrent() {
				return "", core.ErrChanged
			}
			for _, ref := range append(slices.Collect(maps.Values(p.AccountProxies)), p.Proxy) {
				if settings.IsProxyRef(ref) {
					if digest, ok := keyProxyDigest(ref); !ok || digest != v.options.proxyDigests[ref] {
						return "", core.ErrChanged
					}
				}
			}
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			ms, err := discoverModels(ctx, &p)
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			if err != nil {
				return "", errors.New("未能预览模型，请检查连接地址、密钥和请求头")
			}
			var ids []string
			for _, m := range ms {
				// A gateway can echo a credential in an error or a fabricated ID.
				if m.ID != "" && !v.iconSecret(m.ID) && !strings.ContainsFunc(m.ID, unicode.IsControl) {
					ids = append(ids, m.ID)
				}
			}
			if len(ids) == 0 {
				return "", errors.New("供应商返回了空列表，保留原有模型")
			}
			result = ids
			return "", nil
		},
		Success: func(string) { *s = connectionModelPreview{ids: result} },
	}, nil
}
