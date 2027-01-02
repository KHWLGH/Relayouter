package connections

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (e modelEditor) batchMenu(menu *ui.Menu, shown []widgets.Item) {
	p := e.draft.view
	batch := p.modelBatch(shown)
	scope := "全部"
	if *e.search != "" || e.list.filter != "" {
		scope = "筛选结果"
	}
	if menu.Item(i18n.F("启用%s (%d)", i18n.T(scope), len(batch.enable))).Disabled(len(batch.enable) == 0).Chosen() {
		e.chips.revealed = true
		e.draft.toggle(batch.enable, true)
	}
	if menu.Item(i18n.F("停用%s (%d)", i18n.T(scope), len(batch.disable))).Disabled(len(batch.disable) == 0).Chosen() {
		e.draft.toggle(batch.disable, false)
	}
	if len(e.tests) > 0 {
		failed := e.failedPicks()
		if menu.Item(i18n.T("只选可用")).Disabled(len(failed) == 0).Chosen() {
			e.draft.toggle(failed, false)
		}
		if menu.Item(i18n.T("清除测试结果")).Chosen() {
			e.tests = nil
		}
	}
	if menu.Item(i18n.T("批量编辑模型")).Chosen() {
		e.batchEdit()
	}
	if e.form == nil {
		menu.Separator()
		if menu.Item(i18n.F("测试已选模型 (%d)", len(batch.test))).Disabled(!e.info.Ready || len(batch.test) == 0 || e.pending()).Chosen() {
			e.testProviderModels(e.info, batch.test)
		}
	}
}

// Keep explicit IDs separate from rules. In particular a comma in a
// regular expression is not a delimiter, and clearing IDs preserves rules.
func (e modelEditor) batchEdit() {
	view := e.draft.view
	sel := e.draft.selection
	if view.Mode != "selected" && len(sel.Picks)+len(sel.Rules)+len(sel.Away) == 0 {
		sel.Picks = modelIDs(view.Models)
	}
	ids, patterns := strings.Join(sel.Picks, "\n"), strings.Join(sel.Rules, "\n")
	oldIDs, oldPatterns := ids, patterns
	shown := e.list.rows(view, *e.search)
	candidates := view.modelBatch(shown).enable
	s := &core.Sheet{Title: "批量编辑模型", Back: true, Transient: true, Submit: "应用到草稿"}
	s.Dirty = func() bool { return ids != oldIDs || patterns != oldPatterns }
	var lastIDs, lastPatterns string
	var next *providerModelDraft
	var problem string
	compute := func() string {
		if next == nil || ids != lastIDs || patterns != lastPatterns {
			lastIDs, lastPatterns = ids, patterns
			next = e.draft.clone()
			problem = core.ErrorText(next.replace(widgets.SplitList(ids), strings.Split(patterns, "\n")))
		}
		return problem
	}
	s.Validate = compute
	s.Body = func(c *ui.Context) {
		widgets.Paragraph(c, "手动选择和自动匹配分别保留。清空两项将停止提供模型。")
		widgets.Row(c, 37).Gap(6).Children(func() {
			widgets.Button(c, i18n.F("追加筛选结果 (%d)", len(candidates)), false, func() {
				ids = strings.Join(widgets.SplitList(ids+"\n"+strings.Join(candidates, "\n")), "\n")
			}).Disabled(len(candidates) == 0)
			widgets.Button(c, "清空", false, func() { ids = "" }).Label(i18n.T("清空模型 ID"))
		})
		widgets.Area(c, "模型 ID", &ids, 123)
		widgets.Area(c, "自动匹配条件   /   如 gpt-*、free:* 或 re:^claude-.*", &patterns, 78)
		if compute() == "" {
			widgets.KeyValue(c, "自动匹配", fmt.Sprint(len(next.view.matched)))
			if len(next.view.matched) > 0 {
				var matches []string
				for _, m := range next.view.AllModels {
					if next.view.matched[m.ID] {
						matches = append(matches, m.ID)
					}
				}
				modelReviewList(c, matches)
			}
		}
	}
	s.SubmitLocal = func() {
		if compute() != "" {
			return
		}
		if s.Dirty() {
			e.draft = next
		}
		e.Host.PromptSheet(e.form)
	}
	e.Host.PromptSheet(s)
}

// Testing a draft must never publish it to the gateway. Keep the creation
// form on the sheet stack while the cancellable request is in flight.
func (e modelEditor) testDraft(id string) {
	var proposed *provider.Provider
	if e.creating != nil {
		p, err := e.creating.proposedProvider(false)
		if err != nil {
			e.issue(err)
			return
		}
		p.ID = ""
		proposed = &p
		e.form.Issue = ""
	}
	ids := modelIDs(e.draft.view.Models)
	if id == "" && len(ids) > 0 {
		id = ids[0]
	}
	if id == "" {
		return
	}
	if !slices.Contains(ids, id) {
		ids = append(ids, id)
	}
	e.Host.PromptSheet(&core.Sheet{Title: "测试模型", Submit: "发送测试", Back: true, Transient: true, Body: func(c *ui.Context) {
		widgets.PickModel(c, "测试目标模型", "model", id, id, widgets.Values(ids), func(v string) { id = v }).FillWidth()
		widgets.Paragraph(c, "测试会发送实际请求，可能产生用量费用。关闭面板可取消。")
	}, SubmitLocal: func() {
		selected, base := id, e.draft.base
		e.Host.Prepare("测试模型", func(ctx context.Context) (*core.Sheet, error) {
			p := proposed
			if p == nil {
				var err error
				p, err = base.currentModels(ctx)
				if err != nil {
					return nil, err
				}
			}
			if provider.DisabledPattern()(p.ID, selected) != "" || p.ModelTest() != "" || p.DecidesModel(selected) && !p.AsksDecideModels() {
				return nil, fmt.Errorf("此供应商不支持逐个模型发送测试请求")
			}
			run, cancel := context.WithTimeout(ctx, 40*time.Second)
			defer cancel()
			result, err := probeModelGroup(run, p, []widgets.NamedValue{{}}, []string{selected})
			if err != nil {
				return nil, err
			}
			recorded := false
			return &core.Sheet{Title: "模型测试结果", Back: true, Body: func(c *ui.Context) {
				if !recorded && e.creating == nil && e.modelPanels[base.ID] == e.providerModelPanel {
					e.recordTests(result)
					recorded = true
				}
				widgets.RawKeyValue(c, selected, result[0].summary)
			}}, ctx.Err()
		})
	}})
}
