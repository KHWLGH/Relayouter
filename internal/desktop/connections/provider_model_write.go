package connections

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Selections share a serial writer. A save for another provider can
// accept queued clicks, while an unrelated configuration write cannot.
func (e modelEditor) selectionBusy() bool {
	if e.creating != nil {
		return e.busy
	}
	return (e.busy || e.Runtime != nil && e.Saving) && len(e.modelQueue) == 0
}

func (e modelEditor) toggleModels(ids []string, on bool) {
	if e.selectionBusy() {
		return
	}
	next := e.draft.clone()
	next.toggle(ids, on)
	if next.revision != e.draft.revision {
		e.changeSelection(next, nil)
	}
}

// Only a change we made from Magpie's default offer is reversible. Never
// infer this from an imported selection that happens to cover the same IDs.
type modelDefault struct {
	offered map[string]bool
	memory  modelMemory
	last    *modelState
}

func (m *Manager) restoreDefaults(d *providerModelDraft) {
	id, st := d.base.ID, d.base.modelState
	if st == nil {
		return
	}
	def := m.modelDefaults[id]
	if d.base.Mode == "listed" {
		if m.modelDefaults == nil {
			m.modelDefaults = make(map[string]modelDefault)
		}
		def = modelDefault{st.offered, st.memory, st}
		m.modelDefaults[id] = def
	} else if last := def.last; last == nil || d.base.Mode != "selected" ||
		last != st && (last.target != st.target || !last.stored.equal(st.stored) || !last.memory.equal(st.memory) ||
			!slices.Equal(last.available, st.available) || !slices.Equal(last.from, st.from)) {
		delete(m.modelDefaults, id)
		return
	}
	if d.view.Mode != "selected" || len(d.view.patterns) != 0 || !maps.Equal(d.view.Allowed, def.offered) {
		return
	}
	d.view.Mode, d.view.picks = "listed", nil
	d.selection = def.memory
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

func (e modelEditor) changeSelection(next *providerModelDraft, added *modelInput) {
	if e.creating != nil {
		e.draft = next
		added.complete(e.providerModelPanel, e.search)
		if added != nil && e.form != nil {
			e.form.Issue = ""
		}
		return
	}
	e.restoreDefaults(next)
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
			added.complete(e.providerModelPanel, e.search)
			e.Tell("已更新可用模型")
		}
		e.Host.PromptSheet(s)
		return
	}
	e.draft = next
	if added != nil {
		e.submitted = added
	}
	if e.writing == nil {
		e.writing = make(chan *providerModelDraft, 1)
		e.modelQueue = append(e.modelQueue, e.providerModelPanel)
		if len(e.modelQueue) == 1 {
			e.writeSelection(next.base)
		}
	} else {
		// Only the UI thread sends. Keep the newest immutable snapshot.
		select {
		case <-e.writing:
		default:
		}
		e.writing <- next
	}
}

// The queue and panels belong to the UI thread. Only immutable snapshots
// cross to the writer, including clicks received during the quiet period.
func (d *Manager) writeSelection(origin ProviderInfo) {
	panel := d.modelQueue[0]
	sent, updates := panel.draft, panel.writing
	var saved ProviderInfo
	var added []string
	var saveErr error
	d.Host.WriteProviderModels(func() error {
		const quiet = 160 * time.Millisecond
		timer := time.NewTimer(quiet)
		defer timer.Stop()
		for {
			select {
			case sent = <-updates:
				timer.Reset(quiet)
			case <-d.Ctx.Done():
				return d.Ctx.Err()
			case <-timer.C:
				saved, added, saveErr = sent.saveSelection(d.Ctx, origin)
				if saveErr != nil {
					return fmt.Errorf("%s · %w", sent.base.Name, saveErr)
				}
				return nil
			}
		}
	}, func(ok bool) {
		if !ok {
			d.failedSelection(panel, saveErr)
			d.nextSelection()
			return
		}
		// Magpie appends client picks. Wait until the UI has acknowledged
		// the last snapshot so a pending undo never leaks into client lists.
		if len(added) > 0 && panel.draft == sent {
			d.Host.WriteProviderModels(func() error {
				err := joinModelPicks(saved.ID, added)
				saved.hiddenBy = agentModelFilters(settings.Ref()).hiddenBy(saved)
				return err
			}, func(bool) { d.savedSelection(sent, saved, saved) })
		} else {
			d.savedSelection(sent, saved, origin)
		}
	})
}

func (s *providerModelDraft) saveSelection(ctx context.Context, origin ProviderInfo) (ProviderInfo, []string, error) {
	if err := s.persist(ctx, true); err != nil {
		return ProviderInfo{}, nil, err
	}
	p, err := s.base.requestTarget()
	if err != nil {
		return ProviderInfo{}, nil, err
	}
	cfg, err := settings.RefChecked()
	if err != nil {
		return ProviderInfo{}, nil, err
	}
	saved := s.base
	saved.readModels(p, cfg, provider.KeptListing(*p))
	if saved.Mode != s.view.Mode || !maps.Equal(saved.Allowed, s.view.Allowed) || !slices.Equal(saved.patterns, s.view.patterns) || saved.modelState.target != s.base.modelState.target {
		return ProviderInfo{}, nil, core.ErrChanged
	}
	var added []string
	if len(cfg.PicksJoin) > 0 {
		added = s.newPicks(origin)
	}
	if len(added) == 0 {
		saved.hiddenBy = agentModelFilters(cfg).hiddenBy(saved)
	}
	return saved, added, nil
}

func (d *Manager) savedSelection(sent *providerModelDraft, saved, origin ProviderInfo) {
	panel := d.modelQueue[0]
	id := saved.ID
	if def, ok := d.modelDefaults[id]; ok {
		def.last = saved.modelState
		d.modelDefaults[id] = def
	}
	cat := d.Providers.Data
	if cat != nil && cat.Sources[id].modelState == sent.base.modelState {
		updated := *cat
		updated.Sources = maps.Clone(cat.Sources)
		updated.Sources[id] = saved
		d.Providers.Data = &updated
	}
	fresh := newProviderModelDraft(saved)
	if latest := panel.draft; latest != sent {
		// The newer snapshot already includes all earlier edits, including
		// unselected hand entries. Move only its baseline to the verified save.
		next := latest.clone()
		next.base, next.initial = saved, fresh.initial
		panel.draft = next
		panel.writing = make(chan *providerModelDraft, 1)
		d.writeSelection(origin)
		return
	}
	panel.draft = fresh
	if saved.Mode == "listed" {
		delete(d.modelDefaults, id)
	}
	delete(d.modelFailures, id)
	if d.activeModels == panel {
		panel.submitted.complete(panel, &d.modelQuery)
	} else {
		panel.submitted.complete(panel, nil)
	}
	panel.submitted = nil
	if d.Providers.Busy || d.Providers.Data != nil && d.Providers.Data.Sources[id].modelState != saved.modelState {
		d.Host.FetchSection(true)
	}
	d.nextSelection()
}

func (d *Manager) nextSelection() {
	d.modelQueue[0].writing = nil
	d.modelQueue = slices.Delete(d.modelQueue, 0, 1)
	if len(d.modelQueue) > 0 {
		d.writeSelection(d.modelQueue[0].draft.base)
	}
}

type modelFailure struct {
	draft                  *providerModelDraft
	input, changes, reason string
	submitted              *modelInput
}

func (d *Manager) failedSelection(panel *providerModelPanel, err error) {
	if d.modelFailures == nil {
		d.modelFailures = make(map[string]modelFailure)
	}
	next := panel.draft
	base := next.base
	var changes []string
	for _, m := range next.view.Models {
		if !base.Allowed[m.ID] {
			changes = append(changes, "+"+m.ID)
		}
	}
	for _, m := range base.Models {
		if !next.view.Allowed[m.ID] {
			changes = append(changes, "−"+m.ID)
		}
	}
	d.modelFailures[base.ID] = modelFailure{
		draft: next, input: panel.input, submitted: panel.submitted,
		changes: strings.Join(changes, "  "), reason: core.ErrorText(err),
	}
	d.filteredCatalog = nil
	panel.draft = newProviderModelDraft(base)
	panel.submitted = nil
	if d.activeModels == panel && panel.input == "" {
		d.activeModels = nil
	}
}

// Failed changes remain visible beside the real selection. A retry still
// validates the original target and revision on disk before writing.
func (e modelEditor) showModelFailure(c *ui.Context, f modelFailure) {
	base := f.draft.base
	message := i18n.T("未保存") + "  " + f.changes
	widgets.Row(c, 30).Gap(5).Children(func() {
		widgets.Icon(c, "alert", 15, widgets.Ink)
		widgets.RawTip(c, widgets.Flex(widgets.RawLabel(c, message, 12, widgets.Ink)).TruncateMiddle(), message+"\n"+f.reason)
		if base.Mode == e.info.Mode && base.sameModelState(e.info) && maps.Equal(base.Allowed, e.info.Allowed) {
			widgets.Quick(c, "refresh", "重试", func() {
				e.changeSelection(f.draft.clone(), f.submitted)
			}).Disabled(e.busy)
		}
		widgets.Quick(c, "close", "关闭错误提示", func() {
			delete(e.modelFailures, base.ID)
			e.filteredCatalog = nil
		})
	})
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
