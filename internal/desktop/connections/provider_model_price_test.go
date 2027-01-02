package connections

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/internal/desktop/core"
	"github.com/yetone/magpie/relayouter/internal/desktop/widgets"
)

type modelPriceHost struct {
	*providerEditorHost
	usage int
}

func (h *modelPriceHost) RepriceUsage() { h.usage++ }

func changeModelField(t *testing.T, tt *ui.Tester, label, value string) {
	t.Helper()
	clickModelControl(t, tt, label)
	tt.Key(ui.Cmd, ui.KeyA)
	if value == "" {
		tt.Key(0, ui.KeyBackspace)
	} else {
		tt.Type(value)
	}
	tt.Frame()
}

func TestProviderModelPriceUsage(t *testing.T) {
	const id = "lab/synthetic-usage"
	read := modelFixture(t, "http://127.0.0.1:1", []string{id, "other"}, nil)
	widgets.LoadDesign()
	h := &modelPriceHost{providerEditorHost: &providerEditorHost{t: t}}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	live, err := provider.Find(read().ID)
	if err != nil {
		t.Fatal(err)
	}
	live.PriceRate = 3
	if err := provider.Save(*live); err != nil {
		t.Fatal(err)
	}
	ref := live.ID + "/" + id
	global := provider.AnyPriceKey(id)
	if err := provider.SetModelPrice(global, &catalog.Price{Input: 7, Output: 11}); err != nil {
		t.Fatal(err)
	}
	record := usage.Record{Provider: live.ID, Model: id, Input: 100000, Time: time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)}
	checkCost := func(r usage.Record, want float64) {
		t.Helper()
		got := usage.NewPricer()([]usage.Record{r})
		if got.Calls != 1 || math.Abs(got.Cost-want) > 1e-10 {
			t.Fatalf("historical cost %v, want %v", got.Cost, want)
		}
	}
	checkCost(record, .7)
	open := func() *ui.Tester {
		mountedModelEditor(&d, read()).editDraftPrice(id)
		return ui.NewTester(func(c *ui.Context) {
			c.SetTheme(widgets.WindowTheme)
			ui.Column(c).Fill().Children(func() { h.sheet.Body(c) })
		}, 442, 810)
	}
	tt := open()
	changeModelField(t, tt, "输入单价", "2")
	if _, err := h.sheet.Apply(t.Context()); err == nil {
		t.Fatal("saved one missing rate without a list price")
	}
	changeModelField(t, tt, "输出单价", "4")
	changeModelField(t, tt, "缓存读取单价", "0.5")
	clickModelControl(t, tt, "长上下文阶梯价")
	changeModelField(t, tt, "阶梯阈值", "100k")
	changeModelField(t, tt, "长上下文输入单价", "5")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := h.sheet.Apply(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled edit", err)
	}
	checkCost(record, .7)
	applyModelSheet(t, h.sheet)
	checkCost(record, .2)
	long := record
	long.CacheRead, long.Output = 10000, 1000
	checkCost(long, .509)
	info := read()
	if priced := info.modelsIn("单独定价", ""); h.usage != 1 || len(priced) != 1 || priced[0].ID != id || !info.Allowed[id] {
		t.Fatal("model pricing did not refresh related views")
	}
	other := record
	other.Provider = "another-synthetic-provider"
	checkCost(other, .7)
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("stale pricing form accepted", err)
	}
	tt = open()
	if changed := applyModelSheet(t, h.sheet); changed != "" || h.usage != 1 {
		t.Fatal("unchanged form recalculated costs")
	}
	clickModelControl(t, tt, "恢复默认价格")
	if err := provider.SetModelPrice(ref, &catalog.Price{Input: 2, Output: 4, CacheRead: 9}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sheet.Apply(t.Context()); !errors.Is(err, core.ErrChanged) {
		t.Fatal("restore erased a concurrent cache-rate change", err)
	}
	tt = open()
	changeModelField(t, tt, "输入单价", "0")
	changeModelField(t, tt, "输出单价", "0")
	changeModelField(t, tt, "缓存读取单价", "0")
	applyModelSheet(t, h.sheet)
	checkCost(record, 0)
	if _, ok := settings.Ref().ModelPrices[ref]; !ok {
		t.Fatal("zero price removed the override")
	}
	tt = open()
	clickModelControl(t, tt, "恢复默认价格")
	applyModelSheet(t, h.sheet)
	checkCost(record, .7)
	if _, ok := settings.Ref().ModelPrices[ref]; ok || len(settings.Ref().ModelPrices) != 1 || h.usage != 3 {
		t.Fatal("restore did not remove just the supplier override or refresh usage")
	}
}

func TestProviderModelPriceFields(t *testing.T) {
	list := catalog.Price{Input: 1.223456789, Output: 5, CacheRead: .1, CacheWrite: 2, Tiers: []catalog.Tier{
		{Above: 50000, Input: 4, Output: 10, CacheRead: 1, CacheWrite: 2, CacheWrite1h: 9},
		{Above: 200000, Input: 8, Output: 18},
	}}
	info := modelPricing{list: &list}
	fields := modelPriceFields{base: modelRates{"", "3", "", "", "7"}, above: "128k", long: modelRates{"6"}}
	price, err := fields.price(info)
	if err != nil || price.Input != list.Input || price.Output != 3 || price.CacheRead != .1 || price.CacheWrite1h != 7 ||
		price.Tiers[0].Above != 128000 || price.Tiers[0].CacheWrite1h != 9 || price.Tiers[1] != list.Tiers[1] || list.Tiers[0].Input != 4 {
		t.Fatal("partial list or tier override", price, err)
	}
	info.saved, info.custom = settings.StatedPrice(*price), true
	next, err := priceFields(price).price(info)
	if err != nil || !reflect.DeepEqual(price, next) {
		t.Fatal("editing a saved price lost precision or tiers", next, err)
	}
	for _, invalid := range []string{"-1", "NaN", "Inf", "1e999", "xx"} {
		bad := fields
		bad.long[3] = invalid
		if _, err := bad.price(info); err == nil {
			t.Fatal("invalid tier price", invalid)
		}
	}
	for _, threshold := range []string{"0", "-2", "200k", "1m", "nan"} {
		bad := fields
		bad.above = threshold
		if _, err := bad.price(info); err == nil {
			t.Fatal("threshold overwrote a later tier", threshold)
		}
	}
	if result, err := (modelPriceFields{above: "  "}).price(info); err != nil || result != nil {
		t.Fatal("cleared price was not a reset")
	}
}

func TestProviderModelPriceLayout(t *testing.T) {
	const id = "lab/claude-synthetic-long-context"
	read := modelFixture(t, "http://127.0.0.1:1", []string{id}, nil)
	price := catalog.Price{Input: 2, Output: 8, CacheRead: 0.1, CacheWrite: 2.5, CacheWrite1h: 4,
		Tiers: []catalog.Tier{{Above: 128000, Input: 4, Output: 12, CacheRead: 0.2, CacheWrite: 5, CacheWrite1h: 8}}}
	if err := provider.SetModelPrice(read().ID+"/"+id, &price); err != nil {
		t.Fatal(err)
	}
	widgets.LoadDesign()
	defer widgets.Theme(false)
	p := read()
	h := &providerEditorHost{t: t}
	d := Manager{Host: h, Runtime: &core.Runtime{Ctx: t.Context()}}
	for _, size := range []struct {
		w, h  int
		scale float32
	}{{560, 420, 1}, {660, 600, 1.5}, {1200, 780, 2}} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%dx%d/dark=%t", size.w, size.h, dark), func(t *testing.T) {
				widgets.Theme(dark)
				mountedModelEditor(&d, p).editDraftPrice(id)
				tt := ui.NewTester(func(c *ui.Context) {
					c.SetTheme(widgets.WindowTheme)
					ui.Column(c).Width(510).FillHeight().Background(widgets.Paper).PaddingX(26).Font(widgets.Tokens.Font.En).Children(func() {
						widgets.Row(c, 66).Children(func() { widgets.Label(c, h.sheet.Title, 24, widgets.Ink).FontWeight(700) })
						widgets.Rule(c)
						widgets.ScrollPage(c, "form", func() {
							ui.Box(c).Height(20)
							h.sheet.Body(c)
						})
						widgets.Rule(c)
						widgets.Row(c, 66).Gap(12).Justify(ui.End).Children(func() {
							widgets.Button(c, "取消", false, func() {})
							widgets.Button(c, widgets.Fallback(h.sheet.Submit, "保存"), true, func() {})
						})
					})
				}, size.w, size.h)
				tt.SetScale(size.scale)
				tt.SetDark(dark)
				tt.Frame()
				check := func(label string) ui.Rect {
					t.Helper()
					r, found := tt.Find(label)
					if !found || r.X < 25 || r.X+r.W > 485 || r.W < 40 || r.Y < 66 || r.Y+r.H > float32(size.h-66) {
						t.Fatalf("unreachable %s: %+v", label, r)
					}
					return r
				}
				check("恢复默认价格")
				check("写入 1 小时单价")
				check("阶梯阈值")
				left, right := check("输入单价"), check("输出单价")
				if left.X+left.W >= right.X {
					t.Fatal("overlapping rates")
				}
				last, _ := tt.Find("长上下文写入 1 小时单价")
				tt.Scroll(32, 175, 0, max(0, last.Y+last.H-float32(size.h-80)))
				tt.Frame()
				check("阶梯阈值")
				check("长上下文写入 1 小时单价")
				if r, ok := tt.Find("保存"); !ok || r.Y+r.H > float32(size.h) {
					t.Fatal("save was scrolled out of the panel")
				}
			})
		}
	}
}
