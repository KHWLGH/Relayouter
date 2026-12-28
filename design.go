package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
)

//go:embed assets/overhead.png
var overhead []byte

//go:embed assets/inter.ttf
var inter []byte

//go:embed assets/dmmono.ttf
var mono []byte

//go:embed assets/Relayouter.tokens.json
var spec []byte

type palette struct{ Paper, Rail, Ink, Text, Line, Dim, Shade, Soft, Sky, SkyInk, Reverse string }

var tokens struct {
	Color      struct{ Day, Night palette }
	Sizes      struct{ Sidebar, PagePadding, HeroHeight, SummaryHeight, CompactRow, LogRow, ButtonHeight, CornerRadius float32 }
	Font       struct{ En, Mo string }
	Type       struct{ Hero, Title, Heading, Body, TableNumber, Label float32 }
	Decoration struct {
		EchoOffset [2]float32
		RainSlope  float32
	}
}
var art ui.ImageSource
var windowTheme *ui.Theme
var paper, rail, ink, body, line, dim, shade, soft, sky, skyInk, reverse ui.Color

func loadDesign() {
	if err := json.Unmarshal(spec, &tokens); err != nil {
		log.Fatal(err)
	}
	// The artboards target 1440×960. Tighten spacing in the desktop shell
	// independently of the text scale used by Windows.
	tokens.Sizes.ButtonHeight = 31
	tokens.Sizes.LogRow = 39
	tokens.Sizes.CompactRow = 32
	tokens.Type.Title, tokens.Type.Heading = 22, 16
	for family, data := range map[string][]byte{tokens.Font.En: inter, tokens.Font.Mo: mono} {
		if err := ui.RegisterFont(data, family); err != nil {
			log.Fatal(err)
		}
	}
	var err error
	art, err = ui.DecodeImage(overhead)
	if err != nil {
		log.Fatal(err)
	}
	theme(false)
}

func theme(night bool) {
	p := tokens.Color.Day
	if night {
		p = tokens.Color.Night
	}
	paper, rail, ink, body, line = ui.Hex(p.Paper), ui.Hex(p.Rail), ui.Hex(p.Ink), ui.Hex(p.Text), ui.Hex(p.Line)
	dim, shade, soft, sky, skyInk, reverse = ui.Hex(p.Dim), ui.Hex(p.Shade), ui.Hex(p.Soft), ui.Hex(p.Sky), ui.Hex(p.SkyInk), ui.Hex(p.Reverse)
	windowTheme = ui.LightTheme()
	if night {
		windowTheme = ui.DarkTheme()
	}
	t := windowTheme
	t.Background, t.Surface, t.SurfaceHover, t.SurfacePressed = paper, soft, shade, line
	t.Text, t.TextMuted, t.Border = ink, body, line
	t.Accent, t.AccentHover, t.AccentPressed, t.AccentText = ink, body, dim, reverse
	t.Focus, t.Selection, t.Radius = ink, dim.Alpha(.32), 4
	t.Font = "Noto Sans SC"
}

// Paths from the Navigation and Usage groups of 01-01-Usage.svg.
func symbol(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24"><path d="` + path + `" stroke="currentColor" stroke-width="1.8" fill="none" stroke-linejoin="round" stroke-linecap="round"/></svg>`))
}

var icons = map[string]*ui.SVG{
	"collapse":     symbol("M2 4H22V20H2z M9 4V20 M17 9l-3 3 3 3"),
	"Agents":       symbol("M3 3h18v18H3z M7 8l4 4-4 4 M13 16h4"),
	"Sessions":     symbol("M3 3h18v14H10l-5 4v-4H3z M7 8h10 M7 12h6"),
	"Library":      symbol("M3 4h7l2 2 2-2h7v15h-7l-2 2-2-2H3z M12 6v15"),
	"Artifacts":    symbol("M3 3h7v9H3z M14 3h7v5h-7z M14 12h7v9h-7z M3 16h7v5H3z"),
	"03-Providers": symbol("M4 7h11v6H4z M9 13v3a4 4 0 0 0 4 4h7 M6 3v4 M13 3v4 M18 18l2 2-2 2"),
	"Gateway":      symbol("M4 21V3H20v18 M8 21V7h8v14 M12 14h1"),
	"网关密钥":         symbol("M16 3a5 5 0 1 1-2.7 9.2L5 20.5H2V17l8.8-8.5A5 5 0 0 1 16 3 M16 7h.5 M6 14l2.5 2.5"),
	"路由组":          symbol("M9 3h6v5H9zM3 16h6v5H3zM15 16h6v5h-6zM6 16v-4h12v4M12 8v4"),
	"请求路由":         symbol("M4 6h13l-3-3M17 6l-3 3M20 18H7l3-3M7 18l3 3"),
	"脱敏记录":         symbol("M12 2l8 3v6c0 4-3 8-8 11-5-3-8-7-8-11V5zM8 11h.5M12 11h.5M16 11h.5"),
	"插件":           symbol("M3 4h6a3 3 0 1 1 6 0h5v6a3 3 0 1 0 0 6v5h-6a3 3 0 1 0-6 0H3v-6a3 3 0 1 0 0-6z"),
	"01-Usage":     symbol("M3 20H21 M5 16V10 M10 16V4 M15 16V12 M20 16V7"),
	"02-Requests":  symbol("M9 5H21 M9 12H21 M9 19H21 M3 5H4 M3 12H4 M3 19H4"),
	"Advanced":     symbol("M3 7h5m4 0h9M3 17h9m4 0h5M12 7a2 2 0 1 0-4 0 2 2 0 1 0 4 0 M16 17a2 2 0 1 0-4 0 2 2 0 1 0 4 0"),
	"date":         symbol("M3 5h18v16H3z M3 10h18 M7 3v4 M17 3v4"),
	"copy":         symbol("M8 8h12v13H8z M4 16H3V3h12v2"),
	"export":       symbol("M5 15v5h14v-5 M12 3v12 M7 10l5 5 5-5"),
	"folder":       symbol("M3 5h7l2 3h9v12H3z"),
	"tag":          symbol("M3 3h9l10 10-9 9L3 12z M8 8a.7.7 0 1 0 1.4 0 .7.7 0 1 0-1.4 0"),
	"details":      symbol("M12 2a10 10 0 1 0 0 20 10 10 0 1 0 0-20 M12 10v7 M12 7v.3"),
	"up":           symbol("M5 19 19 5 M6 5h13v13"),
	"down":         symbol("M5 5 19 19 M6 19h13v-13"),
	"next":         symbol("M4 12h16 M14 6l6 6-6 6"),
	"prev":         symbol("M4 12h16 M10 6l-6 6 6 6"),
	"ok":           symbol("M4 12l5 5L20 6"),
	"refresh":      symbol("M21 11a9 9 0 1 0-2 7 M21 4v7h-7"),
	"reveal":       symbol("M2 12Q6 5 12 5T22 12Q18 19 12 19T2 12Z M15 12a3 3 0 1 1-6 0 3 3 0 1 1 6 0"),
	"mask":         symbol("M3 3L21 21 M10 5Q17 4 22 12Q21 14 19 15 M5 8Q3 10 2 12Q7 21 16 18 M9 10Q8 16 14 15"),
}

func icon(c *ui.Context, id string, size float32, color ui.Color) {
	ui.Icon(c, icons[id]).Size(size, size).TextColor(color).Shrink(0)
}
func label(c *ui.Context, s string, size float32, color ui.Color) ui.Element {
	t := ui.Text(c, s).FontSize(size).TextColor(color).SingleLine()
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			t.Font("Noto Sans SC")
			break
		}
	}
	return t
}
func heading(c *ui.Context, s string) ui.Element {
	return label(c, s, tokens.Type.Heading, ink).FontWeight(700)
}
func flex(e ui.Element) ui.Element { return e.Grow(1).Basis(0).MinWidth(0) }
func rule(c *ui.Context)           { ui.Box(c).FillWidth().Height(1).Shrink(0).Background(line) }
func row(c *ui.Context, h float32) ui.Element {
	return ui.Row(c).FillWidth().Height(h).Shrink(0).AlignItems(ui.Center)
}
func action(c *ui.Context, key string, fn func()) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Label(key).Cursor(ui.CursorPointer).Radius(tokens.Sizes.CornerRadius).OnClick(fn)
	if b.Hovered() {
		b.Background(shade)
	}
	return b
}
func button(c *ui.Context, title string, primary bool, fn func()) ui.Element {
	b := action(c, title, fn).PaddingX(12).Height(tokens.Sizes.ButtonHeight)
	color := ink
	if primary {
		color = reverse
		b.Background(ink)
		if b.Hovered() {
			b.Background(body)
		}
	} else {
		b.Border(1, line)
	}
	return b.Children(func() { label(c, title, 14, color) })
}
func tabButton(c *ui.Context, name string, active bool, fn func()) {
	tabControl(c, name, name, active, fn)
}
func usageTabButton(c *ui.Context, name string, active bool, fn func()) {
	tabControl(c, "用量 "+name, name, active, fn)
}
func tabControl(c *ui.Context, key, name string, active bool, fn func()) ui.Element {
	return action(c, key, fn).Height(37).PaddingX(7).Children(func() {
		if active {
			label(c, name, 15, ink).FontWeight(700)
			ui.Box(c).Absolute().Left(6).Right(6).Bottom(0).Height(2).Background(ink)
		} else {
			label(c, name, 15, body)
		}
	})
}
func number(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
func compactNum(n int) (string, string) {
	if u := usageUnits.Load(); u != nil && u.chinese {
		switch {
		case n >= 1e8:
			return fmt.Sprintf("%.2f", float64(n)/1e8), "亿"
		case n >= 1e4:
			return fmt.Sprintf("%.1f", float64(n)/1e4), "万"
		default:
			return strconv.Itoa(n), ""
		}
	}
	for _, item := range []struct {
		unit  string
		scale int
	}{{"T", 1e12}, {"B", 1e9}, {"M", 1e6}, {"K", 1e3}} {
		if n >= item.scale {
			return fmt.Sprintf("%.2f", float64(n)/float64(item.scale)), item.unit
		}
	}
	return strconv.Itoa(n), ""
}
func shortNum(n int) string {
	s, u := compactNum(n)
	if u != "" {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s + u
}
func seconds(n int64) string {
	if n <= 0 {
		return "—"
	}
	return fmt.Sprintf("%.2f s", float64(n)/1000)
}
func display(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
func pct(rate float64) string { return fmt.Sprintf("%.1f%%", rate*100) }

var periods = map[usage.Period]string{usage.Today: "今天", lastDay: "24 小时", usage.Week: "近 7 天", usage.Month: "近 30 天", usage.All: "全部"}
