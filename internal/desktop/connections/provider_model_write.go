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
	return e.conflict || (e.busy || e.Runtime != nil && e.Saving) && len(e.modelQueue) == 0
}

func (e modelEditor) selectionFailure() *modelFailure {
	if e.creating != nil || e.writing != nil {
		return nil
	}
	return e.modelFailures[e.draft.base.ID]
}

// modelPanel checks the failure against each new catalog snapshot.
// A client-only failure already has a verified provider selection.
func (e modelEditor) selectionDraft() (*providerModelDraft, *modelInput) {
	if f := e.selectionFailure(); f != nil && !e.conflict && len(f.client) == 0 {
		next := f.draft.clone()
		next.base = e.draft.base
		return next, f.submitted
	}
	return e.draft.clone(), nil
}

func (e modelEditor) toggleModels(ids []string, on bool) {
	if e.selectionBusy() {
		return
	}
	next, submitted := e.selectionDraft()
	next.toggle(ids, on)
	if next.revision != e.draft.revision {
		e.changeSelection(next, submitted)
	}
}

// Remember the exact policy we started from, including the absence of
// PickedFrom in legacy fixed lists. A later external edit ends the undo.
type modelDefault struct {
	first, last *modelState
	picks       []string
	listed      bool
}

func (m *Manager) restoreDefaults(d *providerModelDraft) {
	d.restore = nil
	id, st := d.base.ID, d.base.modelState
	if st == nil || d.base.Mode != "listed" && d.base.Mode != "selected" {
		return
	}
	def := m.modelDefaults[id]
	if last := def.last; last == nil || last != st && (last.target != st.target ||
		!last.stored.equal(st.stored) || !last.memory.equal(st.memory) ||
		!slices.Equal(last.available, st.available) || !slices.Equal(last.from, st.from) ||
		!slices.Equal(last.auto, st.auto) || !maps.Equal(last.originals, st.originals)) {
		if m.modelDefaults == nil {
			m.modelDefaults = make(map[string]modelDefault)
		}
		def = modelDefault{st, st, d.base.picks, d.base.Mode == "listed"}
		m.modelDefaults[id] = def
	}
	first := def.first
	if d.view.Mode != "selected" || !maps.Equal(d.view.Allowed, first.offered) {
		return
	}
	if def.listed {
		if len(d.view.patterns) != 0 {
			return
		}
		d.view.Mode, d.view.picks = "listed", nil
		d.selection = first.memory
		d.selection.Hand = slices.Sorted(maps.Keys(d.view.hand))
	} else {
		if !slices.Equal(d.selection.Rules, first.stored.Rules) || !slices.Equal(d.selection.Away, first.stored.Away) ||
			!maps.Equal(modelIDSet(d.selection.Picks), modelIDSet(def.picks)) {
			return
		}
		d.selection.Picks, d.view.picks = def.picks, def.picks
		d.restore = first
	}
}

func (e modelEditor) removeModel(id string) {
	if e.selectionBusy() {
		return
	}
	next, submitted := e.selectionDraft()
	next.remove(id)
	e.changeSelection(next, submitted)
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
			e.clearModelFailure(next.base.ID)
			added.complete(e.providerModelPanel, e.search)
			e.Tell("已更新可用模型")
		}
		e.Host.PromptSheet(s)
		return
	}
	e.queueSelection(next, added, nil)
}

// The UI owns the queue. Only an active writer needs a channel. Waiting
// providers already have the newest draft and share the same quiet period.
type modelWrite struct {
	origin  ProviderInfo
	ready   time.Time
	updates chan *providerModelDraft
	client  []string
}

const selectionQuiet = 160 * time.Millisecond

func (e modelEditor) queueSelection(next *providerModelDraft, added *modelInput, client []string) {
	e.draft = next
	if added != nil {
		e.submitted = added
	}
	ready := time.Now().Add(selectionQuiet)
	if w := e.writing; w != nil {
		w.ready, w.client = ready, nil
		if w.updates != nil {
			select {
			case <-w.updates:
			default:
			}
			w.updates <- next
		}
		return
	}
	origin := next.base
	if f := e.selectionFailure(); f != nil && !e.conflict {
		origin = f.origin
	}
	e.writing = &modelWrite{origin: origin, ready: ready, client: client}
	e.modelQueue = append(e.modelQueue, e.providerModelPanel)
	if len(e.modelQueue) == 1 {
		e.writeSelection()
	}
}

func (d *Manager) writeSelection() {
	panel := d.modelQueue[0]
	sent, w := panel.draft, panel.writing
	updates := make(chan *providerModelDraft, 1)
	w.updates = updates
	if len(w.client) > 0 {
		d.syncSelection(sent, sent.base, w.client)
		return
	}
	ready := w.ready
	var saved ProviderInfo
	var added []string
	var saveErr error
	d.Host.WriteProviderModels(func() error {
		timer := time.NewTimer(time.Until(ready))
		defer timer.Stop()
		for {
			select {
			case sent = <-updates:
				timer.Reset(selectionQuiet)
			case <-d.Ctx.Done():
				return d.Ctx.Err()
			case <-timer.C:
				saved, added, saveErr = sent.saveSelection(d.Ctx, w.origin)
				if saveErr != nil {
					return fmt.Errorf("%s · %w", sent.base.Name, saveErr)
				}
				return nil
			}
		}
	}, func(ok bool) {
		if !ok {
			d.failedSelection(panel, nil, saveErr)
			d.nextSelection()
		} else if len(added) > 0 && panel.draft == sent {
			d.syncSelection(sent, saved, added)
		} else {
			d.savedSelection(sent, saved, nil, nil)
		}
	})
}

// Joining is append-only in Magpie. Recheck the target and let a newer
// click supersede this step before touching any client settings.
func (d *Manager) syncSelection(sent *providerModelDraft, saved ProviderInfo, added []string) {
	w := d.modelQueue[0].writing
	updates := w.updates
	var syncErr error
	joined := false
	d.Host.WriteProviderModels(func() error {
		if len(updates) != 0 {
			return nil
		}
		_, syncErr = saved.checkedModelSource(d.Ctx, true)
		if syncErr == nil {
			joined, syncErr = joinModelPicks(saved.ID, added, updates)
		}
		if joined {
			saved.hiddenBy = agentModelFilters(settings.Ref()).hiddenBy(saved)
		}
		return syncErr
	}, func(ok bool) {
		if joined {
			w.origin = saved
		}
		if ok {
			added = nil
		}
		d.savedSelection(sent, saved, added, syncErr)
	})
}

func (s *providerModelDraft) saveSelection(ctx context.Context, origin ProviderInfo) (ProviderInfo, []string, error) {
	cfg, err := settings.RefChecked()
	if err != nil {
		return ProviderInfo{}, nil, err
	}
	if err := s.persist(ctx, true); err != nil {
		return ProviderInfo{}, nil, err
	}
	p, err := s.base.requestTarget()
	if err != nil {
		return ProviderInfo{}, nil, err
	}
	saved := s.base
	// Verify the provider we just read, even if another request still
	// holds a listing built from its previous selection.
	saved.readModels(p, cfg, p.Listing())
	if saved.Mode != s.view.Mode || !maps.Equal(saved.Allowed, s.view.Allowed) || !slices.Equal(saved.patterns, s.view.patterns) || saved.modelState.target != s.base.modelState.target {
		return ProviderInfo{}, nil, core.ErrChanged
	}
	var added []string
	if len(cfg.PicksJoin) > 0 {
		added = s.newPicks(origin)
	}
	saved.hiddenBy = agentModelFilters(cfg).hiddenBy(saved)
	return saved, added, nil
}

func (d *Manager) savedSelection(sent *providerModelDraft, saved ProviderInfo, client []string, syncErr error) {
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
		next := latest.clone()
		next.base, next.initial = saved, fresh.initial
		panel.draft = next
		d.writeSelection()
		return
	}
	panel.draft = fresh
	if saved.Mode == "listed" || sent.restore != nil {
		delete(d.modelDefaults, id)
	}
	var search *string
	if d.activeModels == panel {
		search = &d.modelQuery
	}
	panel.submitted.complete(panel, search)
	panel.submitted = nil
	if len(client) > 0 {
		d.failedSelection(panel, client, syncErr)
	} else {
		d.clearModelFailure(id)
	}
	if d.Providers.Busy || d.Providers.Data != nil && d.Providers.Data.Sources[id].modelState != saved.modelState {
		d.Host.FetchSection(true)
	}
	d.nextSelection()
}

func (d *Manager) nextSelection() {
	d.modelQueue[0].writing = nil
	d.modelQueue = slices.Delete(d.modelQueue, 0, 1)
	if len(d.modelQueue) > 0 {
		d.writeSelection()
	}
}

type modelFailure struct {
	draft           *providerModelDraft
	origin          ProviderInfo
	input, reason   string
	changes, client []string
	submitted       *modelInput
}

func (p ProviderInfo) sameModelTarget(other ProviderInfo) bool {
	return p.ID == other.ID && p.Host == other.Host && p.login == other.login && p.plugin == other.plugin &&
		p.modelState != nil && other.modelState != nil && p.modelState.target == other.modelState.target &&
		slices.EqualFunc(p.accounts, other.accounts, sameModelAccount)
}

func (f *modelFailure) matches(info ProviderInfo) bool {
	base := f.draft.base
	return base.sameModelTarget(info) && base.Mode == info.Mode && base.sameModelState(info) &&
		slices.Equal(base.picks, info.picks) && maps.Equal(base.Allowed, info.Allowed) &&
		maps.Equal(base.accountAdded, info.accountAdded)
}

// HasUnsavedModels includes unsuccessful client updates, even on other providers.
func (d *Manager) HasUnsavedModels() bool { return len(d.modelFailures) != 0 }

func (d *Manager) clearModelFailure(id string) {
	delete(d.modelFailures, id)
	d.filteredCatalog = nil
}

// DiscardUnsavedModels is only called after confirming exit without saving.
func (d *Manager) DiscardUnsavedModels() {
	d.modelFailures = nil
	d.filteredCatalog = nil
}

func (d *Manager) failedSelection(panel *providerModelPanel, client []string, err error) {
	if d.modelFailures == nil {
		d.modelFailures = make(map[string]*modelFailure)
	}
	next := panel.draft
	base := next.base
	f := &modelFailure{
		draft: next, origin: panel.writing.origin, input: panel.input,
		submitted: panel.submitted, client: client, reason: core.ErrorText(err),
	}
	if len(client) == 0 {
		for _, m := range next.view.Models {
			if !base.Allowed[m.ID] {
				f.changes = append(f.changes, "+"+m.ID)
			}
		}
		for _, m := range base.Models {
			if !next.view.Allowed[m.ID] {
				f.changes = append(f.changes, "−"+m.ID)
			}
		}
		panel.draft = newProviderModelDraft(base)
		panel.submitted = nil
		if d.activeModels == panel && panel.input == "" {
			d.activeModels = nil
		}
	}
	d.modelFailures[base.ID] = f
	d.filteredCatalog = nil
}

func (f *modelFailure) status() string {
	if len(f.client) > 0 {
		return "客户端未同步"
	}
	return "未保存"
}

func (e modelEditor) showModelFailure(c *ui.Context, f *modelFailure) {
	base := e.draft.base
	message := i18n.T(f.status())
	ids := f.client
	if len(f.changes) > 0 {
		message, ids = i18n.F("%d 项修改未保存", len(f.changes)), f.changes
	}
	if e.conflict {
		message += " · " + i18n.T("配置已变化")
	}
	widgets.Row(c, 30).Gap(5).Children(func() {
		widgets.Icon(c, "alert", 15, widgets.Ink)
		widgets.RawTip(c, widgets.Flex(widgets.RawLabel(c, message, 12, widgets.Ink)).TruncateMiddle(), strings.Join(ids, "  ")+"\n"+f.reason)
		if !e.conflict {
			widgets.Quick(c, "refresh", "重试", func() {
				next, submitted := e.selectionDraft()
				e.queueSelection(next, submitted, f.client)
			}).Disabled(e.busy)
		} else {
			// An incompatible target must never inherit old clicks.
			widgets.Button(c, "放弃修改", false, func() {
				e.clearModelFailure(base.ID)
				e.conflict = false
			}).Disabled(e.busy)
		}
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
