package probe

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestSVGContrastMeasuresOnlyPaintedPixels(t *testing.T) {
	encode := func(pixels ...color.NRGBA) []byte {
		t.Helper()
		img := image.NewNRGBA(image.Rect(0, 0, len(pixels), 1))
		for i, px := range pixels {
			img.SetNRGBA(i, 0, px)
		}
		var data bytes.Buffer
		if err := png.Encode(&data, img); err != nil {
			t.Fatal(err)
		}
		return data.Bytes()
	}
	white := color.NRGBA{255, 255, 255, 255}
	black := color.NRGBA{0, 0, 0, 255}
	mid := color.NRGBA{128, 128, 128, 255}
	dark := color.NRGBA{48, 48, 48, 255}
	bg := encode(white, dark)
	pass, ok := contrastPixels(encode(mid, dark), bg, black)
	if !ok || pass.Painted != 1 || pass.Ratio != 21 {
		t.Fatalf("outside-glyph paint affected the ratio: %+v, verified=%t", pass, ok)
	}
	fail, ok := contrastPixels(encode(mid, black), bg, black)
	if !ok || fail.Painted != 2 || fail.Ratio >= 4.5 || fail.Background != dark {
		t.Fatalf("low contrast inside a glyph was missed: %+v, verified=%t", fail, ok)
	}
	red := color.NRGBA{255, 0, 0, 255}
	if _, ok := contrastPixels(encode(mid, red), bg, black); ok {
		t.Fatal("an unrelated paint change was treated as glyph coverage")
	}
	if _, ok := contrastPixels(bg, bg, black); ok {
		t.Fatal("invisible text must remain unresolved")
	}
	paper := color.NRGBA{255, 253, 249, 255}
	ink := color.NRGBA{60, 48, 73, 255}
	fringe := color.NRGBA{248, 253, 249, 255}
	sample, ok := contrastPixels(encode(fringe, ink), encode(paper, paper), ink)
	if !ok || sample.Painted != 2 || sample.Ratio < 4.5 {
		t.Fatalf("Chromium LCD text fringes should be valid glyph pixels: %+v, verified=%t", sample, ok)
	}
}
