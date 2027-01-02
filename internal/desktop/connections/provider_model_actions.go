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
	if e.draft.selection.Previous != nil && menu.Item(i18n.T("切换到上次自选")).Chosen() {
		e.draft.restorePrevious()
	}
	if menu.Item(i18n.T("批量编辑模型")).Chosen() {
		e.batchEdit()
	}
	if e.draft.hasSelection() && menu.Item(i18n.T("清空全部自选")).Disabled(e.busy).Chosen() {
		e.confirmClearPicks()
	}
	if e.form == nil {
		menu.Separator()
		if len(p.preferences) > 0 && menu.Item(i18n.T("核对外部修改")).Disabled(e.busy).Chosen() {
			e.reviewDraftOptions()
		}
		if !p.refreshOnly && p.modelState != nil && !p.modelState.listedAt.IsZero() && menu.Item(i18n.T("忘记已拉取列表")).Disabled(e.pending() || e.busy).Chosen() {
			e.Host.PromptSheet(&core.Sheet{Title: "忘记已拉取列表", Submit: "忘记", Body: func(c *ui.Context) {
				widgets.RawKeyValue(c, i18n.T("供应商"), p.Name)
				widgets.Paragraph(c, "仅移除这家供应商的拉取缓存。自选、匹配规则和单模型设置都会保留。可用模型可能变为内置列表，或需要重新拉取。")
			}, Apply: func(ctx context.Context) (string, error) { return "", p.forgetFetched(ctx) }, Success: func(string) { delete(e.modelPanels, p.ID); e.Tell("已移除模型列表缓存") }})
		}
	}
	if menu.Item(i18n.F("测试已选模型 (%d)", len(batch.test))).Disabled(e.busy || e.creating == nil && !e.info.Ready || len(batch.test) == 0).Chosen() {
		if e.creating != nil || e.pending() {
			e.testDraftBatch(batch.test)
		} else {
			e.confirmModelTests(e.info, batch.test, nil, true)
		}
	}
}

// A whole-selection clear includes rules and waiting picks. Save all
// three together as a separate, explicitly restorable selection.
func (e modelEditor) confirmClearPicks() {
	draft, rev := e.draft, e.draft.revision
	sel := draft.selection
	s := &core.Sheet{Title: "清空全部自选", Back: true, Transient: true, Submit: "确认清空"}
	s.Body = func(c *ui.Context) {
		widgets.KeyValue(c, "模型 ID", fmt.Sprint(len(sel.Picks)))
		widgets.KeyValue(c, "自动匹配条件", fmt.Sprint(len(sel.Rules)))
		widgets.KeyValue(c, "暂时下架", fmt.Sprint(len(sel.Away)))
		widgets.Paragraph(c, "保存后切换到「仅看用量」，筛选外的模型也会停用。单模型设置保留，可从「切换到上次自选」恢复原自选、规则和下架记录。")
	}
	s.SubmitLocal = func() {
		if e.draft != draft || draft.revision != rev {
			s.Issue = core.ErrChanged.Error()
			return
		}
		if strings.TrimSpace(e.input) != "" {
			e.parkedInput, e.input = e.input, ""
		}
		draft.trackPicks(nil)
		draft.selection = draft.fromOffer(false)
		draft.selected()
		e.Host.PromptSheet(e.form)
	}
	e.Host.PromptSheet(s)
}

// Keep explicit IDs separate from rules. In particular a comma in a
// regular expression is not a delimiter, and clearing IDs preserves rules.
func (e modelEditor) batchEdit() {
	draft, rev := e.draft, e.draft.revision
	view := draft.view
	sel := draft.selection
	if view.Mode != "selected" {
		sel = draft.fromOffer(true)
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
			next = draft.clone()
			next.selection = sel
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
		if e.draft != draft || draft.revision != rev {
			s.Issue = core.ErrChanged.Error()
			return
		}
		if compute() != "" {
			return
		}
		if s.Dirty() {
			if len(next.selection.Picks)+len(next.selection.Rules) == 0 && draft.hasSelection() {
				e.confirmClearPicks()
				return
			}
			e.draft = next
		}
		e.Host.PromptSheet(e.form)
	}
	e.Host.PromptSheet(s)
}

// Testing a draft must never publish it to the gateway. Keep the creation
// form on the sheet stack while the cancellable request is in flight.
func (e modelEditor) testDraft(id string) {
	if id == "" {
		e.testDraftBatch(nil)
		return
	}
	e.testDraftAs(id, "")
}

func (e modelEditor) testDraftAs(id, client string) {
	var proposed *provider.Provider
	if e.creating != nil {
		p, err := e.creating.proposedProvider(false)
		if err != nil {
			e.issue(err)
			return
		}
		if e.draft.fetched != nil && e.draft.newTarget != modelTargetDigest(&p) {
			e.issue(core.ErrChanged)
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
	title := "测试模型"
	for _, mode := range modelProbeClients {
		if mode.id == client {
			title = mode.label
		}
	}
	e.Host.PromptSheet(&core.Sheet{Title: title, Submit: "发送测试", Back: true, Transient: true, Body: func(c *ui.Context) {
		if client == "" {
			widgets.PickModel(c, "测试目标模型", "model", id, id, widgets.Values(ids), func(v string) { id = v }).FillWidth()
		} else {
			widgets.RawKeyValue(c, i18n.T("模型"), id)
			widgets.Paragraph(c, "测试将使用该客户端的请求格式和网关记录的客户端请求头。")
		}
		widgets.Paragraph(c, "测试会发送实际请求，可能产生用量费用。关闭面板可取消。")
	}, SubmitLocal: func() {
		selected, base, view := id, e.draft.base, e.draft.view
		if e.draft.view.media.skipChatTest(selected) || base.media.skipChatTest(selected) {
			e.Host.PromptSheet(&core.Sheet{Title: "测试模型", Back: true, Transient: true, Body: func(c *ui.Context) {
				widgets.Paragraph(c, "已跳过非聊天模型，请在「非聊天模型」中查看可用的测试")
			}})
			return
		}
		e.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
			p := proposed
			if p == nil {
				var err error
				p, err = base.currentModels(ctx)
				if err != nil {
					return nil, err
				}
			}
			p = view.probeTarget(p, selected)
			if provider.DisabledPattern()(p.ID, selected) != "" || p.ModelTest() != "" ||
				p.DecidesModel(selected) && (!p.AsksDecideModels() || client != "") || p.TestsAs(client) != "" {
				return nil, fmt.Errorf("此供应商不支持逐个模型发送测试请求")
			}
			run, cancel := context.WithTimeout(provider.TestAs(ctx, client), 40*time.Second)
			defer cancel()
			result, err := probeModelGroup(run, p, []widgets.NamedValue{{}}, []string{selected})
			if err != nil {
				return nil, err
			}
			recorded := false
			return &core.Sheet{Title: "模型测试结果", Back: true, Body: func(c *ui.Context) {
				if !recorded && client == "" && e.creating == nil && e.modelPanels[base.ID] == e.providerModelPanel {
					e.recordTests(result)
					recorded = true
				}
				widgets.RawKeyValue(c, selected, result[0].summary)
			}}, ctx.Err()
		})
	}})
}
