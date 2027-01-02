package connections

import (
	"context"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

// Keep changes based on an unchanged value. When both windows changed
// the same option, the reviewed proposal always uses the saved value.
// Only the explicit confirmation below replaces the user's old draft.
func reconcileModelValue[T comparable](dst *T, before, after T) {
	if before != after && *dst == before {
		*dst = after
	}
}

func (change preferenceChange) reconcile(current modelOverrides) preferenceChange {
	a, b := change.before, change.after
	next := current
	reconcileModelValue(&next.name, a.name, b.name)
	reconcileModelValue(&next.api, a.api, b.api)
	reconcileModelValue(&next.images, a.images, b.images)
	reconcileModelValue(&next.fast, a.fast, b.fast)
	if next.levels == a.levels && next.off == a.off && next.efforts == a.efforts {
		next.levels, next.off, next.efforts = b.levels, b.off, b.efforts
	}
	reconcileModelValue(&next.decider, a.decider, b.decider)
	reconcileModelValue(&next.tier, a.tier, b.tier)
	reconcileModelValue(&next.sameAs, a.sameAs, b.sameAs)
	reconcileModelValue(&next.upstream, a.upstream, b.upstream)
	reconcileModelValue(&next.note, a.note, b.note)
	reconcileModelValue(&next.prompt, a.prompt, b.prompt)
	reconcileModelValue(&next.headers, a.headers, b.headers)
	reconcileModelValue(&next.price, a.price, b.price)
	reconcileModelValue(&next.window, a.window, b.window)
	reconcileModelValue(&next.output, a.output, b.output)
	if current.proxy == a.proxy {
		next.proxy, next.proxyGuard = b.proxy, b.proxyGuard
	}
	return preferenceChange{current, next}
}

func (d *providerModelDraft) reviewOptions(ctx context.Context) (*providerModelDraft, []string, error) {
	p, err := d.base.requestTarget()
	if err != nil {
		return nil, nil, err
	}
	cfg, err := settings.RefChecked()
	if err != nil {
		return nil, nil, err
	}
	fresh := ProviderInfo{ID: p.ID}
	fresh.readModels(p, cfg)
	// Only relax comparisons of row labels and descriptions. A change to
	// credentials, the catalog, visibility, mappings or picks still blocks.
	base := d.base
	if !slices.Equal(modelIDs(fresh.AllModels), modelIDs(base.AllModels)) {
		return nil, nil, core.ErrChanged
	}
	base.AllModels = fresh.AllModels
	if _, err := base.currentModels(ctx); err != nil {
		return nil, nil, err
	}
	next := d.clone()
	next.base.AllModels, next.base.Models = fresh.AllModels, fresh.Models
	next.base.modelState = fresh.modelState
	next.base.contexts, next.base.outputs = fresh.contexts, fresh.outputs
	next.view.contexts, next.view.outputs = fresh.contexts, fresh.outputs
	labels := make(map[string]widgets.Item, len(fresh.AllModels))
	for _, item := range fresh.AllModels {
		labels[item.ID] = item
	}
	next.view.AllModels = slices.Clone(d.view.AllModels)
	for i, item := range next.view.AllModels {
		if m, ok := labels[item.ID]; ok {
			next.view.AllModels[i] = m
		}
	}
	var affected []string
	for id, edit := range next.view.preferences {
		current := readOverrides(cfg, p.ID+"/"+id)
		current.window = p.Contexts[id]
		if current == edit.before {
			continue
		}
		affected = append(affected, id)
		updated := edit.reconcile(current)
		if updated.before == updated.after {
			delete(next.view.preferences, id)
		} else {
			next.view.preferences[id] = updated
		}
	}
	slices.Sort(affected)
	next.rebuild()
	return next, affected, ctx.Err()
}

func (e modelEditor) reviewDraftOptions() {
	const title = "核对外部修改"
	draft, rev := e.draft, e.draft.revision
	snapshot := draft.clone()
	e.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
		next, affected, err := snapshot.reviewOptions(ctx)
		if err != nil {
			return nil, err
		}
		s := &core.Sheet{Title: title, Submit: "应用到草稿", Back: true, Transient: true, Body: func(c *ui.Context) {
			widgets.Paragraph(c, "以下模型的设置已在其他窗口修改。应用后，冲突项采用已保存的值，保留其他草稿修改和拉取预览。")
			modelReviewList(c, affected)
		}}
		s.SubmitLocal = func() {
			if e.draft != draft || draft.revision != rev || e.modelPanels[e.info.ID] != e.providerModelPanel {
				s.Issue = core.ErrChanged.Error()
				return
			}
			e.draft = next
			e.tests = nil
			e.Host.PromptSheet(nil)
		}
		if len(affected) == 0 {
			s.Body = func(c *ui.Context) { widgets.Paragraph(c, "待保存的单模型设置没有外部修改。") }
		}
		return s, nil
	})
}
