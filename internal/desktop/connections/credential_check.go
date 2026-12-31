package connections

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

type keyCheck struct {
	at      time.Time
	failed  bool
	summary string
}

// A provider may echo the entire Authorization header, even for an
// unrecognizable key format. Keep only the status and a local explanation.
func keyProblem(status int, why, detail string) string {
	detail = strings.ToLower(detail)
	reason := "请求失败"
	switch {
	case why == "credit" || status == 402 || strings.Contains(detail, "insufficient balance"):
		reason = "余额不足"
	case why == "quota" || strings.Contains(detail, "insufficient_quota"):
		reason = "额度已用尽"
	case why == "rate" || status == 429:
		reason = "请求受限"
	case why == "auth" || status == 401:
		reason = "密钥认证失败"
	case why == "verify":
		reason = "需要验证账号"
	case why == "refused":
		reason = "上游安全策略拒绝"
	case why == "proxy":
		reason = "无法连接代理"
	case why == "slow":
		reason = "上游响应过慢"
	case why == "suspended" || why == "restricted":
		reason = "上游账号受限"
	case why == "overloaded":
		reason = "上游繁忙"
	case status == 403:
		reason = "没有访问权限"
	case status == 404 || strings.Contains(detail, "no key that's on sees this model"):
		reason = "模型或接口不可用"
	case strings.Contains(detail, "disabled in magpie"):
		reason = "模型已停用"
	case status == 408 || status == 504 || strings.Contains(detail, "timeout") || strings.Contains(detail, "deadline exceeded"):
		reason = "请求超时"
	case status >= 500:
		reason = "上游服务异常"
	case strings.Contains(detail, "connection refused") || strings.Contains(detail, "no such host"):
		reason = "无法连接上游"
	}
	if status != 0 {
		return fmt.Sprintf("HTTP %d（%s）", status, reason)
	}
	return reason
}

// A later successful request clears a stale failed test. Canceled requests
// say nothing about the key. The editor still links to the failure history.
func recentKeyOutcomes(page *stats.Page, id string) map[string]keyCheck {
	if page == nil {
		return nil
	}
	latest := map[string]keyCheck{}
	for _, p := range []*stats.Page{page, page.Through} {
		if p == nil {
			continue
		}
		for _, r := range p.Rows {
			if r.Provider != id || r.UpstreamKey == "" || r.Remote || r.Status == "取消" ||
				r.Source != "" && r.Source != usage.SourceGateway {
				continue
			}
			old := latest[r.UpstreamKey]
			if old.at.After(r.At) || old.at.Equal(r.At) && old.failed {
				continue
			}
			switch {
			case r.FailedTry || r.Code >= 400 || r.Status == "失败" || r.Status == "拒绝" || r.Status == "限流":
				latest[r.UpstreamKey] = keyCheck{at: r.At, failed: true, summary: "最近失败 " + keyFailureText(r)}
			case r.Status == "成功" || r.Status == "重试成功" || r.Status == "" && r.Code >= 200 && r.Code < 300:
				latest[r.UpstreamKey] = keyCheck{at: r.At}
			}
		}
	}
	return latest
}

func failedKeyQuery(id, ref string) stats.Query {
	return stats.Query{Period: usage.All, Computer: usage.ThisComputer, Source: usage.SourceGateway,
		Provider: id, UpstreamKey: stats.SessionID("provider", ref), Outcome: "failed"}
}

func keyFailureText(r stats.Request) string {
	return keyProblem(r.Code, r.Reason, "") + "，" + r.At.Local().Format("01/02 15:04")
}

// One scoped lookup when the editor opens reaches failures outside the
// current overview, without querying the index for every row in a list.
func (d *Manager) keyFailureLink(c *ui.Context, q stats.Query, history *core.Dataset[stats.Page], canLeave func() bool) {
	note := "暂无失败记录"
	switch {
	case history.Busy:
		note = "正在读取…"
	case history.Issue != "":
		note = "读取失败，请刷新"
	case history.Data != nil && len(history.Data.Rows) > 0:
		note = keyFailureText(history.Data.Rows[0])
	case history.Data == nil:
		note = "查看失败请求"
	}
	widgets.LinkRow(c, "最后错误", note, func() {
		if canLeave() {
			d.Host.PromptSheet(nil)
			d.Host.Requests(q)
		}
	})
}

// Take one snapshot for the list. A model-specific refusal must not
// appear to put the entire key on cooldown.
func liveKeyIssues(id string) map[string]string {
	issues := make(map[string]string)
	add := func(ref, reason string) {
		base, _, modelOnly := strings.Cut(ref, "/")
		if modelOnly {
			if issues[base] != "" {
				return
			}
			reason = "部分模型 " + reason
		}
		issues[base] = reason
	}
	for _, h := range gateway.ConversationHoldsUnder(id) {
		add(h.Key, "部分会话 "+keyProblem(h.Status, h.Why, h.Error))
	}
	for _, n := range gateway.LimitNoticesUnder(id) {
		if n.Rate {
			n.Why = "rate"
		}
		add(n.Key, keyProblem(n.Status, n.Why, n.Error))
	}
	for _, r := range gateway.RestsUnder(id) {
		if r.Rate {
			r.Why = "rate"
		} else if r.By == "overloaded" {
			r.Why = r.By
		}
		add(r.Key, keyProblem(r.Status, r.Why, r.Error)+"，暂停至 "+r.Until.Local().Format("01/02 15:04"))
	}
	return issues
}

func (v *credentialList) keyStatus(p ProviderInfo, k provider.KeyInfo) keyCheck {
	if k.On {
		// Magpie uses a bare provider ID when only one key is enabled.
		ref := p.ID
		if v.enabled > 1 {
			ref += "#" + k.ID
		}
		if note := v.issues[ref]; note != "" {
			return keyCheck{failed: true, summary: note}
		}
	}
	check := v.checks[k.ID]
	last := v.recent[stats.SessionID("provider", k.ID)]
	if last.at.After(check.at) || last.at.Equal(check.at) && last.failed {
		return last
	}
	return check
}

func keyCheckTargets(p ProviderInfo, ref string) []provider.KeyInfo {
	var keys []provider.KeyInfo
	for _, k := range p.Keys {
		if ref == "" && k.On || ref != "" && k.ID == ref {
			keys = append(keys, k)
		}
	}
	return keys
}

func checkUpstreamKeys(ctx context.Context, client magpieapi.Client, p ProviderInfo, keys []provider.KeyInfo, model string) (map[string]keyCheck, error) {
	// Magpie treats a multi-key test as "every enabled key". Pin a filtered
	// subset one request at a time and recheck the configuration between calls.
	if len(keys) > 1 && !slices.EqualFunc(keys, keyCheckTargets(p, ""), sameKey) {
		checks := make(map[string]keyCheck, len(keys))
		for _, key := range keys {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			one, err := runKeyTest(ctx, client, p, []provider.KeyInfo{key}, model)
			if err != nil {
				return nil, err
			}
			checks[key.ID] = one[key.ID]
		}
		return checks, nil
	}
	return runKeyTest(ctx, client, p, keys, model)
}

func runKeyTest(ctx context.Context, client magpieapi.Client, p ProviderInfo, keys []provider.KeyInfo, model string) (map[string]keyCheck, error) {
	if err := currentKeyList(p); err != nil {
		return nil, err
	}
	refs := make([]string, len(keys))
	for i, k := range keys {
		refs[i] = k.ID
	}
	results, err := client.TestProviderKeys(ctx, p.ID, model, refs)
	checkedAt := time.Now()
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, errors.New("密钥测试超时")
		}
		return nil, err
	}
	if err := currentKeyList(p); err != nil {
		return nil, err
	}
	checks := make(map[string]keyCheck, len(results))
	for _, k := range keys {
		r := results[k.ID]
		if r.Account != "" && r.Account != k.Shown() {
			return nil, core.ErrChanged
		}
		text := "可用"
		if !r.OK {
			text = "测试失败 " + keyProblem(r.Status, "", r.Error)
		} else if r.Queued != "" {
			text = "已排队"
		} else if r.Status != 0 {
			text += fmt.Sprintf("，HTTP %d", r.Status)
		}
		if r.Millis > 0 {
			text += "，" + widgets.Seconds(r.Millis)
		}
		checks[k.ID] = keyCheck{at: checkedAt, failed: !r.OK, summary: text + "，" + model}
	}
	return checks, ctx.Err()
}

func (v *credentialList) testTargets(p ProviderInfo, ref string) []provider.KeyInfo {
	if ref != "" || v.query == "" {
		return keyCheckTargets(p, ref)
	}
	var keys []provider.KeyInfo
	for i, k := range p.Keys {
		if k.On && keyMatches(v.query, keyForDisplay(k, i), v.keyStatus(p, k).summary) {
			keys = append(keys, k)
		}
	}
	return keys
}

func (d *Manager) testUpstreamKeys(p ProviderInfo, ref string, v *credentialList) {
	v.hide()
	keys := v.testTargets(p, ref)
	if len(keys) == 0 {
		d.Tell("没有可测试的密钥")
		return
	}
	models := p.Models
	if len(models) == 0 {
		models = p.AllModels
	}
	names := modelIDs(models)
	model := ""
	if len(names) > 0 {
		model = names[0]
	}
	s := &core.Sheet{Title: "测试上游密钥", Submit: "发送测试"}
	s.Body = func(c *ui.Context) {
		widgets.KeyValue(c, p.Name, p.DisplayHost())
		if ref == "" && v.query != "" {
			widgets.KeyValue(c, "仅测试匹配结果", fmt.Sprintf("已启用的 %d 把密钥", len(keys)))
		} else if ref == "" {
			widgets.KeyValue(c, "逐把测试", fmt.Sprintf("已启用的 %d 把密钥", len(keys)))
		} else {
			widgets.KeyValue(c, "仅测试此密钥", keys[0].Shown())
			if !keys[0].On {
				widgets.Paragraph(c, "本次仅发送测试请求，密钥仍处于停用状态。")
			}
		}
		if len(names) == 0 {
			widgets.Input(c, "模型 ID", "输入供应商的模型 ID", &model)
		} else {
			widgets.Choice(c, "模型", &model, names)
		}
		ui.Box(c).Height(14)
		widgets.Paragraph(c, "Magpie 会向供应商发送实际测试请求，可能产生用量费用。")
	}
	s.SubmitLocal = func() {
		model = strings.TrimSpace(model)
		if model == "" {
			s.Issue = "请输入模型 ID"
			return
		}
		catalog := d.Providers.Data
		d.Host.Prepare(fmt.Sprintf("正在测试 %d 把密钥", len(keys)), func(ctx context.Context) (*core.Sheet, error) {
			checks, err := checkUpstreamKeys(ctx, magpieapi.Local, p, keys, model)
			if err != nil {
				return nil, err
			}
			result := keyCheckSheet(keys, checks)
			result.Opened = func() {
				if v.catalog == nil || v.catalog != catalog || d.Providers.Data != catalog {
					result.Body = func(c *ui.Context) { widgets.Paragraph(c, core.ErrChanged.Error()) }
					return
				}
				if v.checks == nil {
					v.checks = map[string]keyCheck{}
				}
				for id, check := range checks {
					if !v.checks[id].at.After(check.at) {
						v.checks[id] = check
					}
				}
			}
			return result, nil
		})
	}
	d.Host.PromptSheet(s)
}

func keyCheckSheet(keys []provider.KeyInfo, checks map[string]keyCheck) *core.Sheet {
	passed := 0
	for _, check := range checks {
		if !check.failed {
			passed++
		}
	}
	return &core.Sheet{Title: "密钥测试结果", Body: func(c *ui.Context) {
		widgets.KeyValue(c, "可用", fmt.Sprintf("%d / %d", passed, len(keys)))
		widgets.Rule(c)
		for _, k := range keys {
			widgets.KeyValue(c, k.Shown(), k.Masked)
			widgets.Paragraph(c, checks[k.ID].summary)
			widgets.Rule(c)
		}
	}}
}
