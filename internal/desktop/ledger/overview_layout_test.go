package ledger

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
	"github.com/yetone/magpie/relayouter/internal/stats"
	"github.com/yetone/magpie/relayouter/internal/testenv"
)

type overviewLayoutHost struct {
	requestDrillHost
	saves int
}

func (h *overviewLayoutHost) SavePreferences()                     { h.saves++ }
func (h *overviewLayoutHost) QuotaUpdated() time.Time              { return time.Time{} }
func (h *overviewLayoutHost) CurrentProviders() core.ProviderNames { return nil }
func (h *overviewLayoutHost) AccountName(id string) string         { return id }
func (h *overviewLayoutHost) WrapPeriodBar(float32) bool           { return false }
func (h *overviewLayoutHost) OverviewQuota(*ui.Context, float32)   {}

func TestOverviewActionInsets(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	for _, size := range []struct {
		name           string
		width, columns int
	}{{"narrow", 500, 4}, {"split", 760, 4}, {"wide", 1280, 2}} {
		t.Run(size.name, func(t *testing.T) {
			page := &stats.Page{
				Sum:    stats.Metrics{Calls: 1234567, Input: 100000, Read: 4123, HasCache: true, HitRate: .52, Errors: 16, Retried: 3},
				Models: []stats.Group{{ID: "sample-model", Metrics: stats.Metrics{Input: 73000}}},
				Series: []stats.Point{{}, {}},
			}
			host := &overviewLayoutHost{}
			d := Explorer{
				Runtime: &core.Runtime{Ctx: t.Context(), Page: page, ContentWidth: float32(size.width), ContentHeight: 420},
				Host:    host, ReduceMotion: true,
			}
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(widgets.WindowTheme)
				ui.Column(c).FillWidth().Shrink(0).PaddingX(12).Background(widgets.Paper).Font(widgets.Tokens.Font.En).Children(func() {
					d.Overview(c, d.ContentWidth)
				})
			}, size.width+24, 560)
			checkInset := func(action, label string, inset float32) ui.Rect {
				t.Helper()
				box := overviewBounds(t, tt, action)
				tt.Move(box.X+1, box.Y+box.H/2)
				text := overviewBounds(t, tt, label)
				if dx := text.X - box.X - inset; dx < -.5 || dx > .5 || text.X+text.W > box.X+box.W-inset+.5 {
					t.Errorf("%q at %v needs %.1f inset in %q at %v", label, text, inset, action, box)
				}
				return box
			}
			checkInset("趋势指标", "Token 趋势", 8)
			checkInset("占比维度", "模型占比", 8)
			checkInset("占比指标", "按 Token", 8)
			share := checkInset("模型占比 sample-model", "sample-model", 8)
			pct := overviewBounds(t, tt, "73.0%")
			if pct.X+pct.W > share.X+share.W-7.5 {
				t.Errorf("share %v touches the right edge of %v", pct, share)
			}
			// The outer columns line up with the quota grid and, on wide windows, the share list.
			left, width := float32(12), d.ContentWidth
			if size.columns == 2 {
				left, width = share.X, share.W
			}
			step := (width + widgets.OverviewGap(width)) / float32(size.columns)
			for i, title := range []string{"请求次数", "预估费用", "缓存命中率", "推理 Token"} {
				tile := checkInset(title+"趋势", title, 8)
				want := left + float32(i%size.columns)*step
				if dx := tile.X - want; dx < -.5 || dx > .5 {
					t.Errorf("%s at x=%.2f, want %.2f", title, tile.X, want)
				}
			}
			checkInset("请求次数趋势", "1,234,567", 8)
			failed := checkInset("查看失败请求", "16 失败", 3)
			retried := checkInset("查看重试成功请求", "3 重试", 3)
			checkInset("查看缓存读取请求", "读取 "+widgets.ShortNum(page.Sum.Read), 3)
			if failed.X+failed.W > retried.X+.5 {
				t.Errorf("status links overlap: %v and %v", failed, retried)
			}
			if err := tt.Click("查看失败请求"); err != nil || host.query.Outcome != "failed" {
				t.Fatalf("failed request link lost its filter: %v, %+v", err, host.query)
			}
		})
	}
}

func saveOverviewPreview(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("RELAYOUTER_PREVIEWS")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	out, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if err := png.Encode(out, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func overviewBounds(t *testing.T, tt *ui.Tester, label string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok || r.W <= 0 || r.H <= 0 {
		t.Fatalf("missing %q: %v", label, r)
	}
	return r
}

func checkAgentCounts(t *testing.T, tt *ui.Tester, agent, share string, labels ...string) {
	t.Helper()
	row := overviewBounds(t, tt, "Agent "+agent)
	meter := overviewBounds(t, tt, share)
	first := overviewBounds(t, tt, labels[0])
	if meter.Y+meter.H > first.Y {
		t.Fatalf("%s share %v moved down to wrapped details %v", agent, meter, first)
	}
	var previous ui.Rect
	for _, label := range labels {
		r := overviewBounds(t, tt, label)
		if r.X < row.X || r.X+r.W > meter.X || r.Y < row.Y-1 || r.Y+r.H > row.Y+row.H+1 {
			t.Fatalf("%q at %v escapes agent row %v or reaches share %v", label, r, row, meter)
		}
		if r.X < previous.X+previous.W-1 && r.Y < previous.Y+previous.H-1 {
			t.Fatalf("%q at %v overlaps previous metric %v", label, r, previous)
		}
		previous = r
	}
}

func checkTokenPopover(t *testing.T, tt *ui.Tester, width, height int) {
	t.Helper()
	popup, ok := tt.AccessByRole(ui.RolePopup, "")
	if !ok {
		t.Fatal("missing token popover")
	}
	box := popup.Bounds
	anchor := overviewBounds(t, tt, "Token 明细")
	if box.X < 0 || box.X+box.W > float32(width) || box.Y < 0 || box.Y+box.H > float32(height) {
		t.Fatalf("popover outside window: %v, anchor %v", box, anchor)
	}
	if box.X != anchor.X || box.Y < anchor.Y+anchor.H && box.Y+box.H > anchor.Y {
		t.Fatalf("popover %v detached from or covering anchor %v", box, anchor)
	}
	row := overviewBounds(t, tt, "查看缓存读取趋势")
	read := overviewBounds(t, tt, "缓存读取")
	amount := overviewBounds(t, tt, "3,234,392")
	if read.X != overviewBounds(t, tt, "缓存写入").X || read.X-row.X < 7.5 || row.X+row.W-amount.X-amount.W < 7.5 {
		t.Errorf("cache detail columns %v, %v misaligned or touching %v", read, amount, row)
	}
	bottom := box.Y
	for _, label := range []string{"10,353,551", "输入", "输出", "其中推理", "缓存读取", "缓存写入", "其中 1 小时写入", "总量计入缓存读写"} {
		r := overviewBounds(t, tt, label)
		if r.X < box.X || r.X+r.W > box.X+box.W || r.Y < bottom-1 || r.Y+r.H > box.Y+box.H {
			t.Fatalf("%q at %v overlaps previous row ending at %.1f or escapes %v", label, r, bottom, box)
		}
		bottom = r.Y + r.H
	}
}

func TestOverviewGroupColumns(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	for _, size := range []struct {
		name  string
		width int
	}{{"small", 536}, {"default", 824}, {"wide", 1250}} {
		t.Run(size.name, func(t *testing.T) {
			// Distinct totals let the tester locate each group's label independently.
			group := func(id string, n int) []stats.Group {
				metrics := stats.Metrics{
					Calls: 6, Input: (50 + n) * 1000, Output: 1000, Cost: float64(n + 1),
					HasCache: true, HitRate: .94, TPS: 58, TTFT: 750,
				}
				return []stats.Group{{ID: id, Metrics: metrics}}
			}
			page := &stats.Page{
				Sum:    stats.Metrics{Input: 100000},
				Agents: group("Codex", 0), Models: group("gpt-5.4", 1),
				Accounts: group("Team", 2), Callers: group("gateway-42816", 3),
				Providers: group("OpenAI", 4),
			}
			page.Models[0].Provider = "openai"
			d := Explorer{
				Runtime: &core.Runtime{Ctx: t.Context(), Page: page, ContentWidth: float32(size.width)},
				Host:    &overviewLayoutHost{},
			}
			if size.width >= 1210 {
				d.Options.Sorts = map[string]string{"模型": "首字耗时", "供应商": "输出速度"}
			}
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(widgets.WindowTheme)
				ui.Column(c).Fill().PaddingX(12).Background(widgets.Paper).Font(widgets.Tokens.Font.En).Children(func() {
					d.breakdown(c, page)
				})
			}, size.width+24, 760)
			saveOverviewPreview(t, tt, "ledger-columns-"+size.name)
			var first [5]float32
			for i, list := range overviewGroups(page) {
				g := list.items[0]
				name := overviewBounds(t, tt, d.groupName(list.name, g))
				tokens := g.Input + g.Output
				share := overviewBounds(t, tt, widgets.Pct(float64(tokens)/float64(page.Sum.Input)))
				amount := overviewBounds(t, tt, widgets.ShortNum(tokens))
				cost := overviewBounds(t, tt, widgets.Money(g.Cost, "", -1))
				if delta := share.Y + share.H/2 - (amount.Y + amount.H/2); delta < -1 || delta > 1 {
					t.Errorf("%s share %v not level with token count %v", list.name, share, amount)
				}
				columns := [5]float32{name.X, share.X, share.W, amount.X + amount.W, cost.X + cost.W}
				if i == 0 {
					first = columns
				} else if columns != first {
					t.Errorf("%s columns %v, want %v", list.name, columns, first)
				}
			}
		})
	}
}

func TestOverviewLayout(t *testing.T) {
	testenv.IsolateAccounts(t)
	widgets.LoadDesign()
	defer widgets.Theme(false)
	for _, size := range []struct {
		name          string
		width, height int
		dark          bool
		scale         float32
	}{
		{"small", 560, 420, false, 1},
		{"small-dark", 560, 420, true, 1.5},
		{"default", 660, 600, false, 1},
		{"default-dark", 660, 600, true, 2},
		{"wide", 1250, 760, false, 1.5},
	} {
		t.Run(size.name, func(t *testing.T) {
			widgets.Theme(size.dark)
			host := &overviewLayoutHost{}
			page := &stats.Page{
				ComparedIO: 9632010, Compared: 11460000,
				Sum: stats.Metrics{Calls: 3218, Tokens: 13752092, Input: 8420826, Output: 1932725,
					Read: 3234392, Write: 164149, Reasoning: 74421, WriteHour: 12816},
			}
			d := Explorer{Runtime: &core.Runtime{Ctx: t.Context(), Page: page, Night: size.dark}, Host: host, ReduceMotion: true}
			d.Query.Period = usage.Today
			d.Clients.Names = map[string]string{"codex": "Codex", "claude": "Claude Code"}
			agent := stats.Group{ID: "codex", Metrics: stats.Metrics{
				Calls: 1673, Errors: 16, Input: 4378829, Output: 1005017, Cost: 20.40, HasCache: true, HitRate: .27,
			}}
			other := stats.Group{ID: "claude", Metrics: stats.Metrics{Calls: 1203456, Errors: 23456, Retried: 136, Loops: 8}}
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(widgets.WindowTheme)
				w, _ := c.Size()
				padding := min(widgets.Tokens.Sizes.PagePadding, max(12, (w-380)*.06))
				d.ContentWidth = w - 2*padding
				ui.Column(c).Fill().PaddingX(padding).Background(widgets.Paper).Font(widgets.Tokens.Font.En).
					FontSize(widgets.Tokens.Type.Body).TextColor(widgets.Ink).Children(func() {
					// Reserve the caption, collapsed navigation and usage toolbar.
					ui.Box(c).Height(widgets.CaptionHeight + 36 + widgets.UsageHeaderHeight).Shrink(0)
					widgets.Scroll(c).Children(func() {
						ui.Column(c).FillWidth().Shrink(0).Children(func() {
							d.Banner(c, page)
							d.groupRow(c, "Agent", agent, .52)
							widgets.Rule(c)
							d.groupRow(c, "Agent", other, .26)
						})
					})
				})
			}, size.width, size.height)
			tt.SetDark(size.dark)
			tt.SetScale(size.scale)
			saveOverviewPreview(t, tt, "ledger-agents-"+size.name)
			checkAgentCounts(t, tt, "codex", "52.0%", "1,673 次请求", "16 次失败")
			checkAgentCounts(t, tt, "claude", "26.0%", "1,203,456 次请求", "23,456 次失败", "8 次循环中止", "136 次重试")
			if err := tt.Click("Token 明细"); err != nil {
				t.Fatal(err)
			}
			saveOverviewPreview(t, tt, "ledger-tokens-"+size.name)
			checkTokenPopover(t, tt, size.width, size.height)
			if err := tt.Click("总量计入缓存读写"); err != nil || !d.Options.WithCache || host.saves != 1 || !tt.HasText("13,752,092") {
				t.Fatalf("cache toggle did not update the total and save once: %v", err)
			}
			if err := tt.Click("查看推理 Token趋势"); err != nil || d.TokenDetailsOpen || d.TrendMetric != "推理 Token" {
				t.Fatalf("could not open reasoning trend: %v", err)
			}
			page.Sum.WriteHour = 0
			if err := tt.Click("Token 明细"); err != nil || tt.HasText("其中 1 小时写入") {
				t.Fatalf("hourly row should be hidden: %v", err)
			}
			if err := tt.Click("总量计入缓存读写"); err != nil || d.Options.WithCache || host.saves != 2 {
				t.Fatalf("could not disable cache counting: %v", err)
			}
			tt.Key(0, ui.KeyEscape)
			if d.TokenDetailsOpen {
				t.Fatal("Escape failed to dismiss popover")
			}
			failed := overviewBounds(t, tt, "16 次失败")
			tt.ClickAt(failed.X+failed.W/2, failed.Y+failed.H/2)
			if host.query.Agent != "codex" || host.query.Period != usage.Today {
				t.Fatalf("agent request drill-down lost its filters: %+v", host.query)
			}
		})
	}
}
