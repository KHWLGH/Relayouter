package preferences

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/skillscan"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type marketProbe struct {
	*pluginProbeHost
	posted func()
}

func (h *marketProbe) Showing(s *core.Sheet) bool { return h.sheet == s }

func (h *marketProbe) flush() {
	if f := h.posted; f != nil {
		h.posted = nil
		f()
	}
}

func openTestMarket(t *testing.T) (*pluginMarket, *marketProbe) {
	t.Helper()
	d, host := isolatedPluginEditor(t)
	h := &marketProbe{pluginProbeHost: host}
	d.Host = h
	m := &pluginMarket{
		editor: d, tab: "GitHub", query: "audit", kind: "page",
		afterClose: func(f func()) { h.posted = f },
	}
	m.catalog.Data = &marketResults{}
	m.github.Data = &marketResults{}
	m.hits.Data = &marketResults{}
	m.installed.Data = &marketInstalls{"previous": {}}
	m.checks.Data = &plugin.VersionChecks{At: time.Date(2026, 1, 2, 11, 30, 0, 0, time.Local)}
	for i := range 14 {
		name := fmt.Sprintf("audit-%02d", i)
		m.hits.Data.items = append(m.hits.Data.items, marketItem{
			spec: name, title: "本机样例 " + name, kind: "page", source: "npm", summary: "隔离测试",
		})
		m.checks.Data.Plugins = append(m.checks.Data.Plugins, plugin.VersionCheck{
			Spec: name + "@1.0.0", Package: name, Version: "1.0.0", Latest: "1.1.0", Status: "update",
		})
	}
	h.PromptSheet(m.sheet())
	return m, h
}

func (h *marketProbe) render(c *ui.Context) {
	if h.sheet == nil {
		return
	}
	if h.sheet.FullBody != nil {
		h.sheet.FullBody(c)
	} else {
		widgets.ScrollPage(c, "form", func() { h.sheet.Body(c) })
	}
}

func TestPluginMarketReturnToDetail(t *testing.T) {
	m, h := openTestMarket(t)
	defer widgets.Theme(false)
	hits, checks := m.hits.Data, m.checks.Data
	tt := pluginTester(h.render, 508, 309, false, 1)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	m.list.ScrollTo(7, ui.Start)
	tt.Frame()
	const row = "市场详情 audit-07"
	before, ok := tt.Find(row)
	if !ok || before.Y < 110 || before.Y+before.H > 309 {
		t.Fatal("expected a scrolled search result", before, tt.Texts())
	}
	click(row)
	detail := m.detail
	detail.info.Data = &pluginInfo{}
	detail.metadata.Data = &plugin.NPM{Version: "1.0.0", Publisher: "本机样例"}
	detail.readme.Data = &plugin.Page{Readme: strings.Repeat("这是一段很长的本机插件说明。\n", 40)}
	tt.Frame()
	tt.Scroll(180, 210, 0, 285)
	tt.Frame()
	offset := detail.scroll.Y
	if offset <= 0 {
		t.Fatal("detail never scrolled")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m.hits.Stop, m.hits.Busy = cancel, true
	click("安装插件…")
	if h.sheet.Submit != "安装" || ctx.Err() == nil || m.hits.Busy {
		t.Fatal("confirmation did not suspend the pending search")
	}
	h.PromptSheet(nil)
	h.flush()
	tt.Frame()
	if h.sheet == nil || h.sheet.Opened != nil || !tt.HasText("返回市场") ||
		m.detail != detail || detail.scroll.Y != offset || detail.readme.Data == nil || detail.metadata.Data == nil {
		t.Fatal("cancel did not restore the detail in place", tt.Texts())
	}
	if m.hits.Data != hits || m.checks.Data != checks || m.tab != "GitHub" || m.query != "audit" || m.kind != "page" {
		t.Fatal("confirmation lost market data")
	}
	pluginScreenshot(t, tt, "plugin-market-return")
	click("返回市场")
	if after, ok := tt.Find(row); !ok || before != after {
		t.Fatal("search list lost its position", before, after)
	}
	if len(plugin.Load().Plugins) != 0 {
		t.Fatal("cancelled install changed the isolated plugin list")
	}
}

func TestPluginMarketReturnToUpdates(t *testing.T) {
	m, h := openTestMarket(t)
	defer widgets.Theme(false)
	m.tab = "检查更新"
	checks, hits := m.checks.Data, m.hits.Data
	tt := pluginTester(h.render, 516, 490, true, 1.5)
	tt.Scroll(160, 215, 0, 300)
	tt.Frame()
	offset := m.updates.Y
	const label = "更新插件 audit-07"
	if offset <= 0 {
		t.Fatal("updates never scrolled")
	}
	if err := tt.Click(label); err != nil || h.sheet.Submit != "更新" {
		t.Fatal("expected update confirmation", err, tt.Texts())
	}
	tt.Frame()
	// A stale result fails locally, before the engine can call Upgrade.
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("accepted missing package", err)
	}
	h.PromptSheet(nil)
	h.flush()
	tt.Frame()
	if h.sheet == nil || h.sheet.Opened != nil || !tt.HasText(label) || m.updates.Y != offset ||
		m.tab != "检查更新" || m.checks.Data != checks || m.hits.Data != hits {
		t.Fatal("cancel after a failed update repeated or lost the comparison", tt.Texts())
	}
	pluginScreenshot(t, tt, "plugin-updates-return")
}

func TestPluginMarketConfirmationExit(t *testing.T) {
	for _, exit := range []string{"commit", "replacement", "navigate", "working", "scan", "manual", "link"} {
		t.Run(exit, func(t *testing.T) {
			m, h := openTestMarket(t)
			d := m.editor
			switch exit {
			case "manual":
				d.installPlugin()
			case "link":
				d.confirmPluginInstall(marketItem{spec: "audit-01"})
			case "scan":
				item := marketItem{spec: "audit-01", market: m}
				d.promptPluginInstall(&item, item.spec, &skillscan.Report{})
			default:
				m.tab = "检查更新"
				m.confirmPluginUpgrade(m.checks.Data.Plugins[0])
			}
			s := h.sheet
			s.Working = exit == "working"
			var next *core.Sheet
			if exit == "replacement" {
				next = &core.Sheet{Title: "另一个弹窗"}
			}
			h.PromptSheet(next)
			switch exit {
			case "commit":
				s.Success("audit-00@1.1.0")
			case "navigate":
				d.Sub = "Magpie 设置"
			}
			h.flush()
			if exit == "scan" || exit == "commit" {
				if h.sheet == nil || h.sheet.Title != "插件市场" {
					t.Fatal("confirmation lost market origin")
				}
			} else if h.sheet != next {
				t.Fatal("market reopened over another action")
			}
		})
	}
}
