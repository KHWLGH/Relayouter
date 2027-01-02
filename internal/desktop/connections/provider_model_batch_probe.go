package connections

import (
	"context"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

// Reuse the saved-model matrix and result list without publishing picks,
// model APIs or a new provider. Never correlate an Add form by its proposed
// ID: that ID can belong to another provider until the form is saved.
type draftModelChecks struct {
	proposed           *provider.Provider
	panel              *providerModelPanel
	form               *core.Sheet
	original, snapshot *providerModelDraft
}

func (e modelEditor) testDraftBatch(ids []string) {
	if len(ids) == 0 && (ids != nil || len(e.draft.view.Models) == 0) {
		return
	}
	d := &draftModelChecks{panel: e.providerModelPanel, form: e.form, original: e.draft, snapshot: e.draft.clone()}
	view := d.snapshot.view
	if e.creating != nil {
		p, err := e.creating.proposedProvider(false)
		if err != nil {
			e.issue(err)
			return
		}
		if d.snapshot.fetched != nil && d.snapshot.newTarget != modelTargetDigest(&p) {
			e.issue(core.ErrChanged)
			return
		}
		p.ID = ""
		view.ID, view.Name, view.Host, view.Keys = "", p.Shown(), p.Host(), p.KeyList()
		d.proposed = &p
	}
	e.confirmModelTests(view, ids, d, true)
}

func (d *draftModelChecks) run(ctx context.Context, view ProviderInfo, ids []string, pick string) ([]modelCheck, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	live := d.proposed
	if live == nil {
		p, err := d.snapshot.base.currentModels(ctx)
		if err != nil {
			return nil, err
		}
		live = p
	}
	overrides := map[string]provider.Protocol{}
	for _, id := range ids {
		if change, ok := view.preferences[id]; ok && change.before.api != change.after.api {
			overrides[id] = provider.Protocol(change.after.api)
		}
	}
	target := live.WithModelAPIs(overrides)
	checks, err := view.runModelChecks(ctx, &target, ids, pick, &d.snapshot.base)
	if err != nil {
		return nil, err
	}
	if d.proposed == nil {
		if _, err = d.snapshot.base.currentModels(ctx); err != nil {
			return nil, err
		}
	}
	return checks, nil
}
