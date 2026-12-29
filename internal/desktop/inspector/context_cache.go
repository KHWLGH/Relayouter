package inspector

import (
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
)

func (d *Inspector) missingPrompt(c *ui.Context, f core.ContextTarget, series *ContextSession) {
	widgets.Rule(c)
	if f.Route > 0 {
		widgets.Row(c, 62).Children(func() {
			widgets.Label(c, "这次请求没有保存提示词构成", 15, widgets.Body)
			ui.Spacer(c)
			widgets.Button(c, "查看路由", false, func() { d.OpenRoute(stats.Request{Route: f.Route, At: f.At}) })
		})
	} else if series != nil {
		widgets.Row(c, 52).Children(func() { widgets.Label(c, "最近一次请求没有保存提示词构成", 15, widgets.Body) })
	} else {
		widgets.Row(c, 52).Children(func() { widgets.Label(c, "最近 30 天未找到这段会话的网关窗口", 15, widgets.Body) })
	}
	if f.Input+f.Read+f.Write > 0 {
		widgets.KeyValue(c, "所选请求的输入", widgets.Number(f.Input)+" Token")
		widgets.KeyValue(c, "缓存读取 / 写入", widgets.Number(f.Read)+"   /   "+widgets.Number(f.Write))
	}
}

func (d *Inspector) ledgerInputs(c *ui.Context, f core.ContextTarget, width float32) {
	if f.Hash == "" {
		return
	}
	d.loadLedgerInputs(f)
	widgets.Rule(c)
	if d.ContextInputs.Data == nil && !d.ContextInputs.Busy && d.ContextInputs.Issue == "" {
		if issue := widgets.Fallback(d.ReadError, d.RefreshError); issue != "" {
			widgets.LinkRow(c, "重试读取账本", issue, d.Host.Reload)
		} else if d.Refreshing || d.Reading {
			widgets.Empty(c, "正在建立会话索引…")
		} else {
			widgets.LinkRow(c, "读取账本", "需要完成用量索引才能分析缓存", d.Host.Reload)
		}
		return
	}
	core.ShowData(d.Host.Reload, c, &d.ContextInputs, func(c *ui.Context, rows *ContextLedger) {
		if len(rows.Prompts) == 0 {
			widgets.Empty(c, "账本中没有这段会话的输入记录")
			return
		}
		d.cacheSummary(c, f.Hash, rows.Cache)
		compact := width < 590
		widgets.Row(c, 37).PaddingX(4).Gap(6).Children(func() {
			cacheColumns(c, compact, "请求时间", "模型", "总输入", "读取", "写入", "命中率", true)
		})
		for i, p := range rows.Prompts {
			widgets.Rule(c)
			read, write := widgets.ShortNum(p.Read), widgets.ShortNum(p.Write)
			if p.Unknown {
				read, write = "—", "—"
			}
			d.cacheLink(c, f.Hash, "输入记录 "+strconv.Itoa(rows.Offset+i), p).FillWidth().Height(38).PaddingX(4).Gap(6).Children(func() {
				cacheColumns(c, compact, p.At.In(widgets.DisplayZone()).Format("01/02 15:04:05"), widgets.Display(p.Model), widgets.ShortNum(p.Total()), read, write, cacheRate(p), false)
			})
		}
		d.cachePages(c, f, rows)
	})
}

func cacheRate(p stats.CacheReading) string {
	if p.Unknown {
		return "未报告"
	}
	return usage.HitPct(p.HitRate())
}

func cacheColumns(c *ui.Context, compact bool, stamp, model, total, read, write, hit string, header bool) {
	color := widgets.Ink
	if header {
		color = widgets.Body
	}
	widgets.Label(c, stamp, 13, widgets.Body).Width(98)
	widgets.Flex(widgets.Label(c, model, 13, color))
	widgets.Label(c, total, 13, color).Width(57).TextAlign(ui.End)
	if !compact {
		widgets.Label(c, read, 13, color).Width(57).TextAlign(ui.End)
		widgets.Label(c, write, 13, color).Width(57).TextAlign(ui.End)
	}
	widgets.Label(c, hit, 13, color).Width(61).TextAlign(ui.End)
}

func (d *Inspector) cacheLink(c *ui.Context, session, label string, p stats.CacheReading) ui.Element {
	tip := p.At.In(widgets.DisplayZone()).Format(time.DateTime) + "   ·   " + p.Model + "   ·   " + p.Provider + "\n总输入 " + widgets.Number(p.Total()) + " Token"
	if !p.Unknown {
		tip += "   ·   读取 " + widgets.Number(p.Read) + "   ·   写入 " + widgets.Number(p.Write)
	}
	return widgets.Tip(c, widgets.Action(c, label, func() {
		at := p.At.UnixNano()
		d.Host.Requests(stats.Query{Period: usage.All, Session: session, Since: at, Before: at + 1, Model: p.Model, Provider: p.Provider, Route: p.Route})
	}), tip)
}

func (d *Inspector) cacheSummary(c *ui.Context, session string, s *stats.SessionCache) {
	rate, known := s.HitRate()
	widgets.Row(c, 42).Gap(7).Children(func() {
		widgets.Heading(c, "缓存诊断")
		widgets.Tip(c, widgets.Flex(widgets.Label(c, "已报告 "+widgets.Number(s.Known)+" 次", 13, widgets.Body)), "全部历史 · 只统计有输入的请求")
		for _, v := range []struct {
			name, measure string
			count         int
		}{{"未命中", "cache-miss", s.Misses}, {"未报告", "cache-unknown", s.Unknown}} {
			widgets.Action(c, "查看缓存"+v.name, func() {
				d.Host.Requests(stats.Query{Period: usage.All, Session: session, Measure: v.measure})
			}).Height(30).PaddingX(5).Gap(3).Disabled(v.count == 0).Children(func() {
				widgets.Label(c, v.name+" "+widgets.Number(v.count), 13, widgets.Ink)
				widgets.Icon(c, "next", 13, widgets.Body)
			})
		}
	})
	if known {
		widgets.Row(c, 48).Gap(8).Children(func() {
			for _, m := range []struct{ label, value string }{
				{"命中率", usage.HitPct(rate)}, {"缓存读取", widgets.Number(s.Read)}, {"缓存写入", widgets.Number(s.Write)}, {"未缓存输入", widgets.Number(s.Input)},
			} {
				widgets.Flex(ui.Column(c)).Gap(3).Children(func() {
					widgets.Label(c, m.label, 13, widgets.Body)
					widgets.Tip(c, widgets.Label(c, m.value, 16, widgets.Ink).FontWeight(650), m.label+"   "+m.value)
				})
			}
		})
		widgets.Meter(c, rate, 3)
	}
	p := s.Peak
	d.cacheLink(c, session, "查看峰值输入", p).FillWidth().Height(43).Gap(7).PaddingX(4).Children(func() {
		widgets.Label(c, "峰值输入", 14, widgets.Body)
		widgets.Label(c, widgets.Number(p.Total())+" Token", 14, widgets.Ink).FontWeight(620)
		widgets.Flex(widgets.Label(c, p.Model, 13, widgets.Body))
		widgets.Label(c, p.At.In(widgets.DisplayZone()).Format("01/02 15:04:05"), 13, widgets.Body)
		widgets.Icon(c, "next", 14, widgets.Body)
	})
	if !s.After.At.IsZero() {
		widgets.Rule(c)
		elapsed := s.After.At.Sub(s.Before.At)
		gap := widgets.FormatDuration(int64(elapsed.Seconds()))
		if elapsed < time.Second {
			gap = "不足 1 秒"
		}
		drop := 100 * (s.Before.HitRate() - s.After.HitRate())
		delta := fmt.Sprintf("%.1f", drop)
		if drop < .1 {
			delta = "不足 0.1"
		}
		widgets.Row(c, 34).Gap(8).Children(func() {
			widgets.Tip(c, widgets.Label(c, "命中率最大降幅", 14, widgets.Ink).FontWeight(620), "只比较同一模型、供应商、账号、密钥和来源的相邻已报告请求")
			widgets.Label(c, delta+" 个百分点", 14, widgets.Ink)
			ui.Spacer(c)
			widgets.Label(c, "间隔 "+gap, 13, widgets.Body)
		})
		widgets.Row(c, 35).Gap(5).Children(func() {
			for i, point := range []stats.CacheReading{s.Before, s.After} {
				label := "查看下降前请求"
				if i == 1 {
					widgets.Icon(c, "next", 14, widgets.Body)
					label = "查看下降后请求"
				}
				widgets.Flex(d.cacheLink(c, session, label, point)).Height(32).Gap(6).PaddingX(4).Children(func() {
					widgets.Flex(widgets.Label(c, point.At.In(widgets.DisplayZone()).Format("01/02 15:04:05"), 13, widgets.Body))
					widgets.Label(c, cacheRate(point), 15, widgets.Ink).FontWeight(620)
				})
			}
		})
	}
	widgets.Rule(c)
}

func (d *Inspector) cachePages(c *ui.Context, f core.ContextTarget, rows *ContextLedger) {
	if rows.Offset == 0 && !rows.More {
		return
	}
	widgets.Row(c, 55).Gap(10).Children(func() {
		total := rows.Cache.Known + rows.Cache.Unknown
		widgets.Label(c, fmt.Sprintf("%d – %d / %d", rows.Offset+1, rows.Offset+len(rows.Prompts), total), 13, widgets.Body)
		ui.Spacer(c)
		for i, name := range []string{"较新记录", "更早记录"} {
			offset := rows.Offset + (i*2-1)*stats.InputPageSize
			widgets.Button(c, name, false, func() {
				d.ContextInputOffset = offset
				d.ContextInputs.Stale = true
				d.loadLedgerInputs(f)
				d.DetailScroll.Y = 0
			}).Disabled(d.ContextInputs.Busy || offset < 0 || i == 1 && !rows.More)
		}
	})
}
