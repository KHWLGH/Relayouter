package connections

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// A click changes the same set as the corresponding one-item batch. Only
// this panel may accept more clicks while its own write is in progress.
func (e modelEditor) selectionBusy() bool {
	return e.busy && e.writing == nil
}

func (e modelEditor) toggleModels(ids []string, on bool) {
	if e.selectionBusy() {
		return
	}
	next := e.draft.clone()
	next.toggle(ids, on)
	if next.revision != e.draft.revision {
		e.restoreDefaults(next)
		e.changeSelection(next, nil)
	}
}

// Keep the default offer for this visit only. Undoing a click must also
// undo the switch to manual picks, even if the earlier write completed.
func (e modelEditor) restoreDefaults(d *providerModelDraft) {
	if e.creating != nil {
		return
	}
	if d.base.Mode == "listed" {
		e.defaults = d.base.modelState
	}
	if e.defaults == nil || !maps.Equal(d.view.Allowed, e.defaults.offered) ||
		!maps.Equal(d.view.modelState.vendor, e.defaults.vendor) || len(d.view.patterns) > 0 {
		return
	}
	d.view.Mode, d.view.picks = "listed", nil
	d.selection = e.defaults.memory
	d.selection.Hand = slices.Sorted(maps.Keys(d.view.hand))
}

func (e modelEditor) removeModel(id string) {
	next := e.draft.clone()
	next.remove(id)
	e.changeSelection(next, nil)
}

// Only an explicit edit may replace an imported automatic policy.
func (p ProviderInfo) changesPolicy(mode string) bool {
	return mode != p.Mode && (mode == "none" || p.Mode == "best" || p.Mode == "free" || p.Mode == "none")
}

func (p ProviderInfo) explainPolicyChange(c *ui.Context, mode string) {
	if !p.changesPolicy(mode) {
		return
	}
	switch {
	case mode == "none":
		widgets.Paragraph(c, "停用后将切换到「仅看用量」，所有模型停止提供。")
		if p.modelState != nil && len(p.modelState.auto) > 0 {
			widgets.Paragraph(c, "停止提供模型后，将同时关闭自动加入规则。")
		}
	case p.Mode == "none":
		widgets.Paragraph(c, "退出「仅看用量」后，账号或密钥单独添加的模型也会恢复提供。")
	default:
		widgets.Paragraph(c, "这会停止自动跟随模型列表，保留当前提供范围并应用本次修改。")
	}
}

func (e modelEditor) changeSelection(next *providerModelDraft, added func()) {
	if e.creating != nil {
		e.draft = next
		if added != nil {
			added()
		}
		return
	}
	before := e.draft.view
	if before.changesPolicy(next.view.Mode) {
		title, verb := "转为手动选择", "保存"
		if next.view.Mode == "none" {
			title, verb = "仅看用量", "停止提供全部模型"
		}
		s := &core.Sheet{Title: title, Submit: verb}
		s.Body = func(c *ui.Context) {
			widgets.RawKeyValue(c, i18n.T("供应商"), before.Name)
			before.explainPolicyChange(c, next.view.Mode)
		}
		// The last click can arrive while a preceding save completes.
		// Capture the fresh baseline on the UI thread before submitting.
		s.Validate = func() string {
			if e.writing == nil {
				if !maps.Equal(e.draft.view.Allowed, before.Allowed) {
					return core.ErrChanged.Error()
				}
				next.base, next.initial = e.draft.base, e.draft.initial
			}
			return ""
		}
		s.Apply = func(ctx context.Context) (string, error) { return "", next.save(ctx) }
		s.Success = func(string) {
			if added != nil {
				added()
			}
			e.Tell("已更新可用模型")
		}
		e.Host.PromptSheet(s)
		return
	}
	e.draft = next
	if added != nil {
		e.afterAdd = added
	}
	if e.writing == nil {
		e.writeSelection(next.base)
	} else {
		// Only the UI thread sends. Keep the newest immutable snapshot.
		select {
		case <-e.writing:
		default:
		}
		e.writing <- next
	}
}

// Coalesce clicks before writing either provider or client settings. This
// also keeps normal shutdown inside the shared writer's save barrier.
func (e modelEditor) writeSelection(origin ProviderInfo) {
	sent := e.draft
	updates := make(chan *providerModelDraft, 1)
	e.writing = updates
	var saved ProviderInfo
	e.Host.WriteProviderModels(func() error {
		const quiet = 160 * time.Millisecond
		timer := time.NewTimer(quiet)
		defer timer.Stop()
	collect:
		for {
			select {
			case sent = <-updates:
				timer.Reset(quiet)
			case <-e.Ctx.Done():
				return e.Ctx.Err()
			case <-timer.C:
				break collect
			}
		}
		if err := sent.persist(e.Ctx, true); err != nil {
			return err
		}
		p, err := sent.base.requestTarget()
		if err != nil {
			return err
		}
		if len(updates) == 0 {
			if err := sent.joinNewPicks(origin); err != nil {
				return err
			}
		}
		cfg, err := settings.RefChecked()
		if err != nil {
			return err
		}
		saved = sent.base
		saved.readModels(p, cfg, provider.KeptListing(*p))
		saved.hiddenBy = agentModelFilters(cfg).hiddenBy(saved)
		if saved.Mode != sent.view.Mode || !maps.Equal(saved.Allowed, sent.view.Allowed) || !slices.Equal(saved.patterns, sent.view.patterns) || saved.modelState.target != sent.base.modelState.target {
			return core.ErrChanged
		}
		return nil
	}, func(ok bool) {
		e.writing = nil
		if !ok {
			e.draft = newProviderModelDraft(sent.base)
			e.afterAdd = nil
			if e.activeModels == e.providerModelPanel && e.input == "" {
				e.activeModels = nil
			}
			return
		}
		cat := e.Providers.Data
		if cat != nil && cat.Sources[saved.ID].modelState == sent.base.modelState {
			updated := *cat
			updated.Sources = maps.Clone(cat.Sources)
			updated.Sources[saved.ID] = saved
			e.Providers.Data = &updated
		}
		latest := e.draft
		e.source = saved.modelState
		e.draft = newProviderModelDraft(saved)
		if latest != sent {
			if err := e.draft.replay(sent, latest); err != nil {
				e.afterAdd = nil
				e.issue(err)
				return
			}
			e.restoreDefaults(e.draft)
			e.writeSelection(origin)
			return
		}
		if e.afterAdd != nil {
			e.afterAdd()
			e.afterAdd = nil
		}
		if e.Providers.Busy || e.Providers.Data != nil && e.Providers.Data.Sources[saved.ID].modelState != saved.modelState {
			e.Host.FetchSection(true)
		}
	})
}

// Only direct toggles and typed IDs can arrive during disk I/O. Replay
// their difference on the read-back state so unrelated history survives.
func (d *providerModelDraft) replay(sent, latest *providerModelDraft) error {
	var enable, disable, typed []string
	for _, m := range sent.view.Models {
		if !latest.view.Allowed[m.ID] {
			disable = append(disable, m.ID)
		}
	}
	for _, m := range latest.view.Models {
		if latest.view.hand[m.ID] && !sent.view.hand[m.ID] {
			typed = append(typed, m.ID)
		} else if !sent.view.Allowed[m.ID] {
			enable = append(enable, m.ID)
		}
	}
	if len(typed) > 0 {
		if err := d.add(typed); err != nil {
			return err
		}
	}
	d.toggle(enable, true)
	d.toggle(disable, false)
	return nil
}

// An editor for an existing provider submits one validated change. Only a
// child of Add Provider returns its changes to an unsaved parent.
func (e modelEditor) applyModelSheet(s *core.Sheet, change func(*providerModelDraft) error) {
	draft, rev := e.draft, e.draft.revision
	if e.creating != nil {
		s.Submit, s.Transient = "完成", true
		s.SubmitLocal = func() {
			if e.creating.modelPanel != e.providerModelPanel || e.draft != draft || rev != draft.revision {
				s.Issue = core.ErrChanged.Error()
				return
			}
			if s.Issue = s.Problem(); s.Issue != "" {
				return
			}
			next := draft.clone()
			if err := change(next); err != nil {
				s.Issue = core.ErrorText(err)
				return
			}
			e.draft = next
			e.Host.PromptSheet(e.form)
		}
		return
	}
	s.Submit, s.Transient = "", false
	var reprice bool
	s.Apply = func(ctx context.Context) (string, error) {
		if s.Validate != nil {
			if issue := s.Validate(); issue != "" {
				return "", errors.New(issue)
			}
		}
		next := draft.clone()
		if err := change(next); err != nil {
			return "", err
		}
		if !next.dirty() {
			return "", nil
		}
		for _, edit := range next.view.preferences {
			if edit.before.price != edit.after.price {
				reprice = true
			}
		}
		return "", next.save(ctx)
	}
	s.Success = func(string) {
		if reprice {
			e.Host.RepriceUsage()
		}
		e.Tell("已保存")
	}
}

func (e modelEditor) applyModelShortcut(s *core.Sheet, change func(*providerModelDraft) error) {
	e.applyModelSheet(s, change)
	if e.creating != nil {
		s.Opened = s.SubmitLocal
		return
	}
	s.Opened = func() {
		e.Host.PromptSheet(nil)
		e.Host.ChangeAfter("", func() error { _, err := s.Apply(e.Ctx); return err }, func() { s.Success("") })
	}
}
