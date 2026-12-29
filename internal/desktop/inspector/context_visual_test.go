package inspector

import (
	"context"
	"image/color"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type promptTestHost struct {
	Host
	opened string
}

func (h *promptTestHost) Prepare(title string, _ func(context.Context) (*core.Sheet, error)) {
	h.opened = title
}

func (h *promptTestHost) SavePreferences() {}

func promptBounds(t *testing.T, tt *ui.Tester, label string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok || r.W <= 0 || r.H <= 0 {
		t.Fatalf("missing %s: %v", label, tt.Texts())
	}
	return r
}

func visualPrompt() RequestPrompt {
	return RequestPrompt{Point: ContextPoint{ID: 1}, Prompt: &gateway.Prompt{
		Tokens: 101698, Window: 272000, Counted: true,
		Parts: []gateway.PromptPart{
			{Kind: gateway.PartSystem, Tokens: 10433, Items: []gateway.PromptItem{{Name: "系统指令", Tokens: 10433}}},
			{Kind: gateway.PartTools, Tokens: 4411, Items: []gateway.PromptItem{{Name: "文件搜索", Tokens: 4411}}},
			{Kind: gateway.PartSkills, Tokens: 980, Items: []gateway.PromptItem{{Name: "资料整理", Tokens: 980}}},
			{Kind: gateway.PartFiles, Tokens: 30767, Items: []gateway.PromptItem{{Name: "internal/desktop/inspector/context_window.go", Tokens: 30767}}},
			{Kind: gateway.PartResults, Tokens: 41925, Items: []gateway.PromptItem{{Name: "编译输出", Tokens: 32125}, {Name: "运行记录", Tokens: 9800}}},
			{Kind: gateway.PartChat, Tokens: 13182, Items: []gateway.PromptItem{{Name: "3", Tag: "turn", Tokens: 13182}}},
		},
	}}
}

func chartPoint(t *testing.T, d *Inspector, grid ui.Rect, cell promptCell) (float32, float32) {
	t.Helper()
	if d.Options.ContextMap {
		for _, tile := range d.PromptLayout.Tiles {
			if tile.promptCell == cell {
				r := tile.rect
				return grid.X + (r.X+r.W/2)*grid.W, grid.Y + (r.Y+r.H/2)*grid.H
			}
		}
	} else if i := slices.Index(d.PromptLayout.Cells[:], cell); i >= 0 {
		return grid.X + (float32(i%gridSide)+.5)*grid.W/gridSide, grid.Y + (float32(i/gridSide)+.5)*grid.H/gridSide
	}
	t.Fatalf("missing chart item %+v", cell)
	return 0, 0
}

func TestPromptComposition(t *testing.T) {
	widgets.LoadDesign()
	defer widgets.Theme(false)
	for _, v := range []struct {
		name          string
		width, height int
		scale         float32
		night, useMap bool
	}{
		{"small", 560, 420, 1, false, false},
		{"small-night", 560, 420, 1.5, true, true},
		{"default", 660, 600, 1, false, true},
		{"night", 660, 600, 1.5, true, false},
		{"wide", 1080, 840, 2, false, false},
		{"wide-night", 1080, 840, 1, true, true},
	} {
		t.Run(v.name, func(t *testing.T) {
			widgets.Theme(v.night)
			host := &promptTestHost{}
			d := &Inspector{Runtime: &core.Runtime{ContentWidth: float32(v.width) - 36}, Host: host}
			request := visualPrompt()
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(widgets.WindowTheme)
				ui.Column(c).Fill().Background(widgets.Paper).Font(widgets.Tokens.Font.En).Padding(8, 18).Children(func() {
					widgets.ScrollPage(c, "test", func() { d.promptWindow(c, request, nil) })
				})
			}, v.width, v.height)
			tt.SetScale(v.scale)
			if v.useMap {
				if err := tt.Click("上下文矩形图"); err != nil || !d.Options.ContextMap {
					t.Fatal("map switch", err)
				}
			}
			// Bring the distribution and the top-ranked item into the same viewport.
			tt.Scroll(30, 120, 0, promptBounds(t, tt, "上下文分布").Y-25)
			tt.Move(1, 1)
			tt.Frame()
			checkPromptComposition(t, tt, d, host, v.scale)
		})
	}
}

func checkPromptComposition(t *testing.T, tt *ui.Tester, d *Inspector, host *promptTestHost, scale float32) {
	t.Helper()
	grid := promptBounds(t, tt, "上下文分布")
	row := promptBounds(t, tt, "查看内容 results 0")
	legend := promptBounds(t, tt, "工具结果")
	free := promptBounds(t, tt, "可用空间")
	tokens := promptBounds(t, tt, "41,925")
	remaining := promptBounds(t, tt, "170,302")
	if grid.X+grid.W > legend.X || legend.X+legend.W > row.X+row.W+1 || grid.W != grid.H || math.Abs(float64(tokens.X+tokens.W-remaining.X-remaining.W)) > .5 {
		t.Fatalf("grid %+v, legend %+v, tokens %+v, remaining %+v", grid, legend, tokens, remaining)
	}
	promptBounds(t, tt, "15.4%")
	promptBounds(t, tt, "62.6%")

	// Both swatches and the corresponding chart item use the same solid fill.
	img := tt.Image()
	x, y := chartPoint(t, d, grid, promptCell{gateway.PartResults, 0})
	fill := img.RGBAAt(int(x*scale), int(y*scale))
	for _, line := range []ui.Rect{row, legend} {
		start := int((line.X + 10) * scale)
		middle := int((line.Y + line.H/2) * scale)
		for offset := range int(10 * scale) {
			if got := img.RGBAAt(start+offset, middle); got != fill {
				t.Fatalf("result swatch at %+v: got %v, want solid %v", line, got, fill)
			}
		}
	}
	// Check what was actually painted, including the legend built before the ranking.
	accent := func(r ui.Rect) color.RGBA {
		return tt.Image().RGBAAt(int((r.X+1.5)*scale), int((r.Y+r.H/2)*scale))
	}
	rest, unselected := accent(legend), accent(row)
	tt.Move(row.X+row.W/2, row.Y+row.H/2)
	if accent(legend) == rest {
		t.Fatal("ranking did not highlight the legend")
	}
	tt.Move(legend.X+8, legend.Y+legend.H/2)
	if accent(row) == unselected {
		t.Fatal("legend did not highlight the matching row")
	}
	tt.Advance(widgets.TipDelay - time.Millisecond)
	if tt.HasText(partNotes[gateway.PartResults]) {
		t.Fatal("immediate tip")
	}
	tt.Advance(2 * time.Millisecond)
	if !tt.HasText(partNotes[gateway.PartResults]) || !tt.HasText("占提示词 41.2%") {
		t.Fatal("missing delayed prompt share", tt.Texts())
	}

	tt.Move(x, y)
	if accent(row) == unselected || accent(legend) == rest {
		t.Fatal("chart did not link to the item and its category")
	}
	tt.ClickAt(x, y)
	if host.opened != "工具结果" {
		t.Fatalf("wrong drill-down %q", host.opened)
	}
	host.opened = ""
	tt.Move(1, 1)
	empty := accent(free)
	x, y = chartPoint(t, d, grid, promptCategory(""))
	tt.Move(x, y)
	if accent(free) == empty || accent(legend) != rest || accent(row) != unselected {
		t.Fatal("free space not selected independently")
	}
	tt.ClickAt(x, y)
	if host.opened != "" {
		t.Fatal("opened unused space")
	}
	if err := tt.Click("筛选内容 工具结果"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if lines := d.PromptLayout.Visible; len(lines) != 2 || lines[0].Tokens() != 32125 {
		t.Fatal("ranking filter or sort changed")
	}
}

func TestPromptShares(t *testing.T) {
	widgets.LoadDesign()
	shares := map[string]float64{gateway.PartFiles: .6, gateway.PartResults: .395, gateway.PartSkills: .005}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Column(c).Fill().Background(widgets.Paper).Children(func() { promptShares(c, shares) })
	}, 560, 180)
	bar := promptBounds(t, tt, "提示词占比")
	label := promptBounds(t, tt, "工具结果 39.5%")
	barX, barY := int(bar.X+bar.W/4), int(bar.Y+bar.H/2)
	labelX, labelY := int(label.X-26), int(label.Y+label.H/2)
	before := tt.Image()
	base, accent := before.RGBAAt(barX, barY), before.RGBAAt(labelX, labelY)
	tt.Move(label.X+6, label.Y+label.H/2)
	if tt.Image().RGBAAt(barX, barY) == base {
		t.Fatal("legend did not isolate the selected share")
	}
	tt.Move(bar.X+bar.W*.8, bar.Y+bar.H/2)
	if tt.Image().RGBAAt(labelX, labelY) == accent {
		t.Fatal("bar did not highlight the legend")
	}
	tt.Advance(widgets.TipDelay + time.Millisecond)
	if !tt.HasText("技能 0.5%") {
		t.Fatal("small share missing from tooltip")
	}
}

func TestPromptMapGroupedItems(t *testing.T) {
	widgets.LoadDesign()
	tiles := mapTiles([]gateway.PromptPart{{Kind: gateway.PartFiles, Tokens: 1000, Items: []gateway.PromptItem{{Tokens: 990}, {Tokens: 6}, {Tokens: 4}}}})
	if len(tiles) != 2 || tiles[1].item != -1 {
		t.Fatal("missing grouped tile", tiles)
	}
	focus := promptHighlight{promptCell{gateway.PartFiles, 0}, true}
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(widgets.WindowTheme)
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) { paintMap(p, r, tiles, focus) })
	}, 400, 80)
	large, small := tt.Image().RGBAAt(200, 40), tt.Image().RGBAAt(398, 40)
	focus.item = 1
	tt.Frame()
	if large == small || tt.Image().RGBAAt(398, 40) != large || tt.Image().RGBAAt(200, 40) != small {
		t.Fatal("map highlights both the explicit item and the grouped tile")
	}
}
