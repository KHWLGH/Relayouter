package connections

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// Report only the fields for which applying the review would actually
// discard a draft value. Never put the values (including credentials) in
// the review list. Price tiers and reasoning capabilities are linked sets.
type modelOptionReview struct {
	id        string
	conflicts []string
}

func reconcileModelValue[T comparable](r *modelOptionReview, label string, dst *T, before, after T) {
	if before == after || *dst == after {
		return
	}
	if *dst == before {
		*dst = after
	} else {
		r.conflicts = append(r.conflicts, label)
	}
}

func (change preferenceChange) reconcile(current modelOverrides, r *modelOptionReview) preferenceChange {
	a, b := change.before, change.after
	next := current
	reconcileModelValue(r, "模型别名", &next.name, a.name, b.name)
	reconcileModelValue(r, "请求协议", &next.api, a.api, b.api)
	reconcileModelValue(r, "图片输入", &next.images, a.images, b.images)
	reconcileModelValue(r, "支持快速模式", &next.fast, a.fast, b.fast)
	type reasoning struct {
		levels, efforts string
		off             bool
	}
	limits := func(v modelOverrides) reasoning { return reasoning{v.levels, v.efforts, v.off} }
	choice := limits(current)
	reconcileModelValue(r, "推理等级", &choice, limits(a), limits(b))
	next.levels, next.efforts, next.off = choice.levels, choice.efforts, choice.off
	reconcileModelValue(r, "按轮选择推理强度", &next.decider, a.decider, b.decider)
	reconcileModelValue(r, "服务速度", &next.tier, a.tier, b.tier)
	reconcileModelValue(r, "同款模型", &next.sameAs, a.sameAs, b.sameAs)
	reconcileModelValue(r, "OpenRouter 上游", &next.upstream, a.upstream, b.upstream)
	reconcileModelValue(r, "模型备注", &next.note, a.note, b.note)
	reconcileModelValue(r, "系统提示词", &next.prompt, a.prompt, b.prompt)
	reconcileModelValue(r, "模型请求头", &next.headers, a.headers, b.headers)
	reconcileModelValue(r, modelPriceTitle, &next.price, a.price, b.price)
	reconcileModelValue(r, "上下文窗口", &next.window, a.window, b.window)
	reconcileModelValue(r, "最大输出", &next.output, a.output, b.output)
	reconcileModelValue(r, "模型代理", &next.proxy, a.proxy, b.proxy)
	if current.proxy == a.proxy {
		next.proxyGuard = b.proxyGuard
	}
	return preferenceChange{current, next}
}

func (r modelOptionReview) summary() string {
	if len(r.conflicts) == 0 {
		return r.id + " · " + i18n.T("没有冲突，保留草稿修改")
	}
	fields := make([]string, len(r.conflicts))
	for i, name := range r.conflicts {
		fields[i] = i18n.T(name)
	}
	return r.id + " · " + i18n.F("采用已保存的%s", strings.Join(fields, " / "))
}

func (d *providerModelDraft) reviewOptions(ctx context.Context) (*providerModelDraft, []modelOptionReview, error) {
	p, err := d.base.requestTarget()
	if err != nil {
		return nil, nil, err
	}
	cfg, err := settings.RefChecked()
	if err != nil {
		return nil, nil, err
	}
	fresh := ProviderInfo{ID: p.ID}
	fresh.readModels(p, cfg, p.Listing())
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
	fresh.modelState.seen = base.modelState.seen
	next.base.modelState = fresh.modelState
	st := *next.view.modelState
	st.apis, st.images = cfg.ModelAPIs, cfg.ModelImages
	next.view.modelState = &st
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
	var affected []modelOptionReview
	for id, edit := range next.view.preferences {
		current := readOverrides(cfg, p.ID+"/"+id)
		current.window = p.Contexts[id]
		if current == edit.before {
			continue
		}
		review := modelOptionReview{id: id}
		updated := edit.reconcile(current, &review)
		affected = append(affected, review)
		if updated.before == updated.after {
			delete(next.view.preferences, id)
		} else {
			next.view.preferences[id] = updated
		}
	}
	slices.SortFunc(affected, func(a, b modelOptionReview) int { return strings.Compare(a.id, b.id) })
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
		labels := make([]string, len(affected))
		for i, review := range affected {
			labels[i] = review.summary()
		}
		s := &core.Sheet{Title: title, Submit: "应用到草稿", Back: true, Transient: true, Body: func(c *ui.Context) {
			widgets.Paragraph(c, "以下模型的设置已在其他窗口修改。应用后，冲突项采用已保存的值，保留其他草稿修改和拉取预览。")
			modelReviewList(c, labels)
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
