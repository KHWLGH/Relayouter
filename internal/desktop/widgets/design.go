package widgets

import (
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/usage"
	"github.com/yetone/magpie/relayouter/assets"
)

type palette struct{ Paper, Rail, Ink, Text, Line, Dim, Shade, Soft, Sky, SkyInk, Reverse string }

var Tokens struct {
	Color      struct{ Day, Night palette }
	Sizes      struct{ Sidebar, PagePadding, HeroHeight, SummaryHeight, CompactRow, LogRow, ButtonHeight, CornerRadius float32 }
	Font       struct{ En, Mo string }
	Type       struct{ Hero, Title, Heading, Body, TableNumber, Label float32 }
	Decoration struct {
		EchoOffset [2]float32
		RainSlope  float32
	}
}

var Art ui.ImageSource

var WindowTheme *ui.Theme

var defaultUI, defaultMono string

var Paper, Rail, Ink, Body, Line, Dim, Shade, Soft, Sky, SkyInk, Reverse ui.Color

func LoadDesign() {
	if err := json.Unmarshal(assets.Tokens, &Tokens); err != nil {
		log.Fatal(err)
	}
	// The artboards target 1440×960. Tighten spacing in the desktop shell
	// independently of the text scale used by Windows.
	Tokens.Sizes.ButtonHeight = 28
	Tokens.Sizes.CornerRadius = 6
	Tokens.Type.Body = 14
	Tokens.Sizes.LogRow = 34
	Tokens.Sizes.CompactRow = 32
	Tokens.Type.Title, Tokens.Type.Heading = 19, 15
	defaultUI, defaultMono = Tokens.Font.En, Tokens.Font.Mo
	for family, data := range map[string][]byte{Tokens.Font.En: assets.Inter, Tokens.Font.Mo: assets.Mono} {
		if err := ui.RegisterFont(data, family); err != nil {
			log.Fatal(err)
		}
	}
	var err error
	Art, err = ui.DecodeImage(assets.Overhead)
	if err != nil {
		log.Fatal(err)
	}
	// Pi's filled mark uses currentColor, so the same SVG follows the theme in menus and rows.
	pi, ok := loadMark("pi").(*ui.SVG)
	if !ok {
		pi = Icons["其他扩展"]
	}
	Icons["Pi 包"] = pi
	Theme(false)
}

func Theme(night bool) {
	ApplyAppearance(night, false, "", "")
}

// All windows draw on MyGo's main thread. Start from the original palette
// on every change so switching back also resets fonts and contrast.
func ApplyAppearance(night, contrast bool, family, mono string) {
	p := Tokens.Color.Day
	if night {
		p = Tokens.Color.Night
	}
	Paper, Rail, Ink, Body, Line = ui.Hex(p.Paper), ui.Hex(p.Rail), ui.Hex(p.Ink), ui.Hex(p.Text), ui.Hex(p.Line)
	Dim, Shade, Soft, Sky, SkyInk, Reverse = ui.Hex(p.Dim), ui.Hex(p.Shade), ui.Hex(p.Soft), ui.Hex(p.Sky), ui.Hex(p.SkyInk), ui.Hex(p.Reverse)
	if contrast {
		Body, Dim = Body.Mix(Ink, .55), Dim.Mix(Ink, .55)
		Line, Shade = Line.Mix(Ink, .45), Shade.Mix(Ink, .10)
	}
	WindowTheme = ui.LightTheme()
	if night {
		WindowTheme = ui.DarkTheme()
	}
	t := WindowTheme
	t.TooltipDelay = TipDelay
	t.ScrollbarStyle = ui.ScrollbarStyle{TrackWidth: ScrollGutter, ThumbWidth: 5}
	t.Background, t.Surface, t.SurfaceHover, t.SurfacePressed = Paper, Soft, Shade, Line
	t.Text, t.TextMuted, t.Border = Ink, Body, Line
	t.Accent, t.AccentHover, t.AccentPressed, t.AccentText = Ink, Body, Dim, Reverse
	t.Focus, t.Selection, t.Radius = Ink, Dim.Alpha(.32), 4
	t.Font = Fallback(family, "Noto Sans SC")
	Tokens.Font.En, Tokens.Font.Mo = Fallback(family, defaultUI), Fallback(mono, defaultMono)
}

func Symbol(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24"><path d="` + path + `" stroke="currentColor" stroke-width="1.8" fill="none" stroke-linejoin="round" stroke-linecap="round"/></svg>`))
}

var trashIcon = Symbol("M4 6h16M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7M14 10v7")

var Icons = map[string]*ui.SVG{
	"trash":          trashIcon,
	"回收站":            trashIcon,
	"close":          CloseIcon,
	"model":          Symbol("M12 2l9 5v10l-9 5-9-5V7z M3 7l9 5 9-5 M12 12v10 M7.5 4.5l9 5"),
	"sort":           Symbol("M3 5h12M3 10h9M3 15h5M17 9v12m-4-4 4 4 4-4"),
	"grip":           Symbol("M8 5h1 M15 5h1 M8 12h1 M15 12h1 M8 19h1 M15 19h1"),
	"switch":         Symbol("M4 7h16l-4-4M20 17H4l4 4"),
	"clock":          Symbol("M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0M12 6v6l4 2"),
	"edit":           Symbol("M4 16 16 4l4 4L8 20H4z M13 7l4 4M13 20h8"),
	"test":           Symbol("M3 12h5l3-8 4 16 2-8h4"),
	"start":          Symbol("M6 4l14 8-14 8z"),
	"stop":           Symbol("M5 5h14v14H5z"),
	"plus":           Symbol("M12 4v16M4 12h16"),
	"pin":            Symbol("M9 4h6l-1 6 4 4v1H6v-1l4-4zM12 15v6"),
	"tray":           Symbol("M3 14l3-9h12l3 9v5H3zM3 14h5l2 2h4l2-2h5"),
	"sun":            Symbol("M16 12a4 4 0 1 1-8 0 4 4 0 1 1 8 0M12 2v2M12 20v2M2 12h2M20 12h2M5 5l1.5 1.5M17.5 17.5 19 19M5 19l1.5-1.5M17.5 6.5 19 5"),
	"额度":             Symbol("M3 6h18v14H3zM3 6l14-3v3M21 11h-6v4h6"),
	"上下文":            Symbol("M2 7l10-5 10 5-10 5zM2 12l10 5 10-5M2 17l10 5 10-5"),
	"技能":             Symbol("M13 2 4 14h7l-1 8 10-13h-8z"),
	"记忆":             Symbol("M5 4a2 2 0 0 1 2-2h12v20H7a2 2 0 0 1-2-2z M5 20a2 2 0 0 1 2-2h12 M10 2v9l3-2 3 2V2"),
	"指令集":            Symbol("M5 3h10l4 4v14H5z M14 3v5h5 M8 12h8 M8 16h5"),
	"项目":             Symbol("M3 6h7l2 2h9v12H3z M3 10h18"),
	"子 Agent":        Symbol("M10 9a3 3 0 1 1-6 0 3 3 0 0 1 6 0 M2 20v-2a5 5 0 0 1 10 0v2 M15 8h6 M18 5v6 M15 14h2a4 4 0 0 1 4 4v2"),
	"命令":             Symbol("M4 5l7 7-7 7 M12 19h8"),
	"规则":             Symbol("M4 6l2 2 3-4 M4 16l2 2 3-4 M13 6h8 M13 16h8"),
	"Hooks":          Symbol("M12 8v8a5 5 0 0 1-10 0v-4l3 3 M9 5a3 3 0 1 0 6 0 3 3 0 1 0-6 0 M12 12h9l-3-3 M21 12l-3 3"),
	"环境变量":           Symbol("M8 3H6a2 2 0 0 0-2 2v5l-2 2 2 2v5a2 2 0 0 0 2 2h2 M16 3h2a2 2 0 0 1 2 2v5l2 2-2 2v5a2 2 0 0 1-2 2h-2 M9 9l6 6 M15 9l-6 6"),
	"MCP 服务":         Symbol("M8 3H3v5h5zM21 3h-5v5h5zM9 16h6v5H9zM5 8v4h14V8M12 12v4"),
	"collapse":       Symbol("M2 4H22V20H2z M9 4V20 M17 9l-3 3 3 3"),
	"Agents":         Symbol("M3 3h18v18H3z M7 8l4 4-4 4 M13 16h4"),
	"Sessions":       Symbol("M3 3h18v14H10l-5 4v-4H3z M7 8h10 M7 12h6"),
	"Library":        Symbol("M3 4h7l2 2 2-2h7v15h-7l-2 2-2-2H3z M12 6v15"),
	"Artifacts":      Symbol("M3 3h7v9H3z M14 3h7v5h-7z M14 12h7v9h-7z M3 16h7v5H3z"),
	"03-Providers":   Symbol("M4 7h11v6H4z M9 13v3a4 4 0 0 0 4 4h7 M6 3v4 M13 3v4 M18 18l2 2-2 2"),
	"Gateway":        Symbol("M4 21V3H20v18 M8 21V7h8v14 M12 14h1"),
	"网关密钥":           Symbol("M16 3a5 5 0 1 1-2.7 9.2L5 20.5H2V17l8.8-8.5A5 5 0 0 1 16 3 M16 7h.5 M6 14l2.5 2.5"),
	"路由组":            Symbol("M9 3h6v5H9zM3 16h6v5H3zM15 16h6v5h-6zM6 16v-4h12v4M12 8v4"),
	"请求路由":           Symbol("M4 6h13l-3-3M17 6l-3 3M20 18H7l3-3M7 18l3 3"),
	"脱敏记录":           Symbol("M12 2l8 3v6c0 4-3 8-8 11-5-3-8-7-8-11V5zM8 11h.5M12 11h.5M16 11h.5"),
	"插件":             Symbol("M3 4h6a3 3 0 1 1 6 0h5v6a3 3 0 1 0 0 6v5h-6a3 3 0 1 0-6 0H3v-6a3 3 0 1 0 0-6z"),
	"Claude 插件":      Symbol("M12 2v20M2 12h20M5 5l14 14M5 19 19 5M3 8l18 8M8 3l8 18M3 16l18-8M8 21l8-18"),
	"Codex 插件":       Symbol("M3 5h18v14H3zM7 9l3 3-3 3M13 15h4"),
	"Antigravity 插件": Symbol("M3 19 10 4h4l7 15M6 14h12"),
	"其他扩展":           Symbol("M3 4h7v7H3zM14 4h7v7h-7zM3 15h7v6H3zM14 18h7M17.5 14.5v7"),
	"01-Usage":       Symbol("M3 20H21 M5 16V10 M10 16V4 M15 16V12 M20 16V7"),
	"02-Requests":    Symbol("M9 5H21 M9 12H21 M9 19H21 M3 5H4 M3 12H4 M3 19H4"),
	"Advanced":       Symbol("M3 7h5m4 0h9M3 17h9m4 0h5M12 7a2 2 0 1 0-4 0 2 2 0 1 0 4 0 M16 17a2 2 0 1 0-4 0 2 2 0 1 0 4 0"),
	"date":           Symbol("M3 5h18v16H3z M3 10h18 M7 3v4 M17 3v4"),
	"copy":           Symbol("M8 8h12v13H8z M4 16H3V3h12v2"),
	"export":         Symbol("M5 15v5h14v-5 M12 3v12 M7 10l5 5 5-5"),
	"folder":         Symbol("M3 5h7l2 3h9v12H3z"),
	"tag":            Symbol("M3 3h9l10 10-9 9L3 12z M8 8a.7.7 0 1 0 1.4 0 .7.7 0 1 0-1.4 0"),
	"details":        Symbol("M12 2a10 10 0 1 0 0 20 10 10 0 1 0 0-20 M12 10v7 M12 7v.3"),
	"up":             Symbol("M5 19 19 5 M6 5h13v13"),
	"down":           Symbol("M5 5 19 19 M6 19h13v-13"),
	"next":           Symbol("M4 12h16 M14 6l6 6-6 6"),
	"prev":           Symbol("M4 12h16 M10 6l-6 6 6 6"),
	"ok":             Symbol("M4 12l5 5L20 6"),
	"refresh":        Symbol("M21 11a9 9 0 1 0-2 7 M21 4v7h-7"),
	"账本":             Symbol("M6 3h14v18H6a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2 M4 19a2 2 0 0 1 2-2h14 M8 7h8 M8 11h5"),
	"reveal":         Symbol("M2 12Q6 5 12 5T22 12Q18 19 12 19T2 12Z M15 12a3 3 0 1 1-6 0 3 3 0 1 1 6 0"),
	"mask":           Symbol("M3 3L21 21 M10 5Q17 4 22 12Q21 14 19 15 M5 8Q3 10 2 12Q7 21 16 18 M9 10Q8 16 14 15"),
}

func Icon(c *ui.Context, id string, size float32, color ui.Color) {
	ui.Icon(c, Icons[id]).Size(size, size).TextColor(color).Shrink(0)
}

func Label(c *ui.Context, s string, size float32, color ui.Color) ui.Element {
	t := ui.Text(c, s).FontSize(size).TextColor(color).SingleLine()
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			t.Font(c.Theme().Font)
			break
		}
	}
	return t
}

func Heading(c *ui.Context, s string) ui.Element {
	return Label(c, s, Tokens.Type.Heading, Ink).FontWeight(700)
}

func Flex(e ui.Element) ui.Element { return e.Grow(1).Basis(0).MinWidth(0) }

func Rule(c *ui.Context) { ui.Box(c).FillWidth().Height(1).Shrink(0).Background(Line) }

func SelectionMark(c *ui.Context, rowHeight float32) {
	const height = 20
	ui.Box(c).Absolute().Left(0).Top((rowHeight-height)/2).Size(3, height).
		Radius(2).Background(Ink).IgnoreInput(true)
}

func Row(c *ui.Context, h float32) ui.Element {
	return ui.Row(c).FillWidth().Height(h).Shrink(0).AlignItems(ui.Center)
}

func Action(c *ui.Context, key string, fn func()) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Label(key).Cursor(ui.CursorPointer).Radius(Tokens.Sizes.CornerRadius).OnClick(fn)
	if b.Hovered() {
		b.Background(Shade)
	}
	return b
}

func Button(c *ui.Context, title string, primary bool, fn func()) ui.Element {
	return IconButton(c, "", title, primary, fn)
}

func Quick(c *ui.Context, icon, label string, run func()) ui.Element {
	return Tip(c, IconAction(c, icon, label, run), label)
}

func IconAction(c *ui.Context, icon, label string, run func()) ui.Element {
	return Action(c, label, run).Size(28, 28).Shrink(0).Children(func() {
		Icon(c, icon, 16, Body)
	})
}

func IconButton(c *ui.Context, icon, title string, primary bool, fn func()) ui.Element {
	b := Action(c, title, fn).PaddingX(10).Height(Tokens.Sizes.ButtonHeight)
	color := Ink
	if primary {
		color = Reverse
		b.Background(Ink)
		if b.Hovered() {
			b.Background(Body)
		}
	} else {
		b.Border(1, Line)
	}
	return b.Gap(5).Children(func() {
		if icon != "" {
			Icon(c, icon, 15, color)
		}
		Label(c, title, 13, color)
	})
}

func TabButton(c *ui.Context, name string, active bool, fn func()) {
	TabControl(c, name, name, active, fn)
}

func TabControl(c *ui.Context, key, name string, active bool, fn func()) ui.Element {
	return Action(c, key, fn).Height(31).PaddingX(6).Children(func() {
		if active {
			Label(c, name, 14, Ink).FontWeight(650)
			ui.Box(c).Absolute().Left(6).Right(6).Bottom(0).Height(2).Background(Ink)
		} else {
			Label(c, name, 14, Body)
		}
	})
}

func Number(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func CompactNum(n int) (string, string) {
	if u := UsageUnits.Load(); u != nil && u.Chinese {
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

func ShortNum(n int) string {
	s, u := CompactNum(n)
	if u != "" {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s + u
}

func Seconds(n int64) string {
	if n <= 0 {
		return "—"
	}
	return fmt.Sprintf("%.2f s", float64(n)/1000)
}

func Display(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func Pct(rate float64) string { return fmt.Sprintf("%.1f%%", rate*100) }

var Periods = map[usage.Period]string{usage.Today: "今天", LastDay: "24 小时", usage.Week: "近 7 天", usage.Month: "近 30 天", usage.All: "全部"}
