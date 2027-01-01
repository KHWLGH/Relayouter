package widgets

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/magpie/relayouter/assets"
)

func TestBannerPixelRecovery(t *testing.T) {
	src, err := png.Decode(bytes.NewReader(assets.Overhead))
	if err != nil {
		t.Fatal(err)
	}
	white := image.NewRGBA(src.Bounds())
	draw.DrawMask(white, white.Bounds(), image.White, image.Point{}, src, src.Bounds().Min, draw.Src)
	original := ui.NewBitmap(white)
	render := func(bitmap *ui.Bitmap, width float32, tint ui.Color) []byte {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Box(c).Size(width, width/3).Draw(func(p *ui.Painter, r ui.Rect) {
				p.ImageRegion(bitmap, ui.Rect{}, r, ui.ImageOptions{Tint: tint})
			})
		}, int(width), int(width/3))
		return tt.Image().Pix
	}
	// Cover the original frame, the first paint with released pixels and
	// other scale factors and tints after restoration.
	for _, width := range []float32{720, 720, 360, 1200} {
		for _, tint := range []ui.Color{ui.Hex("#1d2230"), ui.Hex("#f3eee7")} {
			got := render(BannerArt(), width, tint)
			if !bytes.Equal(got, render(original, width, tint)) {
				t.Fatalf("banner differs at width %g with tint %v", width, tint)
			}
		}
	}
}
