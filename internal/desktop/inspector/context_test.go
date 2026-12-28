package inspector

import (
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
)

func TestWindowAllocation(t *testing.T) {
	p := &gateway.Prompt{Tokens: 8000, Window: 20000, Parts: []gateway.PromptPart{
		{Kind: gateway.PartSystem, Tokens: 1},
		{Kind: gateway.PartTools, Tokens: 2999, Items: []gateway.PromptItem{{Name: "a", Tokens: 2000}, {Name: "b", Tokens: 999}}},
		{Kind: gateway.PartChat, Tokens: 5000},
	}}
	counts := map[string]int{}
	for _, cell := range promptCells(p) {
		counts[cell.kind]++
	}
	if counts[""] != 240 || counts[gateway.PartSystem] != 1 || counts[gateway.PartTools]+counts[gateway.PartChat] != 159 {
		t.Fatalf("400-cell rounding: %v", counts)
	}
	tiles := mapTiles(append(p.Parts, gateway.PromptPart{Tokens: p.Window - p.Tokens}))
	sum := 0.
	for _, tile := range tiles {
		r := tile.rect
		area := float64(r.W * r.H)
		if math.Abs(area-float64(tile.weight)/float64(p.Window)) > 1e-6 || tileAt(tiles, r.X+r.W/2, r.Y+r.H/2) != tile.promptCell {
			t.Fatalf("mis-sized tile or wrong item at centre: %+v", tile)
		}
		sum += area
	}
	if math.Abs(sum-1) > 1e-6 {
		t.Fatalf("tiles cover %.5f of the window", sum)
	}
	p.Window = 0
	for _, cell := range promptCells(p) {
		if cell.kind == "" {
			t.Fatal("unknown window presented as free space")
		}
	}
}

func TestContextHeadroom(t *testing.T) {
	series := &ContextSession{Points: []ContextPoint{{Tokens: 100}, {Tokens: 110}, {Tokens: 30}, {Tokens: 30}, {Tokens: 60}}}
	p := &gateway.Prompt{Tokens: 100, Window: 200}
	if got := contextHeadroom(p, series); got != "预计可再请求 3 次" {
		t.Fatal(got)
	}
	if got := contextHeadroom(p, nil); got != "剩余 100 Token" {
		t.Fatal(got)
	}
	p.Window = 30100
	if got := contextHeadroom(p, series); got != "可用空间充足" {
		t.Fatal(got)
	}
	p.Window = 0
	if got := contextHeadroom(p, series); got != "窗口大小未知" {
		t.Fatal(got)
	}
}

func TestPromptTextBoundaries(t *testing.T) {
	input := strings.Repeat("中文🙂 一行文本\n", 625) + strings.Repeat("片段🙂", 1234)
	blocks := TextBlocks([]gateway.PromptPiece{{Role: "assistant", Text: input}})
	var copied strings.Builder
	for i, b := range blocks {
		if len(b.text) > 4096 || !utf8.ValidString(b.text) || (i == 0) != (b.title != "") {
			t.Fatalf("block %d has a partial rune, a repeated heading or exceeds limit", i)
		}
		copied.WriteString(b.text)
	}
	if copied.String() != input {
		t.Fatal("the text was truncated")
	}
	b := PromptBody{Blocks: TextBlocks([]gateway.PromptPiece{{Role: "user", Text: input}, {Role: "image"}, {Role: "assistant", Text: "下一段"}})}
	if got := b.copyText(); got != input+"\n下一段" {
		t.Fatalf("copying split text returned %d bytes", len(got))
	}
}

func TestPromptSelection(t *testing.T) {
	items := []gateway.PromptEntry{{Name: "12", Tag: "mcp"}, {Name: "3", Tag: "turn"}, {Name: "12", Tag: "turn"}}
	part := gateway.PromptPart{Items: []gateway.PromptItem{
		{Name: "3", Tag: "turns"}, {Name: "12", Tag: "turn"}, {Name: "12", Tag: "mcp"}, {Name: "tools", Tag: "more"}, {Name: "unknown"},
	}}
	for pick, want := range []int{-1, 2, 0, -1, -1} {
		if got := promptSelection(items, part, pick); got != want {
			t.Fatalf("pick %d resolved to %d, want %d", pick, got, want)
		}
	}
	if promptSelection(items[:1], part, -1) != 0 || promptSelection(items, part, -1) != -1 || promptSelection(nil, part, 0) != -1 {
		t.Fatal("invalid implicit prompt selection")
	}
}

func TestContextRefreshAndFiltering(t *testing.T) {
	raw := []byte(`{"days":7,"sessions":[{"agent":"a","key":"same","model":"old","peak":100},{"agent":"b","key":"same","model":"new","peak":300}]}`)
	r, err := decodeContextReport(raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	d := &Inspector{Runtime: &core.Runtime{}}
	d.contextSort = "peak"
	first := d.filteredContext(r)
	if first.entries[0].Agent != "b" || len(first.models) != 3 {
		t.Fatal("wrong peak order or missing models")
	}
	rows := first.entries
	same, err := decodeContextReport(raw, r)
	if err != nil || same != r || &d.filteredContext(same).entries[0] != &rows[0] {
		t.Fatal("unchanged history discarded its displayed list")
	}
	d.contextAgent, d.contextModel = "a", "new"
	list := d.filteredContext(r)
	if d.contextModel != "" || len(list.entries) != 1 || list.entries[0].Agent != "a" {
		t.Fatal("invalid model or wrong same-key session")
	}
	d.ContextQuery = "new"
	if len(d.filteredContext(r).entries) != 0 {
		t.Fatal("query not applied")
	}
	next, err := decodeContextReport([]byte(`{"days":7,"sessions":[{"agent":"b","model":"new"}]}`), r)
	if err != nil || next == r || len(d.filteredContext(next).entries) != 1 || d.contextAgent != "" {
		t.Fatal("changed report retained stale filters")
	}
}
