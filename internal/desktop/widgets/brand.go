package widgets

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/relayouter/internal/magpieapi"
)

var knownMarks = map[string]string{
	"codex": "codex-color", "claude": "claudecode-color", "claude code": "claudecode-color",
	"agy": "antigravity-color", "antigravity": "antigravity-color", "antigravity cli": "antigravity-color",
	"gemini": "geminicli-color", "gemini cli": "geminicli-color", "google": "google-color",
	"deepseek": "deepseek-color", "qwen": "qwen-color", "copilot": "copilot-color", "kiro": "kiro-color",
}

type brandImage struct {
	source ui.ImageSource
	retry  time.Time
}

var marks sync.Map

func loadMark(id string) ui.ImageSource {
	if cached, ok := marks.Load(id); ok {
		mark := cached.(brandImage)
		if mark.retry.IsZero() || time.Now().Before(mark.retry) {
			return mark.source
		}
	}
	source, _ := DecodeBrand(magpieapi.Icon(id))
	mark := brandImage{source: source}
	if source == nil && strings.HasPrefix(id, "file:") {
		// A synced provider can arrive before its picture.
		mark.retry = time.Now().Add(5 * time.Second)
	}
	marks.Store(id, mark)
	return source
}

var invalidPicture = errors.New("无法显示图片，请选择 PNG、JPEG、GIF、WebP、ICO 或 SVG")

// DecodeBrand is shared by the native picker preview and saved marks.
// MyGo renders SVG shapes itself and decodes only the first GIF frame.
func DecodeBrand(data []byte) (ui.ImageSource, error) {
	if len(data) == 0 || len(data) > provider.MaxIcon {
		return nil, invalidPicture
	}
	switch http.DetectContentType(data) {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return brandBitmap(data)
	case "image/x-icon", "image/vnd.microsoft.icon":
		return brandICO(data)
	}
	if bytes.Contains(bytes.ToLower(data[:min(1024, len(data))]), []byte("<svg")) {
		data = bytes.ReplaceAll(data, []byte(`"1em"`), []byte(`"24"`))
		if svg, err := ui.ParseSVG(data); err == nil {
			return svg, nil
		}
	}
	return nil, invalidPicture
}

func brandBitmap(data []byte) (ui.ImageSource, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, invalidPicture
	}
	if cfg.Width > (16<<20)/cfg.Height {
		return nil, errors.New("图片分辨率过高，请选择不超过 1600 万像素的图片")
	}
	b, err := ui.DecodeBitmapScaled(data, 256)
	if err != nil {
		return nil, invalidPicture
	}
	return b, nil
}

// An ICO directory references PNGs or bottom-up Windows icon bitmaps.
// Prefer the largest frame and bound the offsets before slicing the file.
func brandICO(data []byte) (ui.ImageSource, error) {
	if len(data) < 6 {
		return nil, invalidPicture
	}
	le := binary.LittleEndian
	count := int(le.Uint16(data[4:]))
	if count == 0 || count > (len(data)-6)/16 {
		return nil, invalidPicture
	}
	var frame []byte
	best := 0
	for i := range count {
		entry := data[6+16*i:]
		size, offset := le.Uint32(entry[8:]), le.Uint32(entry[12:])
		if size == 0 || uint64(offset)+uint64(size) > uint64(len(data)) {
			continue
		}
		side := int(entry[0])
		if side == 0 {
			side = 256
		}
		if score := side*256 + int(le.Uint16(entry[6:])); score > best {
			best, frame = score, data[offset:offset+size]
		}
	}
	if bytes.HasPrefix(frame, []byte("\x89PNG\r\n\x1a\n")) {
		return brandBitmap(frame)
	}
	return iconBitmap(frame)
}

func iconBitmap(data []byte) (ui.ImageSource, error) {
	le := binary.LittleEndian
	if len(data) < 40 || le.Uint32(data) != 40 || le.Uint32(data[16:]) != 0 {
		return nil, invalidPicture
	}
	w, h := int(le.Uint32(data[4:])), int(le.Uint32(data[8:]))/2
	if w < 1 || w > 256 || h < 1 || h > 256 {
		return nil, invalidPicture
	}
	bits := int(le.Uint16(data[14:]))
	colors := 0
	switch bits {
	case 1, 4, 8:
		colors = 1 << bits
		if used := le.Uint32(data[32:]); used > 0 && used < uint32(colors) {
			colors = int(used)
		}
	case 24, 32:
	default:
		return nil, invalidPicture
	}
	start, stride := 40+4*colors, (w*bits+31)/32*4
	if len(data) < start+h*stride {
		return nil, invalidPicture
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	hasAlpha := false
	for y := range h {
		row := data[start+y*stride:]
		for x := range w {
			pixel := row[x*bits/8:]
			if colors > 0 {
				index := int(pixel[0]>>(8-bits-x*bits%8)) & (1<<bits - 1)
				if index >= colors {
					return nil, invalidPicture
				}
				pixel = data[40+index*4:]
			}
			var alpha byte
			if bits == 32 {
				alpha = pixel[3]
				hasAlpha = hasAlpha || alpha != 0
			}
			img.SetNRGBA(x, h-1-y, color.NRGBA{R: pixel[2], G: pixel[1], B: pixel[0], A: alpha})
		}
	}
	if !hasAlpha {
		mask, pitch := data[start+h*stride:], (w+31)/32*4
		for y := range h {
			for x := range w {
				at := y*pitch + x/8
				if at >= len(mask) || mask[at]&(128>>(x%8)) == 0 {
					img.Pix[img.PixOffset(x, h-1-y)+3] = 255
				}
			}
		}
	}
	return ui.NewBitmap(img), nil
}

func BrandImage(c *ui.Context, source ui.ImageSource, size float32) {
	ui.Box(c).Size(size, size).Shrink(0).Background(ui.Hex("#FFFFFF")).Radius(size * .23).Center().Children(func() {
		ui.Image(c, source).Size(size*.88, size*.88).TextColor(ui.Hex("#191919"))
	})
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
		BrandImage(c, source, size)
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
