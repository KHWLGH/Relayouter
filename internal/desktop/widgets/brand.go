package widgets

import (
	"bytes"
	"strings"
	"sync"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

var knownMarks = map[string]string{
	"codex": "codex-color", "claude": "claudecode-color", "claude code": "claudecode-color",
	"agy": "antigravity-color", "antigravity": "antigravity-color", "antigravity cli": "antigravity-color",
	"gemini": "geminicli-color", "gemini cli": "geminicli-color", "google": "google-color",
	"deepseek": "deepseek-color", "qwen": "qwen-color", "copilot": "copilot-color", "kiro": "kiro-color",
}

type brandImage struct{ source ui.ImageSource }

var marks sync.Map

func loadMark(id string) ui.ImageSource {
	if cached, ok := marks.Load(id); ok {
		return cached.(brandImage).source
	}
	data := magpieapi.Icon(id)
	var source ui.ImageSource
	if bytes.HasPrefix(data, []byte("\x89PNG")) {
		source, _ = ui.DecodeImage(data)
	} else if len(data) > 0 {
		data = bytes.ReplaceAll(data, []byte(`"1em"`), []byte(`"24"`))
		if svg, err := ui.ParseSVG(data); err == nil {
			source = svg
		}
	}
	marks.Store(id, brandImage{source})
	return source
}

// Use the same identity in the resource grid, the catalog and the header.
func Brand(c *ui.Context, id, icon string, size float32) {
	base, _, _ := strings.Cut(strings.ToLower(id), "#")
	base, _, _ = strings.Cut(base, "@wsl:")
	if icon == "" || icon == "generic" {
		icon = Fallback(knownMarks[base], base)
	}
	source := loadMark(icon)
	if source != nil {
		ui.Box(c).Size(size, size).Shrink(0).Background(ui.Hex("#FFFFFF")).Radius(size * .23).Center().Children(func() {
			ui.Image(c, source).Size(size*.88, size*.88).TextColor(ui.Hex("#191919"))
		})
		return
	}
	// Independent extensions may ship no artwork. Use a stable monogram.
	name := strings.TrimPrefix(base, "plugin:")
	letters := []rune(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToUpper(r)
		}
		return -1
	}, name))
	abbr := Fallback(string(letters[:min(2, len(letters))]), "?")
	ui.Box(c).Size(size, size).Shrink(0).Background(Paper).Border(1, Line).Radius(size * .25).Center().Children(func() {
		Label(c, abbr, size*.41, Ink).FontWeight(700)
	})
}
