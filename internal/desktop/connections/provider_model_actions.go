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
	if *e.search != "" || e.list.filter != "" || len(shown) != len(p.AllModels) {
		scope = "筛选结果"
	}
	if menu.Item(i18n.F("启用%s (%d)", i18n.T(scope), len(batch.enable))).Disabled(len(batch.enable) == 0).Chosen() {
		e.toggleModels(batch.enable, true)
	}
	if menu.Item(i18n.F("停用%s (%d)", i18n.T(scope), len(batch.disable))).Disabled(len(batch.disable) == 0).Chosen() {
		e.toggleModels(batch.disable, false)
	}
	menu.Separator()
	if menu.Item(i18n.F("测试已选模型 (%d)", len(batch.test))).Disabled(e.busy || e.creating == nil && !e.info.Ready || len(batch.test) == 0).Chosen() {
		if e.creating != nil {
			e.testDraftBatch(batch.test)
		} else {
			e.confirmModelTests(e.info, batch.test, nil, true)
		}
	}
	if len(e.tests) > 0 && menu.Item(i18n.T("清除测试结果")).Chosen() {
		e.tests = nil
	}
	menu.Separator()
	if len(p.AllModels) > 0 {
		if n := e.mediaCount(); n > 0 && menu.Item(i18n.F("非聊天模型 (%d)", n)).Chosen() {
			e.editMedia()
		}
	}
	if menu.Item(i18n.T("匹配规则")).Chosen() {
		e.batchEdit()
	}
	menu.Submenu(i18n.T("在客户端列表中"), func(sub *ui.Menu) {
		for _, opt := range modelListings {
			if sub.Item(i18n.T(opt.Name)).Checked(opt.Value == p.listing).Chosen() && p.listing != opt.Value {
				next := e.draft.clone()
				next.setListing(opt.Value)
				if e.creating != nil {
					e.draft = next
				} else {
					e.Host.ChangeAfter("", func() error { return next.save(e.Ctx) }, nil)
				}
			}
		}
	})
	if e.form != nil || p.refreshOnly || p.modelState == nil || p.modelState.listedAt.IsZero() {
		return
	}
	menu.Separator()
	if menu.Item(i18n.T("忘记已拉取列表")).Disabled(e.busy).Chosen() {
		e.Host.PromptSheet(&core.Sheet{Title: "忘记已拉取列表", Submit: "忘记", Body: func(c *ui.Context) {
			widgets.RawKeyValue(c, i18n.T("供应商"), p.Name)
			widgets.Paragraph(c, "仅移除这家供应商的拉取缓存。自选、匹配规则和单模型设置都会保留。可用模型可能变为内置列表，或需要重新拉取。")
		}, Apply: func(ctx context.Context) (string, error) { return "", p.forgetFetched(ctx) }, Success: func(string) { e.Tell("已移除模型列表缓存") }})
	}
}

// Rules never replace a hand-picked set. A legacy automatic inclusion
// policy remains active until the user explicitly disables it.
func (e modelEditor) batchEdit() {
	draft := e.draft
	view := draft.view
	initial := strings.Join(view.patterns, "\n")
	patterns := initial
	disable := false
	s := &core.Sheet{Title: "匹配规则", Back: true}
	s.Dirty = func() bool { return patterns != initial || disable }
	change := func(next *providerModelDraft) error {
		if disable {
			next.disableAuto = true
		}
		if patterns == initial {
			return nil
		}
		return next.setRules(strings.Split(patterns, "\n"))
	}
	var preview *providerModelDraft
	var last, problem string
	s.Validate = func() string {
		if preview == nil || last != patterns {
			last, preview = patterns, draft.clone()
			problem = core.ErrorText(change(preview))
		}
		return problem
	}
	s.Body = func(c *ui.Context) {
		widgets.Area(c, "自动匹配条件   /   如 gpt-*、free:* 或 re:^claude-.*", &patterns, 110)
		if s.Validate() == "" {
			var matches []string
			for _, m := range preview.view.AllModels {
				if preview.view.matched[m.ID] {
					matches = append(matches, m.ID)
				}
			}
			widgets.KeyValue(c, "自动匹配", fmt.Sprint(len(matches)))
			if len(matches) > 0 {
				modelReviewList(c, matches)
			}
			view.explainPolicyChange(c, preview.view.Mode)
			if e.creating == nil {
				s.Submit = ""
				if preview.view.Mode == "none" && view.Mode != "none" {
					s.Submit = "停止提供全部模型"
				}
			}
		}
		if auto := view.modelState.auto; len(auto) > 0 {
			widgets.RawKeyValue(c, i18n.T("自动加入"), strings.Join(auto, ", "))
			widgets.Checked(c, "关闭自动加入", &disable)
		}
	}
	e.applyModelSheet(s, change)
	e.Host.PromptSheet(s)
}

// Testing a draft must never publish it to the gateway. Keep the creation
// form on the sheet stack while the cancellable request is in flight.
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
				if !recorded && client == "" && e.creating == nil && e.activeModels == e.providerModelPanel {
					e.recordTests(result)
					recorded = true
				}
				widgets.RawKeyValue(c, selected, result[0].summary)
			}}, ctx.Err()
		})
	}})
}
