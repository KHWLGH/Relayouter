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

// An explicit handoff can create a model draft only after saving this
// exact connection. Closing or cancelling never publishes the preview.
type connectionModelPreview struct {
	ids    []string
	query  string
	plan   *modelPublication
	target endpointDigest
	carry  bool
}

func (s *connectionModelPreview) row(c *ui.Context, d *Manager, form *core.Sheet, v *providerEditor) {
	if !v.listOff && !v.before.DecideOnly() && !v.before.IsPlugin() {
		widgets.SheetLink(c, "预览模型列表", "使用当前填写的连接信息", func() {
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
		widgets.Label(c, i18n.F("上次预览 (%d)", len(s.ids)), 13, widgets.Body)
		widgets.Flex(providerInput(c, "搜索模型", "搜索模型", &s.query))
		widgets.IconButton(c, "close", "关闭预览", false, func() { *s = connectionModelPreview{} })
	})
	if s.plan != nil {
		if s.plan.unread > 0 {
			providerHint(c, i18n.F("%d/%d 把密钥未读，已保留上次的模型。", s.plan.unread, s.plan.keys))
		}
		const label = "保存连接后带回模型草稿"
		widgets.Checked(c, label, &s.carry).Label(i18n.T(label))
		if s.carry {
			providerHint(c, "请在「可用模型」核对后保存。现有自选不会立即改变。")
		}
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
	targets, err := v.listTargets(&p, existing)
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
			plan, err := discoverModels(ctx, &p, existing)
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			if err != nil {
				return "", errors.New("未能预览模型，请检查连接地址、密钥和请求头")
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
			// Ignore the complete list for handoff if the response contained
			// a credential echo. Omitting just one row can look like a delisting.
			if len(plan.list) == len(ids) {
				result.plan = plan
				result.carry = true
			}
			return "", nil
		},
		Success: func(string) { *s = result },
	}, nil
}

// Bind the preview to the current target twice. The form may have changed
// since Preview, and another process may change the stored connection.
func (s *connectionModelPreview) bind(d *Manager, form *core.Sheet, v *providerEditor, prev *providerModelPanel) {
	id := v.before.ID
	var staged *providerModelDraft
	var issue error
	var initial *providerModelDraft
	var pending bool
	var revision uint64
	if prev != nil {
		initial = prev.draft
		pending = prev.pending()
		revision = initial.revision
	}
	form.Dirty = func() bool { return s.carry || v.dirty() }
	form.Apply = func(ctx context.Context) (string, error) {
		if !s.carry && !pending {
			return "", v.saveContext(ctx)
		}
		proposed := *v.before
		if err := v.applyForm(&proposed, false); err != nil {
			return "", err
		}
		if s.carry && (modelTargetDigest(&proposed) != s.target || s.plan == nil) {
			return "", errors.New("连接已改变，请重新预览模型列表")
		}
		if !s.carry && modelTargetDigest(&proposed) == modelTargetDigest(v.before) {
			return "", v.saveContext(ctx)
		}
		if pending {
			if _, err := initial.base.currentModels(ctx); err != nil {
				return "", err
			}
		}
		if err := v.saveContext(ctx); err != nil {
			return "", err
		}
		// From here the connection is saved. A failed handoff must never
		// retry the connection write or replace an existing draft.
		staged, issue = s.prepareDraft(ctx, id, initial, pending)
		return id, nil
	}
	form.Success = func(saved string) {
		if saved == "" {
			return
		}
		if issue != nil || staged == nil || d.modelPanels[id] != prev || prev != nil && (prev.draft != initial || initial.revision != revision) {
			d.ReportError(errors.New("连接已保存，预览未应用。请在「可用模型」重新拉取。"))
			return
		}
		panel := d.modelPanel(staged.base)
		panel.draft, panel.source, panel.open, panel.tests = staged, staged.base.modelState, true, nil
		if !s.carry {
			d.Tell("连接已保存，自选和设置草稿已保留。请重新拉取新连接的模型。")
			return
		}
		panel.list.filter, panel.chips.revealed = "", true
		d.modelQuery, d.ProviderTab, d.focusModels = "", "可用模型", true
		d.Tell(staged.fetchNote() + " · " + i18n.T("已将预览带回模型草稿，请核对后保存"))
	}
}

func (s connectionModelPreview) prepareDraft(ctx context.Context, id string, initial *providerModelDraft, pending bool) (*providerModelDraft, error) {
	cat, err := ReadProviders(ctx)
	if err != nil {
		return nil, err
	}
	info, ok := cat.Sources[id]
	if !ok || info.modelState == nil {
		return nil, core.ErrChanged
	}
	draft := newProviderModelDraft(info)
	if pending {
		// Rebase the edits, not the old connection's catalog or test results.
		// Keep the original settings values used for conflict checks.
		old := initial.base.modelState
		now := info.modelState
		if !old.stored.equal(now.stored) || !old.memory.equal(now.memory) || !maps.Equal(old.originals, now.originals) || initial.base.listing != info.listing {
			return nil, core.ErrChanged
		}
		draft.selection = initial.selection
		draft.view.Mode, draft.view.listing = initial.view.Mode, initial.view.listing
		draft.view.preferences = initial.view.preferences
		draft.revision = initial.revision
		draft.excluded, draft.included = initial.excluded, initial.included
		if initial.view.media.dirty() {
			edits := initial.view.media.clone()
			m := &draft.view.media
			m.changes, m.added, m.kinds = edits.changes, edits.added, edits.kinds
			m.regroup()
		}
		if !s.carry {
			draft.included, draft.excluded = nil, nil
			if initial.fetched != nil {
				draft.recheckParked()
			}
			draft.rebuild()
			return draft, nil
		}
	}
	p, err := provider.Find(id)
	if err != nil || modelTargetDigest(p) != s.target {
		return nil, core.ErrChanged
	}
	return draft.previewModels(ctx, *p, s.plan, false)
}
