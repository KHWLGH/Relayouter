package connections

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

// KeyList retains duplicate rows. TestEveryKey uses KeysOn, which tests
// each enabled key only once. Keep the row number for identical masks.
func (p ProviderInfo) modelTestKeys() []widgets.NamedValue {
	var keys []widgets.NamedValue
	seen := make(map[string]bool)
	for i, k := range p.Keys {
		if !k.On || k.ID == "" || seen[k.ID] {
			continue
		}
		seen[k.ID] = true
		label := i18n.F("密钥 %02d  %s", i+1, k.Masked)
		keys = append(keys, widgets.NamedValue{Value: k.ID, Name: label})
	}
	return keys
}

// Keep the raw account ID out of accessibility keys, even when names are
// revealed. Resolve the index only after checking the same account snapshot.
func (p ProviderInfo) modelTestAccounts(reveal bool) []widgets.NamedValue {
	var out []widgets.NamedValue
	for i, a := range p.accounts {
		if a.User == "" || !a.On || a.Paused || a.Lapsed != "" {
			continue
		}
		out = append(out, widgets.NamedValue{Value: fmt.Sprintf("account-%d", i), Name: accountLabel(p.ID, a.User, p.aliases[a.User], reveal)})
	}
	return out
}

// The header opens the picker. Row and batch actions pass the exact IDs
// to test without losing the full selection needed to disable a failed model.
func (d *Manager) testProviderModels(p ProviderInfo, ids []string) {
	d.confirmModelTests(p, ids, nil, ids == nil || len(ids) > 1)
}

func (d *Manager) confirmModelTests(p ProviderInfo, ids []string, draft *draftModelChecks, batch bool) {
	keys := p.modelTestKeys()
	pickLabel := "测试密钥"
	if p.login != "" {
		keys = p.modelTestAccounts(d.Options.RevealAccounts)
		pickLabel = "测试账号"
	}
	var models []widgets.NamedValue
	var full []string
	if ids == nil {
		if len(p.Models) == 0 {
			return
		}
		full = modelIDs(p.Models)
		ids = full
		if len(full) > 1 {
			models = append([]widgets.NamedValue{{Name: i18n.F("测试已选模型 (%d)", len(full))}}, widgets.Values(full)...)
		}
	}
	pick := ""
	// Magpie tests the batch on every enabled key. The matrix size is
	// shown before any request, and "Automatic" remains available.
	if batch && len(keys) > 1 && p.login == "" {
		pick = "*"
	}
	title := "测试模型"
	if len(ids) > 1 && len(models) == 0 {
		title = fmt.Sprintf("测试 %d 个已选模型", len(ids))
	}
	choices := []widgets.NamedValue{{Name: "自动选择"}}
	all, scope := "全部启用密钥 (%d)", "模型 × 密钥"
	if p.login != "" {
		all, scope = "全部启用账号 (%d)", "模型 × 账号"
	}
	choices = append(choices, widgets.NamedValue{Value: "*", Name: i18n.F(all, len(keys))})
	choices = append(choices, keys...)
	d.Host.PromptSheet(&core.Sheet{
		Title: title, Submit: "发送测试", Transient: draft != nil, Back: draft != nil,
		Body: func(c *ui.Context) {
			if draft != nil {
				widgets.Paragraph(c, "按当前草稿的模型和协议测试，不保存修改。")
			}
			widgets.KeyValue(c, "供应商", p.Name)
			widgets.KeyValue(c, "服务地址", p.DisplayHost())
			if len(models) != 0 {
				widgets.Row(c, 44).Gap(12).Children(func() {
					widgets.Label(c, "选择模型", 14, widgets.Body)
					label, current := models[0].Name, ""
					if len(ids) == 1 {
						label, current = ids[0], ids[0]
					}
					widgets.Flex(widgets.PickModel(c, "测试目标模型", "model", label, current, models, func(id string) {
						if id == "" {
							ids = full
						} else {
							ids = []string{id}
						}
					}))
				})
			}
			if len(keys) > 1 {
				widgets.Row(c, 44).Gap(12).Children(func() {
					widgets.Label(c, "测试范围", 14, widgets.Body)
					widgets.Flex(widgets.SelectValue(c, pickLabel, pick, choices, func(v string) { pick = v }))
				})
			}
			if pick == "*" {
				widgets.KeyValue(c, scope, fmt.Sprintf("%d × %d = %d 组", len(ids), len(keys), len(ids)*len(keys)))
			} else if len(ids) > 1 {
				widgets.KeyValue(c, "测试范围", i18n.F("测试已选模型 (%d)", len(ids)))
			}
			widgets.Paragraph(c, "测试会发送实际请求，可能产生用量费用。关闭面板可取消。")
			if len(models) == 0 {
				modelReviewList(c, ids)
			}
		},
		SubmitLocal: func() {
			selected, targets := pick, slices.Clone(ids)
			d.Host.Prepare(fmt.Sprintf("正在测试 %d 个模型", len(targets)), func(ctx context.Context) (*core.Sheet, error) {
				if draft != nil {
					checks, err := draft.run(ctx, p, targets, selected)
					if err != nil {
						return nil, err
					}
					return d.modelResults(p, checks, draft), ctx.Err()
				}
				checks, err := p.checkModelsOn(ctx, targets, selected)
				if err != nil {
					return nil, err
				}
				return d.modelCheckResults(p, checks), ctx.Err()
			})
		},
	})
}

type modelCheck struct {
	id, summary             string
	key                     widgets.NamedValue
	failed, skipped, queued bool
}

func checkedModel(r provider.Result) modelCheck {
	check := modelCheck{id: r.Model, failed: !r.OK}
	switch {
	case !r.OK:
		// Never render a response body or a provider's echoed headers.
		check.summary = keyProblem(r.Status, "", r.Error)
	case r.Queued != "":
		check.queued = true
		check.summary = "已排队"
	default:
		check.summary = "可用"
		if r.Status != 0 {
			check.summary += fmt.Sprintf("，HTTP %d", r.Status)
		}
	}
	if r.Protocol != "" {
		check.summary += "，" + string(r.Protocol)
	}
	if r.Millis > 0 {
		check.summary += "，" + widgets.Seconds(r.Millis)
	}
	return check
}

func (p ProviderInfo) checkModels(ctx context.Context, ids []string) ([]modelCheck, error) {
	return p.checkModelsOn(ctx, ids, "")
}

func (p ProviderInfo) checkModelsOn(ctx context.Context, ids []string, pick string) ([]modelCheck, error) {
	live, err := p.currentModels(ctx)
	if err != nil {
		return nil, err
	}
	checks, err := p.runModelChecks(ctx, live, ids, pick, nil)
	if err != nil {
		return nil, err
	}
	if _, err = p.currentModels(ctx); err != nil {
		return nil, err
	}
	return checks, nil
}

func (p ProviderInfo) runModelChecks(ctx context.Context, live *provider.Provider, ids []string, pick string, base *ProviderInfo) ([]modelCheck, error) {
	if !live.On() || len(ids) == 0 {
		return nil, core.ErrChanged
	}
	if live.ModelTest() != "" {
		return nil, errors.New("此供应商不支持逐个模型发送测试请求")
	}
	keys := []widgets.NamedValue{{}} // one routed request per model
	var users []string
	if pick != "" && live.Account != nil {
		options := p.modelTestAccounts(false)
		if len(options) < 2 {
			return nil, core.ErrChanged
		}
		keys = nil
		active := live.TestPicks()
		for _, opt := range options {
			if pick != "*" && opt.Value != pick {
				continue
			}
			var pos int
			if _, err := fmt.Sscanf(opt.Value, "account-%d", &pos); err != nil || pos < 0 || pos >= len(p.accounts) {
				return nil, core.ErrChanged
			}
			user := p.accounts[pos].User
			if !slices.ContainsFunc(active, func(k provider.TestPick) bool { return k.ID == user && !k.Off }) {
				return nil, core.ErrChanged
			}
			users = append(users, user)
			keys = append(keys, opt)
		}
		if len(keys) == 0 {
			return nil, core.ErrChanged
		}
	} else if pick != "" {
		keys = p.modelTestKeys()
		if live.Account != nil || len(keys) < 2 {
			return nil, core.ErrChanged
		}
		if pick != "*" {
			i := slices.IndexFunc(keys, func(k widgets.NamedValue) bool { return k.Value == pick })
			if i < 0 {
				return nil, core.ErrChanged
			}
			keys = keys[i : i+1]
		}
	}
	var ask []string
	var checks []modelCheck
	skip := func(id, reason string) {
		for _, k := range keys {
			checks = append(checks, modelCheck{id: id, key: k, skipped: true, summary: reason})
		}
	}
	disabled := provider.DisabledPattern()
	for _, id := range ids {
		if !p.Allowed[id] {
			return nil, core.ErrChanged
		}
		switch {
		case p.media.skipChatTest(id) || base != nil && base.media.skipChatTest(id):
			skip(id, "已跳过非聊天模型，请在「非聊天模型」中查看可用的测试")
		case live.DecidesModel(id) && pick != "":
			// System One is dispatched before the runtime reads TestOn.
			skip(id, "已跳过，决策接口不支持指定密钥")
		case live.Decides() && !live.AsksDecideModels() && live.DecidesModel(id):
			skip(id, "已跳过，决策接口不支持单独测试")
		case disabled(live.ID, id) != "":
			skip(id, "已跳过，已在本机禁用")
		default:
			ask = append(ask, id)
		}
	}
	// TestModels limits concurrent requests, but creates a goroutine per
	// model. Bound the pending work too, and let dismissal cancel the run.
	run, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	for group := range slices.Chunk(ask, min(32, max(1, 256/len(keys)))) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if run.Err() != nil {
			for _, id := range group {
				skip(id, "已跳过，批量测试超时")
			}
			continue
		}
		if len(users) > 0 {
			batch, err := probeAccountModels(run, live, users, keys, group)
			if err != nil {
				return nil, err
			}
			checks = append(checks, batch...)
		} else {
			batch, err := probeModelGroup(run, live, keys, group)
			if err != nil {
				return nil, err
			}
			checks = append(checks, batch...)
		}
	}
	return checks, ctx.Err()
}

// Account identifiers live only on the worker. Keep even skipped tests
// scoped to the account, never eligible for a provider-wide deselection.
func probeAccountModels(ctx context.Context, tester modelTester, users []string, accounts []widgets.NamedValue, ids []string) ([]modelCheck, error) {
	if len(users) != len(accounts) || len(users) == 0 {
		return nil, core.ErrChanged
	}
	checks := make([]modelCheck, len(ids)*len(accounts))
	for i, user := range users {
		if ctx.Err() != nil {
			for j, id := range ids {
				checks[j*len(users)+i] = modelCheck{id: id, key: accounts[i], skipped: true, summary: "已跳过，批量测试超时"}
			}
			continue
		}
		batch, err := probeModelGroup(provider.TestOn(ctx, user), tester, []widgets.NamedValue{{}}, ids)
		if err != nil {
			return nil, err
		}
		for j, result := range batch {
			result.key = accounts[i]
			checks[j*len(users)+i] = result
		}
	}
	return checks, nil
}

type modelTester interface {
	TestModels(context.Context, []string) []provider.Result
	TestEveryKey(context.Context, []string) []provider.KeyTest
}

func probeModelGroup(ctx context.Context, tester modelTester, keys []widgets.NamedValue, ids []string) ([]modelCheck, error) {
	byKey := make(map[string][]provider.Result, len(keys))
	if len(keys) == 1 {
		k := keys[0].Value
		if k != "" {
			ctx = provider.TestOn(ctx, k)
		}
		byKey[k] = tester.TestModels(ctx, ids)
	} else {
		for _, result := range tester.TestEveryKey(ctx, ids) {
			byKey[result.ID] = result.Results
		}
	}
	if len(byKey) != len(keys) {
		return nil, core.ErrChanged
	}
	checks := make([]modelCheck, 0, len(keys)*len(ids))
	for i, id := range ids {
		for _, key := range keys {
			results := byKey[key.Value]
			if len(results) != len(ids) {
				return nil, core.ErrChanged
			}
			r := results[i]
			check := checkedModel(r)
			check.id, check.key = id, key
			switch {
			case len(keys) > 1 && i > 0 && !results[0].OK && results[0].Status == 401:
				// TestEveryKey copies a refused key's first 401 to the rest.
				check.failed, check.skipped = false, true
				check.summary = "已跳过，此密钥首次认证失败 (HTTP 401)"
			case ctx.Err() != nil && !r.OK && r.Status == 0:
				check.failed, check.skipped = false, true
				check.summary = "批量测试超时，未完成"
			}
			checks = append(checks, check)
		}
	}
	return checks, nil
}

func (d *Manager) modelCheckResults(p ProviderInfo, checks []modelCheck) *core.Sheet {
	return d.modelResults(p, checks, nil)
}

func (d *Manager) modelResults(p ProviderInfo, checks []modelCheck, draft *draftModelChecks) *core.Sheet {
	title := "模型测试结果"
	all, filter := "全部密钥", "筛选测试密钥"
	if p.login != "" {
		all, filter = "全部账号", "筛选测试账号"
	}
	options := []widgets.NamedValue{{Name: all}}
	seen := make(map[string]bool)
	for _, r := range checks {
		if r.key.Value != "" && !seen[r.key.Value] {
			title = "模型 × 密钥测试结果"
			if p.login != "" {
				title = "模型 × 账号测试结果"
			}
			seen[r.key.Value] = true
			options = append(options, r.key)
		}
	}
	var filtered, failed []modelCheck
	var removable []string
	var selected, summary string
	onlyFailed := false
	selectKey := func(id string) {
		selected = id
		filtered, failed = checks, nil
		if selected != "" {
			filtered = nil
		}
		skipped, queued := 0, 0
		removable = nil
		for _, r := range checks {
			if selected != "" {
				if r.key.Value != selected {
					continue
				}
				filtered = append(filtered, r)
			}
			if r.skipped {
				skipped++
			} else if r.queued {
				queued++
			} else if r.failed {
				failed = append(failed, r)
				// A failed key says nothing about the other keys' access.
				if len(options) == 1 && !p.accountAdded[r.id] && !p.matched[r.id] {
					removable = append(removable, r.id)
				}
			}
		}
		if len(failed) == 0 {
			onlyFailed = false
		}
		summary = i18n.F("可用 %d   失败 %d   跳过 %d", len(filtered)-len(failed)-skipped-queued, len(failed), skipped)
		if queued > 0 {
			summary += "   " + i18n.F("排队 %d", queued)
		}
	}
	selectKey("")
	reported := false
	return &core.Sheet{Title: title, Transient: draft != nil, Back: draft != nil, FullBody: func(c *ui.Context) {
		// The results are prepared in a worker. Record them on the UI
		// thread, once, only against the same provider snapshot.
		panel := d.modelPanels[p.ID]
		if !reported && draft != nil {
			if draft.panel.draft == draft.original && draft.original.revision == draft.snapshot.revision {
				draft.panel.recordTests(checks)
			}
			reported = true
		}
		if !reported {
			if panel == nil && p.modelState != nil && len(options) == 1 && d.Providers.Data != nil && d.Providers.Data.Sources[p.ID].modelState == p.modelState {
				panel = d.modelPanel(p)
			}
			if panel != nil && panel.source == p.modelState {
				panel.recordTests(checks)
			}
			reported = true
		}
		if len(options) > 2 {
			widgets.SelectValue(c, filter, selected, options, selectKey).FillWidth().MarginTop(10)
		}
		widgets.Row(c, 48).Gap(6).Children(func() {
			widgets.RawTip(c, widgets.Flex(widgets.RawLabel(c, summary, 14, widgets.Ink)), summary)
			if len(failed) > 0 {
				widgets.Segment(c, "仅看失败模型", "仅看失败", onlyFailed, func() { onlyFailed = !onlyFailed })
			}
		})
		widgets.Rule(c)
		rows := filtered
		if onlyFailed {
			rows = failed
		}
		widgets.List(c.Key(fmt.Sprint(selected, onlyFailed)), nil, len(rows), func(i int) {
			r := rows[i]
			ui.Column(c.Key(r.key.Value + "/" + r.id)).FillWidth().Height(51).Justify(ui.Center).Gap(4).Children(func() {
				widgets.Row(c, 20).Gap(8).Children(func() {
					widgets.Tip(c, widgets.Flex(widgets.Label(c, r.id, 14, widgets.Ink)).FontWeight(600).TruncateMiddle(), r.id)
					if r.key.Value != "" {
						widgets.Tip(c, widgets.Label(c, r.key.Name, 13, widgets.Body).MaxWidth(180), r.key.Name)
					}
				})
				widgets.Tip(c, widgets.Label(c, r.summary, 13, widgets.Body), r.summary)
			})
			widgets.Rule(c)
		})
		widgets.Rule(c)
		widgets.Row(c, 58).Gap(8).Justify(ui.End).Children(func() {
			if draft == nil && len(removable) > 0 && (panel == nil || !panel.pending()) {
				widgets.Button(c, fmt.Sprintf("停用失败模型 (%d)", len(removable)), false, func() {
					d.confirmModelBatch(p, removable, false, len(failed)-len(removable))
				})
			}
			widgets.Button(c, "完成", true, func() {
				if draft != nil {
					d.Host.PromptSheet(draft.form)
				} else {
					d.Host.PromptSheet(nil)
				}
			})
		})
	}}
}

func (p *providerModelPanel) recordTests(checks []modelCheck) {
	for _, result := range checks {
		// A failed individual account or key is not a failed model.
		if result.key.Value != "" {
			continue
		}
		if result.skipped {
			delete(p.tests, result.id)
			continue
		}
		if p.tests == nil {
			p.tests = make(map[string]modelCheck)
		}
		p.tests[result.id] = result
	}
}

func (p *providerModelPanel) failedPicks() []string {
	view := p.draft.view
	var failed []string
	for id, result := range p.tests {
		if result.failed && !result.queued && view.Allowed[id] && !view.matched[id] && !view.accountAdded[id] {
			failed = append(failed, id)
		}
	}
	return failed
}
