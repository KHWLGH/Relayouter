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
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

type servedTargets struct {
	users, levels []string
}

func servedTargetsFor(live *provider.Provider, id string) servedTargets {
	var targets servedTargets
	if live.Account == nil || !live.On() || live.ModelTest() != "" || live.DecidesModel(id) ||
		provider.DisabledPattern()(live.ID, id) != "" || mediaOutput(live.ModelKind(id)) {
		return targets
	}
	picks := live.TestPicks()
	for _, k := range picks {
		if !k.Off {
			targets.users = append(targets.users, k.ID)
		}
	}
	if picks == nil && live.Account.User != "" {
		targets.users = []string{live.Account.User}
	}
	if len(targets.users) == 1 && live.Account.Agent != "codex" {
		return servedTargets{}
	}
	targets.levels = live.Efforts(id)
	if kept := live.ModelEfforts()[id]; len(kept) > 0 {
		targets.levels = slices.DeleteFunc(slices.Clone(targets.levels), func(l string) bool { return !slices.Contains(kept, l) })
	}
	return targets
}

func (e modelEditor) checkServed(id string) {
	if e.Running == nil || e.Running.Server == nil {
		e.Host.PromptSheet(&core.Sheet{Title: "核对实际回答模型", Back: true, Body: func(c *ui.Context) {
			widgets.Paragraph(c, "核对实际回答模型需要运行中的内置网关。")
		}})
		return
	}
	server, p, reveal := e.Running.Server, e.info, e.Options.RevealAccounts
	e.Host.Prepare("核对实际回答模型", func(ctx context.Context) (*core.Sheet, error) {
		live, err := p.selectedModel(ctx, id)
		if err != nil {
			return nil, err
		}
		targets := servedTargetsFor(live, id)
		if len(targets.users) == 0 {
			return nil, core.ErrChanged
		}
		return e.servedSheet(id, targets, reveal, func(ctx context.Context, effort string, users []string) (gateway.ServedCheckResult, error) {
			current, err := p.selectedModel(ctx, id)
			if err != nil {
				return gateway.ServedCheckResult{}, err
			}
			now := servedTargetsFor(current, id)
			if !slices.Equal(now.users, targets.users) || !slices.Equal(now.levels, targets.levels) || len(users) == 0 {
				return gateway.ServedCheckResult{}, core.ErrChanged
			}
			run, cancel := context.WithTimeout(ctx, 3*time.Minute)
			defer cancel()
			result := server.CheckServed(run, p.ID, id, effort, users)
			return result, run.Err()
		}), ctx.Err()
	})
}

type servedRun func(context.Context, string, []string) (gateway.ServedCheckResult, error)

func (e modelEditor) servedSheet(id string, targets servedTargets, reveal bool, run servedRun) *core.Sheet {
	const title = "核对实际回答模型"
	selected := make([]bool, len(targets.users))
	labels := make(map[string]string, len(targets.users))
	for i, user := range targets.users {
		selected[i] = true
		labels[strings.ToLower(user)] = accountLabel(e.info.ID, user, e.info.aliases[user], reveal)
	}
	levels := []widgets.NamedValue{{Name: "默认"}}
	levels = append(levels, widgets.Values(targets.levels)...)
	effort := ""
	s := &core.Sheet{Title: title, Submit: "发送测试", Back: true, Transient: true}
	s.Validate = func() string {
		if !slices.Contains(selected, true) {
			return "请至少选择一个账号"
		}
		return ""
	}
	s.Body = func(c *ui.Context) {
		widgets.RawKeyValue(c, i18n.T("模型"), id)
		if len(levels) > 1 {
			widgets.SelectValue(c, "推理等级", effort, levels, func(v string) { effort = v }).FillWidth()
		}
		for i, user := range targets.users {
			ui.Checkbox(c.Key(i), &selected[i], labels[strings.ToLower(user)]).Height(32)
		}
		widgets.Paragraph(c, "每个所选账号会发送一次测试请求，可能产生费用。结果以服务端报告的模型为准。")
	}
	s.SubmitLocal = func() {
		if s.Problem() != "" {
			return
		}
		var users []string
		for i, on := range selected {
			if on {
				users = append(users, targets.users[i])
			}
		}
		level := effort
		e.Host.Prepare(title, func(ctx context.Context) (*core.Sheet, error) {
			result, err := run(ctx, level, users)
			if err != nil {
				return nil, err
			}
			if len(result.Accounts) == 0 {
				return nil, errors.New("没有可核对的账号，请刷新后重试")
			}
			return &core.Sheet{Title: title, Back: true, Transient: true, Submit: "返回", Body: func(c *ui.Context) {
				widgets.RawKeyValue(c, i18n.T("模型"), id)
				if level != "" {
					widgets.RawKeyValue(c, i18n.T("推理等级"), level)
				}
				for _, answer := range result.Accounts {
					widgets.Rule(c)
					widgets.RawKeyValue(c, labels[strings.ToLower(answer.Account)], servedSummary(answer, result.Lone))
					if result.Lone {
						continue
					}
					if answer.Millis > 0 {
						took := fmt.Sprintf("%d ms", answer.Millis)
						if answer.TPS > 0 {
							took += fmt.Sprintf(" · %.1f tokens/s", answer.TPS)
						}
						widgets.RawKeyValue(c, i18n.T("耗时"), took)
					}
					if answer.OthersTopP > 0 {
						widgets.RawKeyValue(c, "top_p", i18n.F("当前账号 %s，其他账号 %s", modelRate(answer.TopP), modelRate(answer.OthersTopP)))
					}
					switch answer.Unlike {
					case "slower":
						providerHint(c, "该账号回复较慢。仅凭速度无法确定实际使用的模型。")
					case "faster":
						providerHint(c, "该账号回复较快。仅凭速度无法确定实际使用的模型。")
					}
				}
			}, SubmitLocal: func() { e.Host.PromptSheet(s) }}, ctx.Err()
		})
	}
	return s
}

func servedSummary(answer gateway.ServedProbe, lone bool) string {
	// A raw failure can contain provider response text or account headers.
	switch {
	case answer.Wrong && !lone:
		return i18n.T("回答不符合核对要求")
	case !answer.OK && !answer.Wrong:
		return i18n.T("测试失败")
	case answer.Moved && answer.Served != "":
		return i18n.F("实际回答模型为 %s", core.ErrorText(errors.New(answer.Served)))
	case answer.Named != "":
		return core.ErrorText(errors.New(answer.Named))
	case lone:
		return i18n.T("服务端未说明由哪个模型回答")
	default:
		return i18n.T("回答正确")
	}
}
