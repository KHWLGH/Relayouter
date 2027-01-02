package connections

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

var modelModes = []widgets.NamedValue{
	{Value: "listed", Name: "供应商列表"}, {Value: "selected", Name: "仅所选"}, {Value: "best", Name: "每系最新"},
	{Value: "free", Name: "仅免费"}, {Value: "none", Name: "仅看用量"},
}
var modelListings = []widgets.NamedValue{
	{Name: "显示全部模型"}, {Name: "隐藏已入组的模型", Value: "grouped"}, {Name: "仅通过路由组使用", Value: "only"},
}

// Only Add Provider keeps edits until its parent form is submitted. A
// mounted panel projects the current catalog plus any in-flight clicks.
type providerModelPanel struct {
	draft        *providerModelDraft
	input, query string
	open         bool
	conflict     bool
	writing      *modelWrite
	submitted    *modelInput
	list         modelList
	chips        modelChips
	tests        map[string]modelCheck
}

func (p *providerModelPanel) pending() bool {
	return strings.TrimSpace(p.input) != "" || p.draft.dirty()
}

func (d *Manager) pendingModels(id string) *providerModelPanel {
	for _, pending := range d.modelQueue {
		if pending.draft.base.ID == id {
			return pending
		}
	}
	return nil
}

func (d *Manager) modelPanel(info ProviderInfo) *providerModelPanel {
	if pending := d.pendingModels(info.ID); pending != nil {
		d.activeModels = pending
		return pending
	}
	old := d.activeModels
	if old != nil && old.draft.base.ID == info.ID {
		if base := old.draft.base; base.modelState == info.modelState && base.Mode == info.Mode && len(base.AllModels) == len(info.AllModels) {
			return old
		}
	} else {
		old = nil
	}
	panel := &providerModelPanel{draft: newProviderModelDraft(info)}
	failure := d.modelFailures[info.ID]
	panel.conflict = failure != nil && !failure.matches(info)
	if old != nil && old.draft.base.sameModelTarget(info) {
		panel.list.filter, panel.input = old.list.filter, old.input
	} else if failure != nil && failure.draft.base.sameModelTarget(info) {
		panel.input = failure.input
	}
	d.activeModels = panel
	return panel
}

type modelEditor struct {
	optionParent *core.Sheet
	optionRow    *preferenceRow
	*Manager
	*providerModelPanel
	info     ProviderInfo
	form     *core.Sheet
	creating *providerEditor
	search   *string
	width    float32
	busy     bool
}

func (d *Manager) providerModels(c *ui.Context, p ProviderInfo) {
	width := d.DetailWidth()
	if width >= parallelModelsWidth && !d.modelsExpanded {
		width -= d.credentialWidth() + 33
	}
	panel := d.modelPanel(p)
	edit := modelEditor{Manager: d, providerModelPanel: panel, info: p, search: &d.modelQuery, width: width, busy: d.Saving || d.Providers.Busy}
	if d.mediaQuery != "" && !edit.busy && d.ProviderMenu.Selected == p.ID {
		query := d.mediaQuery
		d.mediaQuery, d.focusModels = "", false
		edit.editMediaQuery(query)
	}
	edit.view(c.Key(p.ID))
}

func (d *Manager) newProviderModels(c *ui.Context, form *core.Sheet, v *providerEditor) {
	if v.modelPanel == nil {
		v.modelPanel = &providerModelPanel{draft: newProviderModelDraft(ProviderInfo{ID: v.id, Mode: "listed"})}
	}
	panel := v.modelPanel
	width, _ := c.Size()
	edit := modelEditor{Manager: d, providerModelPanel: panel, creating: v, form: form, search: &panel.query, width: min(form.Width-50, width-78), busy: form.Working}
	widgets.Row(c, 39).Gap(6).Children(func() {
		icon := "next"
		if panel.open {
			icon = "down"
		}
		widgets.TextAction(c, "选择可用模型", func() { panel.open = !panel.open }).Gap(5).Height(30).Children(func() {
			widgets.Icon(c, icon, 14, widgets.Body)
			widgets.Label(c, "可用模型", 14, widgets.Ink).FontWeight(600)
		})
		p := panel.draft.view
		if panel.open {
			ui.Spacer(c)
		} else {
			label := i18n.T(widgets.NameOf(modelModes, p.Mode))
			if len(p.AllModels) > 0 {
				label = fmt.Sprintf("%s  %d / %d", label, len(p.Models), len(p.AllModels))
			}
			if n := p.media.count(); n > 0 {
				label += "  ·  " + i18n.F("非聊天模型 (%d)", n)
			}
			widgets.Flex(widgets.RawLabel(c, label, 13, widgets.Body)).TruncateMiddle()
		}
		if panel.pending() {
			widgets.IconButton(c, "close", "取消模型修改", false, func() {
				v.modelPanel = nil
				panel.open = false
				form.Issue = ""
			}).Disabled(edit.busy)
		}
		if !panel.open {
			if !v.listOff {
				widgets.IconButton(c, "refresh", "拉取模型", false, edit.fetch).Disabled(edit.busy)
			}
			widgets.Button(c, "添加", false, func() { panel.open = true }).Disabled(edit.busy)
		}
	})
	if panel.open {
		edit.view(c.Key("new-models"))
	}
	widgets.Rule(c)
}

func (d *providerModelDraft) addInput(input string) error {
	p := d.view
	ids := widgets.SplitList(input)
	for i, value := range ids {
		if id, ok := strings.CutPrefix(value, p.ID+"/"); ok && p.ID != "" {
			known := func(s string) bool {
				return slices.ContainsFunc(p.AllModels, func(m widgets.Item) bool { return m.ID == s })
			}
			if known(id) && !known(value) {
				ids[i] = id
			}
		}
	}
	return d.add(ids)
}

// Remember the submitted text separately from the editable field. A retry
// can complete on another panel after the user has started typing again.
type modelInput struct{ text, query, filter string }

func (a *modelInput) complete(panel *providerModelPanel, search *string) {
	if a == nil {
		return
	}
	if panel.input == a.text {
		panel.input = ""
	}
	if search != nil && *search == a.query && panel.list.filter == a.filter {
		*search, panel.list.filter = "", ""
	}
}

func (e modelEditor) addInput() error {
	next := e.selectionDraft()
	if f := e.modelFailures[next.base.ID]; f != nil && next.revision != e.draft.revision && f.submitted != nil && f.submitted.text == e.input {
		e.changeSelection(next, f.submitted)
		return nil
	}
	if err := next.addInput(e.input); err != nil {
		return err
	}
	e.changeSelection(next, &modelInput{e.input, *e.search, e.list.filter})
	return nil
}

func (e modelEditor) issue(err error) {
	if e.form != nil {
		e.form.Issue = core.ErrorText(err)
	} else {
		e.ReportError(err)
	}
}

// A model can leave the active set while remaining in the directory, for
// example when a new entry displaces it from the default list.
func (d *providerModelDraft) lostModels() []string {
	var lost []string
	for _, m := range d.base.Models {
		if !d.view.Allowed[m.ID] {
			lost = append(lost, m.ID)
		}
	}
	slices.Sort(lost)
	return lost
}

func modelChangeList(c *ui.Context, name string, ids []string) {
	if len(ids) > 0 {
		ui.Column(c.Key(name)).FillWidth().Children(func() {
			widgets.KeyValue(c, name, fmt.Sprint(len(ids)))
			modelReviewList(c, ids)
		})
	}
}

func (d *providerModelDraft) fetchWarnings(c *ui.Context, lost []string) {
	modelChangeList(c, "保存后将停止提供", lost)
	d.base.explainPolicyChange(c, d.view.Mode)
	if plan := d.partitions; plan != nil && plan.unread > 0 {
		widgets.Paragraph(c, i18n.F("%d/%d 把密钥未读，已保留上次的模型。", plan.unread, plan.keys))
	}
	widgets.Paragraph(c, "保存后使用这次拉取的列表。暂时下架的自选模型会保留恢复记录。")
}

func (e modelEditor) fetch() {
	p := e.draft.view
	if p.refreshOnly && e.creating == nil {
		var note string
		e.Host.ChangeAfter("", func() error {
			var err error
			note, err = p.refreshModels(e.Ctx)
			return err
		}, func() { e.Tell(note) })
		return
	}
	var target *provider.Provider
	if e.creating != nil {
		live, err := e.creating.proposedProvider(false)
		if err != nil {
			e.issue(err)
			return
		}
		target = &live
		e.form.Issue = ""
	}
	draft, rev := e.draft, e.draft.revision
	snapshot := draft.clone()
	e.Host.Prepare("拉取模型", func(ctx context.Context) (*core.Sheet, error) {
		next, err := snapshot.preview(ctx, target)
		if err != nil {
			return nil, err
		}
		lost := next.lostModels()
		s := &core.Sheet{Title: "模型列表变更", Submit: "完成", Back: true, Transient: true}
		s.Body = func(c *ui.Context) {
			widgets.KeyValue(c, "模型总数", fmt.Sprint(len(next.fetched)))
			next.fetchWarnings(c, lost)
			if n := next.view.media.count(); n > 0 {
				widgets.KeyValue(c, "非聊天模型", fmt.Sprint(n))
			}
			modelChangeList(c, "新发现", next.added)
			if !slices.Equal(lost, next.missing) {
				modelChangeList(c, "暂时下架", next.missing)
			}
		}
		if e.creating != nil {
			s.SubmitLocal = func() {
				if e.draft != draft || draft.revision != rev || e.creating.modelPanel != e.providerModelPanel {
					s.Issue = core.ErrChanged.Error()
					return
				}
				e.draft, e.chips, e.tests, e.open = next, modelChips{}, nil, true
				*e.search, e.list.filter = "", ""
				e.Host.PromptSheet(e.form)
				e.Tell(next.fetchNote())
			}
			s.Opened = s.SubmitLocal
		} else {
			// Review losses and strategy changes. Missing catalog entries which were
			// never offered do not interrupt a refresh.
			s.Apply = func(ctx context.Context) (string, error) { return next.fetchNote(), next.save(ctx) }
			s.Submit, s.Transient = "保存", false
			s.Success = func(note string) { e.Tell(note) }
			if len(lost) == 0 && !p.changesPolicy(next.view.Mode) {
				s.Opened = func() {
					e.Host.PromptSheet(nil)
					e.Host.ChangeAfter("", func() error { return next.save(e.Ctx) }, func() { s.Success(next.fetchNote()) })
				}
			}
		}
		return s, nil
	})
}
