package probe

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"image/png"
	"math"
	"time"
)

type contrastNode struct {
	Target  []json.RawMessage
	Summary string
	Checks  any
}

type contrastGlyph struct {
	X, Y, Width, Height int
	RGB                 []uint8
	Threshold           float64
}

type contrastSample struct {
	Selector    string
	Foreground  color.NRGBA
	Background  color.NRGBA
	Painted     int
	Ratio       float64
	Threshold   float64
	Screenshots []string
}

// This measurement supports isolated, opaque, solid SVG text. Capture its
// rectangle with and without the glyphs and restore its original visibility.
// The rendered background under the changed pixels includes the actual SVG
// paint, so a path's bounding box alone cannot hide a usable observation.
const svgGlyph = `(() => {
	const target = %s;
	const e = document.querySelector(target);
	if (document.querySelectorAll(target).length!==1 || e?.localName!=="text" ||
		e.namespaceURI!=="http://www.w3.org/2000/svg" || e.childElementCount) return null;
	const s = getComputedStyle(e);
	const fill = /^rgb\((\d+), (\d+), (\d+)\)$/.exec(s.fill);
	if (!fill || s.stroke!=="none" || s.fillOpacity!=="1" || s.visibility!=="visible") return null;
	for (let p=e; p; p=p.parentElement) {
		const q=getComputedStyle(p);
		if (q.opacity!=="1" || q.filter!=="none" || q.mixBlendMode!=="normal" ||
			q.textShadow!=="none" || q.maskImage!=="none") return null;
	}
	e.scrollIntoView({block:"center",inline:"nearest",behavior:"instant"});
	const r=e.getBoundingClientRect(), x=Math.floor(r.left+scrollX), y=Math.floor(r.top+scrollY);
	const matrix=e.getScreenCTM();
	if (!matrix) return null;
	const maxScale=(Math.hypot(matrix.a+matrix.d,matrix.b-matrix.c)+
		Math.hypot(matrix.a-matrix.d,matrix.b+matrix.c))/2;
	if (!maxScale) return null;
	const scale=Math.min(1, Math.abs(matrix.a*matrix.d-matrix.b*matrix.c)/maxScale);
	const size=parseFloat(s.fontSize)*scale, weight=parseInt(s.fontWeight,10);
	return {x,y,width:Math.ceil(r.right+scrollX)-x,height:Math.ceil(r.bottom+scrollY)-y,
		rgb:fill.slice(1).map(Number),threshold:size>=24||weight>=700&&size>=56/3?3:4.5};
})()`

// Only presentation is changed. Hold the original style in the isolated
// world so the page's focus, events and application state need no intervention.
const hideSVGGlyph = `(() => {
	const e=document.querySelector(%s);
	if (!e || globalThis.lmarkGlyph) return false;
	globalThis.lmarkGlyph={e,style:e.getAttribute("style")};
	e.style.setProperty("visibility","hidden","important");
	return true;
})()`

const restoreSVGGlyph = `(() => {
	const saved=globalThis.lmarkGlyph;
	if (!saved) return false;
	if (saved.style===null) saved.e.removeAttribute("style");
	else saved.e.setAttribute("style",saved.style);
	delete globalThis.lmarkGlyph;
	return saved.e.isConnected;
})()`

func (n *navigator) svgContrast(ctx context.Context, node contrastNode) (contrastSample, bool) {
	var selector string
	if len(node.Target) != 1 || json.Unmarshal(node.Target[0], &selector) != nil || selector == "" {
		return contrastSample{}, false
	}
	raw, _ := json.Marshal(selector)
	var glyph *contrastGlyph
	if err := n.browser.Evaluate(ctx, fmt.Sprintf(svgGlyph, raw), &glyph); err != nil || glyph == nil || len(glyph.RGB) != 3 {
		return contrastSample{}, false
	}
	capture := func(ctx context.Context) ([]byte, error) {
		return n.browser.ContrastPixels(ctx, glyph.X, glyph.Y, glyph.Width, glyph.Height)
	}
	visible, err := capture(ctx)
	if err != nil {
		return contrastSample{}, false
	}
	var hidden bool
	hideErr := n.browser.Evaluate(ctx, fmt.Sprintf(hideSVGGlyph, raw), &hidden)
	var background []byte
	if hideErr == nil && hidden {
		background, err = capture(ctx)
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	var restored bool
	if restoreErr := n.browser.Evaluate(cleanup, restoreSVGGlyph, &restored); restoreErr != nil ||
		hideErr != nil || !hidden || !restored || err != nil {
		return contrastSample{}, false
	}
	after, err := capture(ctx)
	if err != nil || !bytes.Equal(visible, after) {
		return contrastSample{}, false
	}
	fg := color.NRGBA{R: glyph.RGB[0], G: glyph.RGB[1], B: glyph.RGB[2], A: 255}
	sample, ok := contrastPixels(visible, background, fg)
	sample.Selector = selector
	sample.Threshold = glyph.Threshold
	sample.Screenshots = []string{Digest(visible), Digest(background), Digest(after)}
	return sample, ok
}

func contrastPixels(visible, background []byte, foreground color.NRGBA) (contrastSample, bool) {
	out := contrastSample{Foreground: foreground, Ratio: math.Inf(1)}
	on, err := png.Decode(bytes.NewReader(visible))
	if err != nil {
		return out, false
	}
	off, err := png.Decode(bytes.NewReader(background))
	if err != nil || on.Bounds() != off.Bounds() {
		return out, false
	}
	for y := on.Bounds().Min.Y; y < on.Bounds().Max.Y; y++ {
		for x := on.Bounds().Min.X; x < on.Bounds().Max.X; x++ {
			shown := color.NRGBAModel.Convert(on.At(x, y)).(color.NRGBA)
			bg := color.NRGBAModel.Convert(off.At(x, y)).(color.NRGBA)
			if shown == bg {
				continue
			}
			if !glyphBlend(shown, bg, foreground) {
				return out, false
			}
			out.Painted++
			dark, light := luminance(bg), luminance(foreground)
			ratio := (max(dark, light) + 0.05) / (min(dark, light) + 0.05)
			if ratio < out.Ratio {
				out.Background, out.Ratio = bg, ratio
			}
		}
	}
	return out, out.Painted > 0
}

// Chromium's subpixel rasterizer can use a different coverage fraction
// for each color channel. Every channel must still lie between the
// backing color and the ink, within rounding error.
func glyphBlend(shown, bg, ink color.NRGBA) bool {
	if shown.A != 255 || bg.A != 255 {
		return false
	}
	front := [3]int{int(ink.R), int(ink.G), int(ink.B)}
	paint := [3]int{int(shown.R), int(shown.G), int(shown.B)}
	for i, from := range [3]int{int(bg.R), int(bg.G), int(bg.B)} {
		if paint[i] < min(from, front[i])-2 || paint[i] > max(from, front[i])+2 {
			return false
		}
	}
	return true
}

func luminance(c color.NRGBA) float64 {
	linear := func(channel uint8) float64 {
		value := float64(channel) / 255
		if value <= 0.04045 {
			return value / 12.92
		}
		return math.Pow((value+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B)
}
