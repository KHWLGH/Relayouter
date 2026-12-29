package preferences

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/redact"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

const (
	maskRouteTitle     = "命中后原文改发"
	maskProvidersTitle = "允许原文的供应商"
)

func (d *Editor) maskRouteRow(c *ui.Context) {
	// A replacement settings snapshot retires the previous background
	// read. Reserve both rows while refreshing at the end of the page.
	panel := ui.Column(c.Key(d.Settings.Data)).FillWidth().MinHeight(94).Shrink(0)
	data := ui.Local(panel, maskRouteTitle, func() core.Dataset[maskRouteView] { return core.Dataset[maskRouteView]{} })
	panel.OnUnmount(func() { core.DiscardData(data) })
	refresh := func() {
		core.DiscardData(data)
		core.LoadData(d.Runtime, data, true, func(ctx context.Context) (*maskRouteView, error) {
			return readMaskRoute(ctx, false)
		})
	}
	panel.Children(func() {
		switch {
		case d.Settings.Issue != "":
			widgets.KeyValue(c, maskRouteTitle, "设置读取失败")
			return
		case d.Settings.Busy:
			widgets.KeyValue(c, maskRouteTitle, "正在刷新…")
			return
		case data.Issue != "":
			widgets.LinkRow(c, maskRouteTitle, "读取失败 · 重试", refresh)
			return
		case data.Data == nil && !data.Busy && d.Win != nil:
			refresh()
		}
		if data.Busy {
			widgets.KeyValue(c, maskRouteTitle, "正在读取…")
			return
		}
		target, providers := "查看设置", "查看供应商"
		showProviders := d.showMaskProviders
		if v := data.Data; v != nil {
			target = v.summary()
			providers = fmt.Sprintf("%d 家", len(v.providers))
			if v.catalogIssue {
				providers, showProviders = "读取失败 · 重试", refresh
			}
		}
		widgets.LinkRow(c, maskRouteTitle, target, d.editMaskRoute)
		widgets.LinkRow(c, maskProvidersTitle, providers, showProviders)
	})
}

func (d *Editor) editMaskRoute() {
	d.Host.Prepare(maskRouteTitle, func(ctx context.Context) (*core.Sheet, error) {
		v, err := readMaskRoute(ctx, true)
		if err != nil {
			return nil, err
		}
		current := strings.TrimSpace(v.target)
		next := current
		form := &core.Sheet{Title: maskRouteTitle}
		form.Body = func(c *ui.Context) {
			invalid := next == current && v.invalid
			unlisted := next == current && v.unlisted
			widgets.Paragraph(c, "Agent 对话命中替换时改发原文。使用密钥时，密钥须有权访问目标。仅提醒或拦截时不改发，改发失败不回退到原模型。")
			if len(v.models) > 0 {
				title := "选择模型或路由组"
				if next != "" && !invalid && !unlisted {
					title = widgets.NameOf(v.models, next)
				}
				widgets.PickValue(c, "改发目标", "model", title, next, v.models, func(id string) { next = id }).FillWidth()
			}
			widgets.Row(c, 42).Children(func() {
				widgets.Label(c, "目标 ID", 14, widgets.Body)
				ui.Spacer(c)
				if next != "" {
					widgets.Button(c, "清除目标", false, func() { next = "" })
				} else {
					widgets.Label(c, "关闭", 14, widgets.Ink)
				}
			})
			if next != "" {
				ui.Text(c, redact.Scrub(next)).FillWidth().Font(widgets.Tokens.Font.Mo).FontSize(14).TextColor(widgets.Ink).MarginBottom(12)
			}
			switch {
			case v.catalogIssue:
				widgets.Paragraph(c, "供应商配置读取失败，暂时无法核验目标。仍可清除已保存的目标。")
			case invalid:
				widgets.Paragraph(c, "目标已失效。模型可能已停用，或成员、备用目标不再允许原文。可清除或更换目标。")
			case unlisted:
				widgets.Paragraph(c, "此 ID 已不在模型目录中，网关仍允许向它改发原文。")
			case len(v.models) == 0:
				widgets.Paragraph(c, "暂无可选目标。请在供应商中开启“不脱敏发送”，或将路由组设为“跳过脱敏”。")
			default:
				widgets.Paragraph(c, "只有全部可达成员和备用目标都允许原文的对话模型或路由组可选。")
			}
			if !v.defaultOn && next != "" && !v.catalogIssue && !invalid {
				widgets.Paragraph(c, "网关默认脱敏已关闭。Agent 或密钥单独开启脱敏时仍可触发改发。")
			}
			if v.catalogIssue || form.Issue != "" {
				widgets.Button(c, "重新读取", false, d.editMaskRoute)
			}
		}
		if next != "" || len(v.models) > 0 {
			form.Apply = func(ctx context.Context) (string, error) {
				return "", saveMaskRoute(ctx, v.target, next)
			}
		}
		return form, nil
	})
}

func (d *Editor) showMaskProviders() {
	d.Host.Prepare(maskProvidersTitle, func(ctx context.Context) (*core.Sheet, error) {
		v, err := readMaskRoute(ctx, false)
		if err != nil {
			return nil, err
		}
		if v.catalogIssue {
			return nil, errors.New("无法读取供应商配置，请重试")
		}
		return &core.Sheet{Title: maskProvidersTitle, Body: func(c *ui.Context) {
			if len(v.providers) == 0 {
				widgets.Paragraph(c, "暂无允许原文的供应商。可在供应商的“编辑配置”中开启“不脱敏发送”。")
				widgets.Button(c, "查看供应商", false, func() {
					d.Host.PromptSheet(nil)
					d.Host.Visit("03-Providers", "")
				})
				return
			}
			widgets.Paragraph(c, "以下供应商已开启“不脱敏发送”。路由组可覆盖此项，所有备用目标也须允许原文。")
			for _, p := range v.providers {
				widgets.LinkRow(c.Key(p.ID), p.Name, p.Note, func() {
					d.Host.PromptSheet(nil)
					if host, ok := d.Host.(interface{ OpenProvider(string) }); ok {
						host.OpenProvider(p.ID)
					} else {
						d.Host.Visit("03-Providers", "")
					}
				})
			}
		}}, nil
	})
}
