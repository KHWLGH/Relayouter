package connections

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// The connection form owns its fetched list until Save. Discarding the form
// does not change the live directory or selections.
type connectionModelPreview struct {
	ids, lost []string
	query     string
	plan      *providerModelDraft
	target    endpointDigest
}

func (s *connectionModelPreview) row(c *ui.Context, d *Manager, form *core.Sheet, v *providerEditor) {
	if !v.listOff && !v.before.DecideOnly() && !v.before.IsPlugin() {
		widgets.SheetLink(c, "拉取模型", "使用当前填写的连接信息", func() {
			review, err := s.review(v)
			form.Issue = core.ErrorText(err)
			if err != nil {
				return
			}
			if review.Problem() != "" {
				d.Host.PromptSheet(review)
				return
			}
			// Reuse the cancellable progress sheet. A request to the saved
			// destination needs no separate approval step.
			d.Host.Prepare("拉取模型", func(ctx context.Context) (*core.Sheet, error) {
				value, err := review.Apply(ctx)
				if err != nil {
					return nil, err
				}
				return &core.Sheet{Back: true, Opened: func() {
					review.Success(value)
					d.Host.PromptSheet(form)
				}}, nil
			})
		}).Disabled(form.Working)
	}
	if len(s.ids) == 0 {
		return
	}
	widgets.Row(c, 40).Gap(6).Children(func() {
		widgets.Label(c, i18n.F("已读取 %d 个模型", len(s.ids)), 13, widgets.Body)
		widgets.Flex(providerInput(c, "搜索模型", "搜索模型", &s.query))
		widgets.IconButton(c, "close", "移除拉取结果", false, func() { *s = connectionModelPreview{} })
	})
	if s.plan != nil {
		s.plan.fetchWarnings(c, s.lost)
	} else {
		providerHint(c, "返回的列表含有敏感或无效内容，不会更新模型缓存。")
	}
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
func (v *providerEditor) listTargets(p *provider.Provider, existing bool) ([]string, error) {
	unsupported := errors.New("此连接需要先保存，再从「可用模型」拉取")
	if v.adding || p.Account != nil || p.IsPlugin() || p.DecideOnly() || p.ListsOff() {
		return nil, unsupported
	}
	if !p.Ready() {
		return nil, errors.New("请填写供应商的 API Key")
	}
	// Magpie already knows the saved destination, including plan-specific hosts.
	if existing {
		return nil, nil
	}
	if p.IsVertex() || p.IsBedrock() || p.SignsWithAccessKey() || !p.ListAsks() ||
		p.Proxy != v.before.Proxy && proxyChoice(p.Proxy) == "custom" || p.InsecureTLS ||
		addresses(p) != addresses(v.before) && (len(p.Resolve) > 0 || p.ClientCert != "" || p.ClientKey != "" || p.ServerCA != "" || p.ServerPin != "") {
		return nil, unsupported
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
	changed := addresses(&p) != addresses(v.before) || p.Proxy != v.before.Proxy
	target := modelTargetDigest(&p)
	existing := target == modelTargetDigest(v.before)
	request := p
	targets, err := v.listTargets(&request, existing)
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
	var result connectionModelPreview
	return &core.Sheet{
		Title: "拉取模型", Submit: "拉取模型", Back: true, Resume: true, Transient: true, Validate: valid,
		Body: func(c *ui.Context) {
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
			// Refuse to overwrite a different directory refreshed by Magpie
			// while the request was in flight or the form was still open.
			before, err := liveBytes(p.ID)
			if err != nil {
				return "", core.ErrChanged
			}
			plan, err := discoverModels(ctx, &request, existing)
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			if err != nil {
				return "", errors.New("未能拉取模型，请检查连接地址、密钥和请求头")
			}
			var ids []string
			for _, m := range plan.list {
				// A gateway can echo a credential in an error or a fabricated ID.
				if m.ID != "" && !v.iconSecret(m.ID) && !strings.ContainsFunc(m.ID, unicode.IsControl) {
					ids = append(ids, m.ID)
				}
			}
			if len(ids) == 0 {
				return "", errors.New("供应商返回了空列表，保留原有模型")
			}
			result = connectionModelPreview{ids: ids, target: target}
			// Never publish the complete list if the response contained
			// a credential echo. Omitting just one row can look like a delisting.
			if len(plan.list) == len(ids) {
				plan.before = before
				cfg, err := settings.RefChecked()
				if err != nil {
					return "", core.ErrChanged
				}
				base := editorProviderInfo(v.before)
				base.readModels(v.before, cfg, v.before.Listing())
				result.plan, err = newProviderModelDraft(base).previewModels(ctx, p, plan, false)
				if err != nil {
					return "", core.ErrChanged
				}
				result.lost = result.plan.lostModels()
			}
			return "", nil
		},
		Success: func(string) { *s = result },
	}, nil
}
