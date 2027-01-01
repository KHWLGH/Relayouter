package connections

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/i18n"
)

func (d *Manager) editBalanceQuery(p ProviderInfo) {
	d.Host.Prepare("余额查询", func(ctx context.Context) (*core.Sheet, error) {
		live, err := provider.Find(p.ID)
		if err != nil {
			return nil, err
		}
		if live.ID != p.ID || live.Host() != p.Host {
			return nil, core.ErrChanged
		}
		return d.balanceQuerySheet(ctx, live)
	})
}

func (d *Manager) balanceQuerySheet(ctx context.Context, before *provider.Provider) (*core.Sheet, error) {
	v, err := balanceDraftOf(before)
	if err != nil {
		return nil, err
	}
	submit := "保存并刷新"
	if before.Off {
		submit = "保存"
	}
	s := &core.Sheet{Title: "余额查询", Submit: submit, Transient: true}
	s.Apply = func(ctx context.Context) (string, error) { return v.save(ctx, before) }
	s.Success = d.balanceSaved(before.ID, !before.Off)
	defaults := *before
	defaults.BalanceURL, defaults.BalancePath = "", ""
	eligible, missing := provider.BalanceProbeState(defaults)
	defaults.NoBalanceProbe = false
	found, field, _ := provider.BalanceFound(defaults)
	var tested balanceDraft
	var result, issue string
	var checking context.Context
	var cancel context.CancelFunc
	s.Dismiss = func() {
		if cancel != nil {
			cancel()
		}
	}
	test := func() {
		if checking != nil {
			cancel()
			checking = nil
			return
		}
		if d.Win == nil || ctx.Err() != nil {
			return
		}
		tested, result, issue, s.Issue = v, "", "", ""
		checking, cancel = context.WithCancel(ctx)
		go func(run context.Context, stop context.CancelFunc, draft balanceDraft) {
			defer stop()
			value, err := draft.test(run, before)
			if run.Err() != nil {
				return
			}
			d.Win.Update(func() {
				if !d.Host.Showing(s) || checking != run {
					return
				}
				checking = nil
				result, issue = value, core.ErrorText(err)
				if draft.address == "" && draft.probe && eligible {
					_, missing = provider.BalanceProbeState(defaults)
					found, field, _ = provider.BalanceFound(defaults)
				}
			})
		}(checking, cancel, tested)
	}
	custom := customBalance(*before)
	manual := before.TakesOwnBalance()
	canToken := provider.TakesBalanceToken(defaults)
	s.Body = func(c *ui.Context) {
		widgets.Row(c, 36).Gap(8).Children(func() {
			widgets.Icon(c, "03-Providers", 17, widgets.Ink)
			widgets.Flex(widgets.Label(c, before.Shown(), 15, widgets.Ink)).FontWeight(600)
			widgets.Label(c, provider.Mask(before.Key), 12, widgets.Body).Font(widgets.Tokens.Font.Mo)
			widgets.Quick(c, "额度", "查看供应商额度", func() {
				d.Host.PromptSheet(nil)
				d.Host.OpenProviderQuota(before.ID)
			})
		})
		widgets.Rule(c)
		target := balanceDestination(before, v.address)
		auth := "首选密钥"
		if v.usesBalanceToken(before) {
			auth = "余额令牌"
		}
		widgets.Row(c, 44).Gap(8).Children(func() {
			note := auth + "   →   " + widgets.Fallback(target, "请检查地址")
			widgets.Tip(c, widgets.Flex(widgets.Label(c, note, 13, widgets.Body)), note)
			label := "测试查询"
			if checking != nil {
				label = "取消查询"
			}
			widgets.IconButton(c, "test", label, false, test)
		})
		if v == tested && issue != "" {
			widgets.Paragraph(c, issue)
		} else if v == tested && result != "" {
			widgets.KeyValue(c, "测试读数", result)
		}
		widgets.Rule(c)
		if custom {
			v.endpointInputs(c)
		}
		named := strings.TrimSpace(v.address) != ""
		if !named && eligible {
			widgets.SheetSwitch(c, "自动识别中转站的余额接口", v.probe, false, func(on bool) { v.probe = on })
			widgets.Rule(c)
			if v.probe && found != "" && editableAddress(before, found) {
				widgets.SheetLink(c, "使用已发现的接口", found, func() { v.address, v.field, v.method = found, field, "GET" })
			} else if v.probe && missing {
				widgets.Paragraph(c, "上次未发现余额接口，点击测试可重新识别。")
			}
		}
		if named || canToken || before.BalanceToken != "" || v.token != "" {
			v.tokenInput(c, before.BalanceToken != "", "留空使用 API Key")
		}
		if named && v.usesBalanceToken(before) {
			if path := balanceAccountPath(v.address); path != "" && target != "" {
				widgets.SheetLink(c, "改用账号余额接口", path, func() {
					v.address, v.field, v.method = target+path, "", "GET"
					s.Issue = ""
				})
			}
		} else if named {
			// Removing the token can switch the actual request to the
			// panel's key endpoint while keeping the saved account URL.
			q := *before
			q.BalanceURL, q.BalanceToken = strings.TrimSpace(v.address), ""
			if actual, _ := provider.BalanceQuery(q); actual != q.BalanceURL && editableAddress(before, actual) {
				widgets.KeyValue(c, "密钥查询接口", actual)
			}
		}
		widgets.Row(c, 49).Gap(8).Children(func() {
			widgets.Label(c, "最短间隔", 14, widgets.Body)
			ui.TextInput(c.Key("余额间隔"), &v.minutes).Label(i18n.T("查询间隔")).Width(62).Height(30).PaddingX(8).Border(1, widgets.Line).Background(widgets.Soft).Radius(5)
			widgets.Label(c, "分钟", 13, widgets.Body)
			ui.Spacer(c)
			widgets.Button(c, "跟随全局", false, func() { v.minutes = "0" })
			widgets.Button(c, "每小时", false, func() { v.minutes = "60" })
		})
		if manual && !named {
			widgets.Rule(c)
			widgets.SheetLink(c, "手动余额", "查看或校准首选密钥", func() {
				info := ProviderInfo{ID: before.ID, Name: before.Shown(), Host: before.Host(), off: before.Off}
				for _, k := range before.KeyList() {
					if k.Active {
						d.editKeyBalance(info, k)
						return
					}
				}
			})
		}
	}
	return s, nil
}

func (v *balanceDraft) endpointInputs(c *ui.Context) {
	named := strings.TrimSpace(v.address) != ""
	widgets.Row(c, 42).Gap(7).Children(func() {
		widgets.Flex(widgets.Label(c, "余额接口", 14, widgets.Body))
		if named {
			widgets.SheetChoices(c, "请求方式", v.method, widgets.Values([]string{"GET", "POST"}), func(method string) { v.method = method })
		}
	})
	widgets.SearchField(c, "地址", &v.address, "留空使用默认查询").Label(i18n.T("输入余额接口")).Height(36).PaddingX(9)
	if !named {
		return
	}
	widgets.Row(c, 44).Gap(6).Children(func() {
		widgets.Flex(widgets.Label(c, "余额字段", 14, widgets.Body))
		widgets.Tip(c, widgets.Button(c, "美元余额", false, func() { v.field = "$data.balance" }), "$data.balance")
		widgets.Tip(c, widgets.Button(c, "人民币余额", false, func() { v.field = "¥data.balance" }), "¥data.balance")
		widgets.Tip(c, widgets.Button(c, "New API 账号", false, func() { v.field = "$data.quota / 500000" }), "$data.quota / 500000")
	})
	widgets.SearchField(c, "字段", &v.field, "$data.balance").Label(i18n.T("输入余额字段")).Height(36).PaddingX(9)
}

func (v *balanceDraft) tokenInput(c *ui.Context, saved bool, hint string) {
	widgets.Row(c, 42).Gap(8).Children(func() {
		widgets.Flex(widgets.Label(c, "余额令牌", 14, widgets.Body))
		if saved {
			hint = "已保存，留空保留"
			ui.Checkbox(c.Key("清除令牌"), &v.clear, i18n.T("清除已保存的余额令牌")).OnChange(func() { v.token = "" })
		}
	})
	widgets.SearchField(c, "令牌", &v.token, hint).Label(i18n.T("输入余额令牌")).Height(36).PaddingX(9).Password().Disabled(v.clear)
}
