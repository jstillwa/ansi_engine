package render

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"strings"
	"testing"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/cp437"
	"github.com/jstillwa/ansi_engine/pkg/font"
	"github.com/jstillwa/ansi_engine/pkg/sauce"
)

func boolPtr(b bool) *bool { return &b }

// compositeGIF replays an entire decoded *gif.GIF using exact GIF89a disposal
// semantics (DisposalNone, DisposalBackground, DisposalPrevious) and returns
// the fully composited RGBA canvas after each frame for zero-ghosting checks.
func compositeGIF(t *testing.T, g *gif.GIF) []*image.RGBA {
	t.Helper()
	w, h := g.Config.Width, g.Config.Height
	if w <= 0 || h <= 0 {
		t.Fatalf("invalid GIF config dimensions %dx%d", w, h)
	}

	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := color.RGBA{0, 0, 0, 255}
	if gp, ok := g.Config.ColorModel.(color.Palette); ok && int(g.BackgroundIndex) < len(gp) {
		r, gr, b, a := gp[g.BackgroundIndex].RGBA()
		bg = color.RGBA{uint8(r >> 8), uint8(gr >> 8), uint8(b >> 8), uint8(a >> 8)}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			canvas.SetRGBA(x, y, bg)
		}
	}

	snapshots := make([]*image.RGBA, 0, len(g.Image))
	for i, frame := range g.Image {
		var saved *image.RGBA
		disposal := byte(0)
		if i < len(g.Disposal) {
			disposal = g.Disposal[i]
		}
		if disposal == gif.DisposalPrevious {
			saved = image.NewRGBA(canvas.Bounds())
			copy(saved.Pix, canvas.Pix)
		}

		b := frame.Bounds()
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				c := frame.At(x, y)
				r, gr, bl, a := c.RGBA()
				if a == 0 {
					continue // transparent skip pixel
				}
				canvas.SetRGBA(x, y, color.RGBA{uint8(r >> 8), uint8(gr >> 8), uint8(bl >> 8), 0xFF})
			}
		}

		snap := image.NewRGBA(canvas.Bounds())
		copy(snap.Pix, canvas.Pix)
		snapshots = append(snapshots, snap)

		switch disposal {
		case gif.DisposalBackground:
			for y := b.Min.Y; y < b.Max.Y; y++ {
				for x := b.Min.X; x < b.Max.X; x++ {
					canvas.SetRGBA(x, y, bg)
				}
			}
		case gif.DisposalPrevious:
			copy(canvas.Pix, saved.Pix)
		}
	}
	return snapshots
}

func assertImagesEqualRGB(t *testing.T, got, want image.Image, label string) {
	t.Helper()
	if got.Bounds() != want.Bounds() {
		t.Fatalf("%s: bounds mismatch: got %v, want %v", label, got.Bounds(), want.Bounds())
	}
	b := got.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r1, g1, b1, _ := got.At(x, y).RGBA()
			r2, g2, b2, _ := want.At(x, y).RGBA()
			if r1>>8 != r2>>8 || g1>>8 != g2>>8 || b1>>8 != b2>>8 {
				t.Fatalf("%s: pixel mismatch at (%d,%d): got #%02X%02X%02X, want #%02X%02X%02X",
					label, x, y, r1>>8, g1>>8, b1>>8, r2>>8, g2>>8, b2>>8)
			}
		}
	}
}

func hasWarningContaining(warnings []string, substr string) bool {
	low := strings.ToLower(substr)
	for _, w := range warnings {
		if strings.Contains(strings.ToLower(w), low) {
			return true
		}
	}
	return false
}

// ============================================================================
// 1. Text Renderer Tests
// ============================================================================

func TestRenderTextBasicAndNoRawANSI(t *testing.T) {
	// Empty & nil canvases
	if res := RenderText(nil, DefaultTextOptions()); res.Text != "" || res.LineCount != 0 || res.MaxCols != 0 {
		t.Fatalf("RenderText(nil) = %+v, want empty", res)
	}
	if res := RenderText(ansi.NewCanvas(80, 0), DefaultTextOptions()); res.Text != "" || res.LineCount != 0 {
		t.Fatalf("RenderText(empty) = %+v, want empty", res)
	}

	// CP437 box drawing + shading + ANSI SGR colors + leading/trailing blank rows
	raw := []byte{
		'\r', '\n',
		0x1B, '[', '1', ';', '3', '6', 'm',
		0xC9, 0xCD, 0xCD, 0xBB, // ╔══╗
		'\r', '\n',
		0xBA, 0xB0, 0xB2, 0xBA, // ║░▓║
		'\r', '\n',
		0xC8, 0xCD, 0xCD, 0xBC, // ╚══╝
		'\r', '\n',
		' ', ' ', ' ', '\r', '\n',
	}
	c, err := ansi.Parse(raw, ansi.Options{Width: 40})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	res := RenderText(c, TextOptions{
		TrimTrailingSpaces: true,
		TrimTrailingLines:  true,
		StripEmptyLeading:  true,
	})

	want := "╔══╗\n║░▓║\n╚══╝"
	if res.Text != want {
		t.Fatalf("Text = %q, want %q", res.Text, want)
	}
	if strings.ContainsRune(res.Text, 0x1B) {
		t.Fatalf("Text must never contain raw ESC")
	}
	if res.MaxCols != 4 || res.LineCount != 3 || res.RuneCount != 14 {
		t.Fatalf("metrics = (cols=%d, lines=%d, runes=%d), want (4, 3, 14)",
			res.MaxCols, res.LineCount, res.RuneCount)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("unexpected warnings for 4x3 canvas: %v", res.Warnings)
	}

	// Verify raw ESC/C0 injected directly into a Cell.Rune is neutralized.
	evil := ansi.NewCanvas(5, 1)
	evil.Set(0, 0, ansi.Cell{Rune: 0x1B})
	evil.Set(1, 0, ansi.Cell{Rune: '\n'})
	evil.Set(2, 0, ansi.Cell{Rune: 0x9B})
	evil.Set(3, 0, ansi.Cell{Glyph: 0x01}) // Rune == 0, fallback to CP437 ☺
	evil.Set(4, 0, ansi.Cell{Rune: 'Z'})
	evilRes := RenderText(evil, TextOptions{})
	if strings.ContainsAny(evilRes.Text, "\x1b\n\r\u009b") {
		t.Fatalf("unsafe control character leaked into text: %q", evilRes.Text)
	}
	if evilRes.Text != "   ☺Z" {
		t.Fatalf("sanitized text = %q, want %q", evilRes.Text, "   ☺Z")
	}
}

func TestRenderTextMaxWidthAndPlatformWarnings(t *testing.T) {
	// 50-col line -> Slack mobile (>44) warning only, NOT thread (>60)
	c50, err := ansi.Parse([]byte(strings.Repeat("A", 50)), ansi.Options{Width: 80})
	if err != nil {
		t.Fatal(err)
	}
	r50 := RenderText(c50, DefaultTextOptions())
	if r50.MaxCols != 50 {
		t.Fatalf("MaxCols = %d, want 50", r50.MaxCols)
	}
	if !hasWarningContaining(r50.Warnings, "44") {
		t.Errorf("expected Slack mobile (~44 cols) warning, got %v", r50.Warnings)
	}
	if hasWarningContaining(r50.Warnings, "60") {
		t.Errorf("did not expect Slack thread (~60 cols) warning for 50 cols: %v", r50.Warnings)
	}

	// 80-col x 35-line -> mobile (>44), thread (>60), and Mattermost collapse (>30 lines)
	var tall bytes.Buffer
	for i := 0; i < 35; i++ {
		tall.WriteString(strings.Repeat("X", 80))
		if i < 34 {
			tall.WriteString("\r\n")
		}
	}
	cTall, err := ansi.Parse(tall.Bytes(), ansi.Options{Width: 80})
	if err != nil {
		t.Fatal(err)
	}
	rTall := RenderText(cTall, DefaultTextOptions())
	if rTall.MaxCols != 80 || rTall.LineCount != 35 {
		t.Fatalf("got cols=%d lines=%d, want 80x35", rTall.MaxCols, rTall.LineCount)
	}
	if !hasWarningContaining(rTall.Warnings, "44") ||
		!hasWarningContaining(rTall.Warnings, "60") ||
		!hasWarningContaining(rTall.Warnings, "30") {
		t.Fatalf("missing expected platform warnings: %v", rTall.Warnings)
	}

	// MaxWidth clipping warning
	rClip := RenderText(cTall, TextOptions{TrimTrailingSpaces: true, MaxWidth: 40})
	if rClip.MaxCols != 40 {
		t.Fatalf("clipped MaxCols = %d, want 40", rClip.MaxCols)
	}
	if !hasWarningContaining(rClip.Warnings, "MaxWidth") {
		t.Fatalf("expected MaxWidth clipping warning, got %v", rClip.Warnings)
	}
	if hasWarningContaining(rClip.Warnings, "44") {
		t.Fatalf("clipped 40-col text should not trigger Slack mobile warning: %v", rClip.Warnings)
	}
}

// ============================================================================
// 2. PNG & Bitmap Image Renderer Tests
// ============================================================================

func TestRenderPNGDefaultsPalettedAndCellAttributes(t *testing.T) {
	// Error handling
	if _, _, err := RenderImage(nil, PNGOptions{}); !errors.Is(err, ErrNilCanvas) {
		t.Fatalf("RenderImage(nil) err = %v, want ErrNilCanvas", err)
	}
	if _, _, err := RenderImage(ansi.NewCanvas(80, 0), PNGOptions{}); !errors.Is(err, ErrEmptyCanvas) {
		t.Fatalf("RenderImage(empty) err = %v, want ErrEmptyCanvas", err)
	}
	if _, _, err := RenderImage(ansi.NewCanvas(1, 1), PNGOptions{Aspect: "bogus"}); !errors.Is(err, ErrInvalidAspect) {
		t.Fatalf("RenderImage(invalid aspect) err = %v, want ErrInvalidAspect", err)
	}

	// Build ANSI with Reverse (SGR 7), Underline (SGR 4), Blink (SGR 5), and full block.
	raw := []byte(
		"\x1b[0;31;47;7m\xDB" + // col 0: Reverse Red on Gray -> resolved FG=#AAAAAA, BG=#AA0000
			"\x1b[0;1;32;4m " + // col 1: Underlined space in Bright Green #55FF55 on Black
			"\x1b[0;5;1;33;44m\xDB" + // col 2: Blinking Yellow #FFFF55 full block on Blue #0000AA
			"\x1b[0mA", // col 3: Light Gray 'A' on Black
	)
	c, err := ansi.Parse(raw, ansi.Options{Width: 4})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Default options: Scale=2, Padding=12, Font=vga8x16 (8x16)
	pngBytes, meta, err := RenderPNG(c, PNGOptions{})
	if err != nil {
		t.Fatalf("RenderPNG: %v", err)
	}
	wantW := 4*8*2 + 24  // 88
	wantH := 1*16*2 + 24 // 56
	if meta.Width != wantW || meta.Height != wantH || meta.Frames != 1 {
		t.Fatalf("meta dims = %dx%d frames=%d, want %dx%d frames=1",
			meta.Width, meta.Height, meta.Frames, wantW, wantH)
	}
	if meta.IsTrueColor || meta.PaletteSize == 0 || meta.PaletteSize > 16 {
		t.Fatalf("expected compact <=16-color paletted PNG, got IsTrueColor=%v PaletteSize=%d",
			meta.IsTrueColor, meta.PaletteSize)
	}
	if meta.PixelFrameBudget != int64(wantW*wantH) {
		t.Fatalf("PixelFrameBudget = %d, want %d", meta.PixelFrameBudget, wantW*wantH)
	}

	decoded, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	if _, ok := decoded.(*image.Paletted); !ok {
		t.Fatalf("expected *image.Paletted PNG for 16-color VGA, got %T", decoded)
	}

	// Check opaque black bezel at (0, 0).
	r, g, b, a := decoded.At(0, 0).RGBA()
	if r != 0 || g != 0 || b != 0 || a != 0xFFFF {
		t.Fatalf("bezel pixel (0,0) = (%x,%x,%x,%x), want opaque #000000", r, g, b, a)
	}

	// 2. Pixel-exact check at Scale=1, NoPadding:
	imgOn, _, err := RenderImage(c, PNGOptions{Scale: 1, Padding: NoPadding})
	if err != nil {
		t.Fatal(err)
	}
	// Col 0: Reverse full block 0xDB -> must NOT double-swap! FG=#AAAAAA (resolved by pkg/ansi).
	r, g, b, _ = imgOn.At(0, 0).RGBA()
	if r>>8 != 0xAA || g>>8 != 0xAA || b>>8 != 0xAA {
		t.Fatalf("reverse cell (col 0) pixel = #%02X%02X%02X, want #AAAAAA (no double-swap!)", r>>8, g>>8, b>>8)
	}
	// Col 1: Underlined space -> row 0 is black, row 14 (cellH-2) is Bright Green #55FF55.
	r, g, b, _ = imgOn.At(8, 0).RGBA()
	if r != 0 || g != 0 || b != 0 {
		t.Fatalf("underline cell top pixel = #%02X%02X%02X, want #000000", r>>8, g>>8, b>>8)
	}
	for px := 8; px < 16; px++ {
		r, g, b, _ = imgOn.At(px, 14).RGBA()
		if r>>8 != 0x55 || g>>8 != 0xFF || b>>8 != 0x55 {
			t.Fatalf("underline pixel (%d,14) = #%02X%02X%02X, want #55FF55", px, r>>8, g>>8, b>>8)
		}
	}
	// Col 2: Blink ON -> full block draws Yellow #FFFF55.
	r, g, b, _ = imgOn.At(16, 4).RGBA()
	if r>>8 != 0xFF || g>>8 != 0xFF || b>>8 != 0x55 {
		t.Fatalf("blink-on cell pixel = #%02X%02X%02X, want #FFFF55", r>>8, g>>8, b>>8)
	}

	// 3. BlinkOff=true when !c.ICEColors -> Col 2 draws BG (#0000AA) only!
	imgOff, _, err := RenderImage(c, PNGOptions{Scale: 1, Padding: NoPadding, BlinkOff: true})
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ = imgOff.At(16, 4).RGBA()
	if r>>8 != 0x00 || g>>8 != 0x00 || b>>8 != 0xAA {
		t.Fatalf("blink-off cell pixel = #%02X%02X%02X, want BG #0000AA", r>>8, g>>8, b>>8)
	}
	// Non-blinking col 0 must be unaffected by BlinkOff.
	r, g, b, _ = imgOff.At(0, 0).RGBA()
	if r>>8 != 0xAA || g>>8 != 0xAA || b>>8 != 0xAA {
		t.Fatalf("non-blinking cell changed under BlinkOff: #%02X%02X%02X", r>>8, g>>8, b>>8)
	}

	// 4. BlinkOff=true when c.ICEColors == true -> blinking foreground is NOT suppressed.
	cICE := c.Clone()
	cICE.ICEColors = true
	imgICE, _, err := RenderImage(cICE, PNGOptions{Scale: 1, Padding: NoPadding, BlinkOff: true})
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ = imgICE.At(16, 4).RGBA()
	if r>>8 != 0xFF || g>>8 != 0xFF || b>>8 != 0x55 {
		t.Fatalf("iCE mode should not suppress FG under BlinkOff: got #%02X%02X%02X", r>>8, g>>8, b>>8)
	}
}

func TestRenderPNGNinePixelLGEAndFontResolution(t *testing.T) {
	// Test 0xC4 (─, in 0xC0..0xDF -> duplicates col 7 into col 8) vs
	// 0xB1 (▒, outside 0xC0..0xDF -> col 8 MUST remain background!).
	c := ansi.NewCanvas(2, 1)
	c.FontName = "IBM VGA"
	c.NinePixel = true
	c.Set(0, 0, ansi.Cell{Glyph: 0xC4, Rune: '─', FG: ansi.VGA(ansi.VGAWhite), BG: ansi.VGA(ansi.VGABlack)})
	c.Set(1, 0, ansi.Cell{Glyph: 0xB1, Rune: '▒', FG: ansi.VGA(ansi.VGAWhite), BG: ansi.VGA(ansi.VGABlack)})

	img, meta, err := RenderImage(c, PNGOptions{Scale: 1, Padding: NoPadding})
	if err != nil {
		t.Fatal(err)
	}
	if meta.Width != 18 || meta.Height != 16 {
		t.Fatalf("9px canvas size = %dx%d, want 18x16", meta.Width, meta.Height)
	}

	fnt := font.Resolve("vga8x16")
	// Verify every pixel of both cells matches fnt.Pixel(..., true) bit-for-bit.
	for cx, g := range []byte{0xC4, 0xB1} {
		for py := 0; py < 16; py++ {
			for px := 0; px < 9; px++ {
				wantOn := fnt.Pixel(g, px, py, true)
				r, _, _, _ := img.At(cx*9+px, py).RGBA()
				gotOn := r > 0
				if gotOn != wantOn {
					t.Fatalf("glyph 0x%02X pixel (%d,%d): gotOn=%v, wantOn=%v", g, px, py, gotOn, wantOn)
				}
			}
		}
	}

	// Explicit NinePixel=false overrides c.NinePixel=true.
	_, meta8, err := RenderImage(c, PNGOptions{Scale: 1, Padding: NoPadding, NinePixel: boolPtr(false)})
	if err != nil {
		t.Fatal(err)
	}
	if meta8.Width != 16 {
		t.Fatalf("explicit 8px width = %d, want 16", meta8.Width)
	}

	// Honor c.FontName = "IBM VGA50" (8x8) when Font == "auto" / "".
	c50 := ansi.NewCanvas(2, 1)
	c50.FontName = "IBM VGA50"
	c50.Set(0, 0, ansi.Cell{Glyph: 'A', Rune: 'A', FG: ansi.VGA(ansi.VGAWhite), BG: ansi.VGA(ansi.VGABlack), Underline: true})
	img50, meta50, err := RenderImage(c50, PNGOptions{Scale: 1, Padding: NoPadding, Font: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	if meta50.Width != 16 || meta50.Height != 8 {
		t.Fatalf("IBM VGA50 size = %dx%d, want 16x8", meta50.Width, meta50.Height)
	}
	// Underline on 8px-tall font draws on row cellH-1 = 7.
	r, g, b, _ := img50.At(0, 7).RGBA()
	if r>>8 != 0xFF || g>>8 != 0xFF || b>>8 != 0xFF {
		t.Fatalf("VGA50 underline row 7 = #%02X%02X%02X, want #FFFFFF", r>>8, g>>8, b>>8)
	}

	// Amiga Topaz Latin-1 0xFF ('ÿ') renders visible FG pixels (not treated as CP437 blank).
	cAmiga := ansi.NewCanvas(1, 1)
	cAmiga.Encoding = cp437.Latin1
	cAmiga.Set(0, 0, ansi.Cell{Glyph: 0xFF, Rune: 'ÿ', FG: ansi.VGA(ansi.VGABrightCyan), BG: ansi.VGA(ansi.VGABlack)})
	imgAmiga, metaAmiga, err := RenderImage(cAmiga, PNGOptions{Scale: 1, Padding: NoPadding, NinePixel: boolPtr(true)})
	if err != nil {
		t.Fatal(err)
	}
	// Amiga fonts remain strictly 8px wide even if NinePixel is requested.
	if metaAmiga.Width != 8 || metaAmiga.Height != 16 {
		t.Fatalf("Amiga Topaz size = %dx%d, want 8x16", metaAmiga.Width, metaAmiga.Height)
	}
	foundCyan := false
	for y := 0; y < 16; y++ {
		for x := 0; x < 8; x++ {
			r, g, b, _ := imgAmiga.At(x, y).RGBA()
			if r>>8 == 0x55 && g>>8 == 0xFF && b>>8 == 0xFF {
				foundCyan = true
			}
		}
	}
	if !foundCyan {
		t.Fatalf("expected visible cyan pixels for Amiga Topaz glyph 0xFF ('ÿ')")
	}
}

func TestRenderPNGAspectRatioAndScanlines(t *testing.T) {
	c := ansi.NewCanvas(80, 25)
	c.Set(0, 0, ansi.Cell{Glyph: 0xDB, Rune: '█', FG: ansi.VGA(ansi.VGAWhite), BG: ansi.VGA(ansi.VGABlack)})

	// 8px legacy aspect -> 1.20x vertical stretch (640x480 at 1x, 1280x960 at 2x)
	_, m8Legacy1x, err := RenderImage(c, PNGOptions{Scale: 1, Padding: NoPadding, Aspect: "legacy"})
	if err != nil {
		t.Fatal(err)
	}
	if m8Legacy1x.Width != 640 || m8Legacy1x.Height != 480 {
		t.Fatalf("8px legacy 1x = %dx%d, want 640x480", m8Legacy1x.Width, m8Legacy1x.Height)
	}

	_, m8Legacy2x, err := RenderImage(c, PNGOptions{Scale: 2, Padding: NoPadding, Aspect: "legacy"})
	if err != nil {
		t.Fatal(err)
	}
	if m8Legacy2x.Width != 1280 || m8Legacy2x.Height != 960 {
		t.Fatalf("8px legacy 2x = %dx%d, want 1280x960", m8Legacy2x.Width, m8Legacy2x.Height)
	}

	// 9px legacy aspect -> 1.35x vertical stretch (720x540 at 1x, 1440x1080 at 2x)
	_, m9Legacy1x, err := RenderImage(c, PNGOptions{Scale: 1, Padding: NoPadding, NinePixel: boolPtr(true), Aspect: "legacy"})
	if err != nil {
		t.Fatal(err)
	}
	if m9Legacy1x.Width != 720 || m9Legacy1x.Height != 540 {
		t.Fatalf("9px legacy 1x = %dx%d, want 720x540", m9Legacy1x.Width, m9Legacy1x.Height)
	}

	// Aspect "auto" honors c.Aspect == "legacy"
	c.Aspect = "legacy"
	_, mAutoLegacy, err := RenderImage(c, PNGOptions{Scale: 1, Padding: NoPadding, Aspect: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	if mAutoLegacy.Height != 480 {
		t.Fatalf("auto aspect honoring c.Aspect=legacy: height = %d, want 480", mAutoLegacy.Height)
	}

	// Scanlines at Scale=2 dim odd art rows by ~25% (0xFF -> 0xBF = 191).
	small := ansi.NewCanvas(1, 1)
	small.Set(0, 0, ansi.Cell{Glyph: 0xDB, Rune: '█', FG: ansi.VGA(ansi.VGAWhite), BG: ansi.VGA(ansi.VGABlack)})
	imgScan, mScan, err := RenderImage(small, PNGOptions{Scale: 2, Padding: NoPadding, Scanlines: true})
	if err != nil {
		t.Fatal(err)
	}
	// Still <= 256 unique colors -> compact paletted PNG!
	if _, ok := imgScan.(*image.Paletted); !ok || mScan.IsTrueColor {
		t.Fatalf("expected *image.Paletted for 16c scanlines, got %T (IsTrueColor=%v)", imgScan, mScan.IsTrueColor)
	}
	rEven, _, _, _ := imgScan.At(0, 0).RGBA()
	rOdd, _, _, _ := imgScan.At(0, 1).RGBA()
	if rEven>>8 != 0xFF || rOdd>>8 != 191 {
		t.Fatalf("scanline rows (even, odd) = (%d, %d), want (255, 191)", rEven>>8, rOdd>>8)
	}

	// Scanlines at Scale=1 are ignored with warning (no destruction of 1px strokes).
	imgScan1, mScan1, err := RenderImage(small, PNGOptions{Scale: 1, Padding: NoPadding, Scanlines: true})
	if err != nil {
		t.Fatal(err)
	}
	if !hasWarningContaining(mScan1.Warnings, "scanlines") {
		t.Fatalf("expected scanlines warning at Scale=1, got %v", mScan1.Warnings)
	}
	r1, _, _, _ := imgScan1.At(0, 1).RGBA()
	if r1>>8 != 0xFF {
		t.Fatalf("Scale=1 should not dim odd row: got %d, want 255", r1>>8)
	}
}

func TestRenderPNG256PalettedVsTrueColorNRGBA(t *testing.T) {
	// 1. All 256 xterm colors -> STILL emits compact *image.Paletted (zero loss)!
	c256 := ansi.NewCanvas(16, 16)
	for i := 0; i < 256; i++ {
		c256.Set(i%16, i/16, ansi.Cell{
			Glyph: 0xDB,
			Rune:  '█',
			FG:    ansi.Xterm(uint8(i)),
			BG:    ansi.Xterm(uint8(i)),
		})
	}
	img256, meta256, err := RenderImage(c256, PNGOptions{Scale: 1, Padding: NoPadding})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := img256.(*image.Paletted); !ok || meta256.IsTrueColor {
		t.Fatalf("256-color xterm should emit *image.Paletted, got %T (IsTrueColor=%v)", img256, meta256.IsTrueColor)
	}

	// 2. 300 distinct 24-bit TrueColor cells -> emits lossless *image.NRGBA!
	cTC := ansi.NewCanvas(30, 10)
	for i := 0; i < 300; i++ {
		r := uint8((i * 7) % 256)
		g := uint8((i * 13) % 256)
		b := uint8((i * 29) % 256)
		// Guarantee all 300 triples are unique.
		r = uint8(i % 256)
		g = uint8(i / 256 * 50)
		b = uint8((i*3 + 17) % 256)
		cTC.Set(i%30, i/30, ansi.Cell{
			Glyph: 0xDB,
			Rune:  '█',
			FG:    ansi.RGB(r, g, b),
			BG:    ansi.RGB(r, g, b),
		})
	}
	pngTC, metaTC, err := RenderPNG(cTC, PNGOptions{Scale: 1, Padding: NoPadding})
	if err != nil {
		t.Fatal(err)
	}
	if !metaTC.IsTrueColor || metaTC.PaletteSize != 0 {
		t.Fatalf("TrueColor >256 colors meta = (IsTrueColor=%v, PaletteSize=%d), want (true, 0)",
			metaTC.IsTrueColor, metaTC.PaletteSize)
	}
	decTC, err := png.Decode(bytes.NewReader(pngTC))
	if err != nil {
		t.Fatalf("png.Decode TrueColor: %v", err)
	}
	if _, isPal := decTC.(*image.Paletted); isPal {
		t.Fatalf("TrueColor >256 PNG must not be paletted")
	}
	// Verify exact lossless RGB recovery for sample TrueColor cells.
	for _, idx := range []int{0, 123, 299} {
		cx, cy := idx%30, idx/30
		wantR, wantG, wantB := cTC.At(cx, cy).FG.RGB()
		gotR, gotG, gotB, _ := decTC.At(cx*8, cy*16).RGBA()
		if uint8(gotR>>8) != wantR || uint8(gotG>>8) != wantG || uint8(gotB>>8) != wantB {
			t.Fatalf("TrueColor pixel %d mismatch: got (%d,%d,%d), want (%d,%d,%d)",
				idx, gotR>>8, gotG>>8, gotB>>8, wantR, wantG, wantB)
		}
	}

	// 3. Width > 1920px triggers Mattermost untouched-width warning.
	cWide := ansi.NewCanvas(130, 1) // 130 * 8 * 2 + 24 = 2104 > 1920
	_, metaWide, err := RenderImage(cWide, PNGOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasWarningContaining(metaWide.Warnings, "1920") {
		t.Fatalf("expected Mattermost 1920px width warning for %dpx wide image: %v",
			metaWide.Width, metaWide.Warnings)
	}
}

// ============================================================================
// 3. Animated Blink GIF Tests
// ============================================================================

func TestRenderBlinkGIFSubRectAndZeroGhosting(t *testing.T) {
	// Non-blinking and iCE canvases must return ErrNoBlinkingCells.
	cPlain, _ := ansi.Parse([]byte("\x1b[1;36mSTATIC"), ansi.Options{Width: 20})
	if _, _, err := RenderBlinkGIF(cPlain, GIFOptions{}); !errors.Is(err, ErrNoBlinkingCells) {
		t.Fatalf("non-blinking RenderBlinkGIF err = %v, want ErrNoBlinkingCells", err)
	}
	cICE, _ := ansi.Parse([]byte("\x1b[5;44mICE"), ansi.Options{Width: 20, ICEColors: true})
	if _, _, err := RenderBlinkGIF(cICE, GIFOptions{}); !errors.Is(err, ErrNoBlinkingCells) {
		t.Fatalf("iCE RenderBlinkGIF err = %v, want ErrNoBlinkingCells", err)
	}

	// Canvas with blinking cells strictly in the middle of a 40x5 canvas.
	raw := []byte(
		"\x1b[1;36m" + strings.Repeat("═", 40) + "\r\n" +
			"\x1b[0;37mSTATIC LEFT   \x1b[5;1;33;44mBLINK!\x1b[0;37m   STATIC RIGHT\r\n" +
			"\x1b[1;32m" + strings.Repeat("─", 40),
	)
	c, err := ansi.Parse(raw, ansi.Options{Width: 40})
	if err != nil {
		t.Fatal(err)
	}

	gifBytes, meta, err := RenderBlinkGIF(c, GIFOptions{
		PNGOptions: PNGOptions{Scale: 2, Padding: 12},
		BlinkMS:    HardwareBlinkMS, // 230ms -> 23 cs
		LoopCount:  0,
	})
	if err != nil {
		t.Fatalf("RenderBlinkGIF: %v", err)
	}
	if meta.Frames != 2 || meta.IsTrueColor || meta.PaletteSize > 256 {
		t.Fatalf("unexpected blink meta: %+v", meta)
	}

	g, err := gif.DecodeAll(bytes.NewReader(gifBytes))
	if err != nil {
		t.Fatalf("gif.DecodeAll: %v", err)
	}
	if len(g.Image) != 2 {
		t.Fatalf("decoded frame count = %d, want 2", len(g.Image))
	}
	if g.Delay[0] != 23 || g.Delay[1] != 23 {
		t.Fatalf("delays = %v, want [23 23]", g.Delay)
	}
	if g.LoopCount != 0 {
		t.Fatalf("LoopCount = %d, want 0", g.LoopCount)
	}

	// Frame 0 covers full canvas; Frame 1 MUST be a strictly smaller dirty sub-rect!
	fullRect := image.Rect(0, 0, meta.Width, meta.Height)
	if g.Image[0].Bounds() != fullRect {
		t.Fatalf("frame 0 bounds = %v, want %v", g.Image[0].Bounds(), fullRect)
	}
	f1b := g.Image[1].Bounds()
	if f1b.Empty() || !f1b.In(fullRect) {
		t.Fatalf("frame 1 bounds invalid: %v (full %v)", f1b, fullRect)
	}
	if f1b.Dx() >= fullRect.Dx()/2 || f1b.Dy() >= fullRect.Dy()/2 {
		t.Fatalf("expected tight sub-rect covering only blinking cells, got %v inside %v", f1b, fullRect)
	}

	// Composite frames and verify exact pixel-for-pixel match with RenderImage(BlinkOff=false/true)!
	wantOn, _, err := RenderImage(c, PNGOptions{Scale: 2, Padding: 12, BlinkOff: false})
	if err != nil {
		t.Fatal(err)
	}
	wantOff, _, err := RenderImage(c, PNGOptions{Scale: 2, Padding: 12, BlinkOff: true})
	if err != nil {
		t.Fatal(err)
	}

	snaps := compositeGIF(t, g)
	assertImagesEqualRGB(t, snaps[0], wantOn, "blink frame 0 (ON)")
	assertImagesEqualRGB(t, snaps[1], wantOff, "blink frame 1 (OFF)")

	// Simulate cycling Frame 0 -> Frame 1 -> Frame 0 again (zero ghosting!).
	doubleLoop := &gif.GIF{
		Image:           []*image.Paletted{g.Image[0], g.Image[1], g.Image[0], g.Image[1]},
		Delay:           []int{23, 23, 23, 23},
		Disposal:        []byte{g.Disposal[0], g.Disposal[1], g.Disposal[0], g.Disposal[1]},
		Config:          g.Config,
		BackgroundIndex: g.BackgroundIndex,
	}
	loopSnaps := compositeGIF(t, doubleLoop)
	assertImagesEqualRGB(t, loopSnaps[2], wantOn, "blink loop cycle 2 ON")
	assertImagesEqualRGB(t, loopSnaps[3], wantOff, "blink loop cycle 2 OFF")
}

// ============================================================================
// 4. Animated Baud-Rate GIF Tests
// ============================================================================

func TestRenderBaudGIFDeltaFramesFinalParityAndInEscape(t *testing.T) {
	// Build realistic colorful BBS ANSI art with long 24-bit/SGR sequences that
	// WILL straddle chunk boundaries if InEscape() isn't respected, plus SAUCE!
	var buf bytes.Buffer
	buf.WriteString("\x1b[1;36m╔══════════════════════════════════════╗\r\n")
	for row := 0; row < 8; row++ {
		fmt.Fprintf(&buf, "\x1b[1;36m║ \x1b[38;5;%dmNODE %02d \x1b[1;33m[ONLINE] \x1b[1;32m%s \x1b[1;36m║\r\n",
			196+row*6, row+1, strings.Repeat("▓", 19))
	}
	buf.WriteString("\x1b[1;36m╚══════════════════════════════════════╝")

	rec := &sauce.Record{
		Title:    "BAUD TEST",
		Author:   "SysOp",
		DataType: sauce.DataTypeCharacter,
		FileType: sauce.FileTypeANSi,
		TInfo1:   40,
		TInfo2:   10,
		TInfoS:   "IBM VGA",
	}
	raw := sauce.Append(buf.Bytes(), rec)

	gifBytes, meta, err := RenderBaudGIF(raw, ansi.Options{}, GIFOptions{
		PNGOptions: PNGOptions{Scale: 1, Padding: 8},
		Baud:       9600,
		DelayCS:    4,
		HoldCS:     300,
		MaxFrames:  120,
		LoopCount:  -1, // play once
	})
	if err != nil {
		t.Fatalf("RenderBaudGIF: %v", err)
	}
	if meta.Frames < 5 || meta.Frames > 120 {
		t.Fatalf("expected multi-frame baud GIF in [5..120], got %d frames", meta.Frames)
	}
	if meta.PixelFrameBudget != int64(meta.Width)*int64(meta.Height)*int64(meta.Frames) {
		t.Fatalf("PixelFrameBudget mismatch: got %d, want %d",
			meta.PixelFrameBudget, int64(meta.Width)*int64(meta.Height)*int64(meta.Frames))
	}
	if meta.PixelFrameBudget > DefaultMaxPixelFrames {
		t.Fatalf("exceeded DefaultMaxPixelFrames: %d > %d", meta.PixelFrameBudget, DefaultMaxPixelFrames)
	}

	g, err := gif.DecodeAll(bytes.NewReader(gifBytes))
	if err != nil {
		t.Fatalf("gif.DecodeAll: %v", err)
	}
	if g.LoopCount != -1 {
		t.Fatalf("LoopCount = %d, want -1", g.LoopCount)
	}
	if len(g.Image) != meta.Frames {
		t.Fatalf("decoded frames = %d, meta.Frames = %d", len(g.Image), meta.Frames)
	}

	// Verify all delays >= MinDelayCS (2) and final hold frame == 300 cs.
	for i, d := range g.Delay {
		if d < MinDelayCS {
			t.Fatalf("frame %d delay %d < MinDelayCS (%d)", i, d, MinDelayCS)
		}
	}
	if g.Delay[len(g.Delay)-1] != 300 {
		t.Fatalf("final hold delay = %d, want 300", g.Delay[len(g.Delay)-1])
	}

	// Verify delta frames actually use tight sub-rects + DisposalNone.
	fullRect := image.Rect(0, 0, meta.Width, meta.Height)
	subRectCount := 0
	for i := 1; i < len(g.Image); i++ {
		if g.Disposal[i] != gif.DisposalNone {
			t.Fatalf("frame %d disposal = %d, want DisposalNone", i, g.Disposal[i])
		}
		b := g.Image[i].Bounds()
		if b.Dx() < fullRect.Dx() || b.Dy() < fullRect.Dy() {
			subRectCount++
		}
	}
	if subRectCount == 0 {
		t.Fatalf("expected compact dirty-rect delta frames, all %d frames were full size", len(g.Image))
	}

	// Final composited frame of baud GIF MUST match static RenderImage pixel-for-pixel!
	finalCanvas, err := ansi.Parse(raw, ansi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	wantStatic, _, err := RenderImage(finalCanvas, PNGOptions{Scale: 1, Padding: 8})
	if err != nil {
		t.Fatal(err)
	}
	snaps := compositeGIF(t, g)
	assertImagesEqualRGB(t, snaps[len(snaps)-1], wantStatic, "baud GIF final frame vs static PNG")

	// Verify compact size well under 400 KB!
	if len(gifBytes) > 400*1024 {
		t.Fatalf("expected compact baud GIF <400KB, got %d bytes", len(gifBytes))
	}
}

func TestRenderBaudGIFDelayClampMattermostBudgetAndTrueColorQuantization(t *testing.T) {
	// 1. DelayCS=1 must be strictly clamped to MinDelayCS=2 with warning.
	smallANSI := []byte("\x1b[1;31mHELLO\x1b[1;32m WORLD\x1b[1;34m!")
	b1, m1, err := RenderBaudGIF(smallANSI, ansi.Options{Width: 20}, GIFOptions{
		PNGOptions: PNGOptions{Scale: 1, Padding: NoPadding},
		Baud:       2400,
		DelayCS:    1, // forbidden <2 cs!
	})
	if err != nil {
		t.Fatal(err)
	}
	if !hasWarningContaining(m1.Warnings, "clamped") {
		t.Fatalf("expected DelayCS clamp warning, got %v", m1.Warnings)
	}
	g1, err := gif.DecodeAll(bytes.NewReader(b1))
	if err != nil {
		t.Fatal(err)
	}
	for i, d := range g1.Delay {
		if d < MinDelayCS {
			t.Fatalf("frame %d delay %d < %d", i, d, MinDelayCS)
		}
	}

	// 2. Mattermost MaxImageResolution (33,177,600) & tight MaxPixelFrames enforcement:
	// Build a tall 80x40 colorful ANSI art (~6 KB). At Scale=2 -> 1304x1304 = 1.70M px/frame,
	// so 80 frames would be 136M px-frames (>33.18M)! Renderer must drop Scale to 1 and/or
	// raise bytesPerFrame to stay strictly <= MaxPixelFrames AND <= MaxFrames!
	var big bytes.Buffer
	for y := 0; y < 40; y++ {
		fmt.Fprintf(&big, "\x1b[1;%dm", 31+(y%6))
		big.WriteString(strings.Repeat("█", 80))
		if y < 39 {
			big.WriteString("\r\n")
		}
	}
	bigBytes, bigMeta, err := RenderBaudGIF(big.Bytes(), ansi.Options{Width: 80}, GIFOptions{
		PNGOptions:     PNGOptions{Scale: 2, Padding: 12},
		Baud:           2400, // slow baud would naturally want ~250+ frames!
		DelayCS:        5,
		MaxFrames:      180,
		MaxPixelFrames: DefaultMaxPixelFrames,
	})
	if err != nil {
		t.Fatalf("RenderBaudGIF budget enforcement: %v", err)
	}
	if bigMeta.Frames > 180 {
		t.Fatalf("frames = %d > MaxFrames 180", bigMeta.Frames)
	}
	if bigMeta.PixelFrameBudget > DefaultMaxPixelFrames {
		t.Fatalf("PixelFrameBudget %d > Mattermost cap %d", bigMeta.PixelFrameBudget, DefaultMaxPixelFrames)
	}
	if !hasWarningContaining(bigMeta.Warnings, "scale reduced") {
		t.Fatalf("expected Scale reduction warning for large art under Mattermost cap, got %v", bigMeta.Warnings)
	}
	if _, err := gif.DecodeAll(bytes.NewReader(bigBytes)); err != nil {
		t.Fatalf("gif.DecodeAll budget GIF: %v", err)
	}

	// Impossible single-frame budget returns ErrPixelBudgetExceeded.
	if _, _, err := RenderBaudGIF(big.Bytes(), ansi.Options{Width: 80}, GIFOptions{
		MaxPixelFrames: 100, // smaller than 1 single frame!
	}); !errors.Is(err, ErrPixelBudgetExceeded) {
		t.Fatalf("expected ErrPixelBudgetExceeded, got %v", err)
	}

	// 3. TrueColor (>255 unique RGB colors) -> clean 6x6x6 + VGA + grayscale quantization!
	var tc bytes.Buffer
	for y := 0; y < 10; y++ {
		for x := 0; x < 30; x++ {
			idx := y*30 + x
			r := (idx * 7) % 256
			g := (idx * 11) % 256
			b := (idx * 17) % 256
			fmt.Fprintf(&tc, "\x1b[38;2;%d;%d;%dm█", r, g, b)
		}
		if y < 9 {
			tc.WriteString("\r\n")
		}
	}
	tcBytes, tcMeta, err := RenderBaudGIF(tc.Bytes(), ansi.Options{Width: 30}, GIFOptions{
		PNGOptions: PNGOptions{Scale: 1, Padding: NoPadding},
		Baud:       14400,
		DelayCS:    5,
	})
	if err != nil {
		t.Fatalf("TrueColor RenderBaudGIF: %v", err)
	}
	if tcMeta.PaletteSize > 256 || tcMeta.IsTrueColor {
		t.Fatalf("quantized GIF meta invalid: PaletteSize=%d IsTrueColor=%v", tcMeta.PaletteSize, tcMeta.IsTrueColor)
	}
	if !hasWarningContaining(tcMeta.Warnings, "quantized") {
		t.Fatalf("expected quantization warning for TrueColor GIF, got %v", tcMeta.Warnings)
	}
	tcGIF, err := gif.DecodeAll(bytes.NewReader(tcBytes))
	if err != nil {
		t.Fatalf("gif.DecodeAll TrueColor: %v", err)
	}
	if len(tcGIF.Image) < 2 {
		t.Fatalf("expected multi-frame TrueColor baud GIF, got %d frames", len(tcGIF.Image))
	}
}

func TestRenderBaudGIFLegacyAspectAndScanlines(t *testing.T) {
	raw := []byte("\x1b[1;35m╔══════════╗\r\n║  LEGACY  ║\r\n╚══════════╝")
	gifBytes, meta, err := RenderBaudGIF(raw, ansi.Options{Width: 12}, GIFOptions{
		PNGOptions: PNGOptions{
			Scale:     2,
			Padding:   4,
			Aspect:    "legacy",
			Scanlines: true,
		},
		Baud:    2400,
		DelayCS: 5,
		HoldCS:  100,
	})
	if err != nil {
		t.Fatalf("RenderBaudGIF legacy+scanlines: %v", err)
	}
	g, err := gif.DecodeAll(bytes.NewReader(gifBytes))
	if err != nil {
		t.Fatal(err)
	}
	// Verify final composited frame matches static legacy+scanlines RenderImage pixel-for-pixel!
	finalC, err := ansi.Parse(raw, ansi.Options{Width: 12})
	if err != nil {
		t.Fatal(err)
	}
	wantImg, _, err := RenderImage(finalC, PNGOptions{
		Scale:     2,
		Padding:   4,
		Aspect:    "legacy",
		Scanlines: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	snaps := compositeGIF(t, g)
	assertImagesEqualRGB(t, snaps[len(snaps)-1], wantImg, "baud GIF legacy+scanlines final frame")
	if meta.Frames != len(g.Image) {
		t.Fatalf("meta.Frames=%d != decoded=%d", meta.Frames, len(g.Image))
	}
}

func TestEdgeCasesDefaultsCustomBgClearScreenAndTransientColors(t *testing.T) {
	// 1. Default constructors sanity checks.
	dPNG := DefaultPNGOptions()
	if dPNG.Scale != DefaultScale || dPNG.Padding != DefaultPadding || dPNG.Font != "auto" || dPNG.Aspect != "auto" {
		t.Fatalf("unexpected DefaultPNGOptions: %+v", dPNG)
	}
	dGIF := DefaultGIFOptions()
	if dGIF.BlinkMS != DefaultBlinkMS || dGIF.Baud != DefaultBaud || dGIF.DelayCS != DefaultDelayCS ||
		dGIF.HoldCS != DefaultHoldCS || dGIF.MaxFrames != DefaultMaxFrames || dGIF.MaxPixelFrames != DefaultMaxPixelFrames {
		t.Fatalf("unexpected DefaultGIFOptions: %+v", dGIF)
	}

	// 2. RenderText: >16,383 runes warning + Latin1 Rune==0 fallback + C0/DEL handling.
	huge := ansi.NewCanvas(80, 210) // 80 * 210 = 16,800 runes > 16,383
	for y := 0; y < 210; y++ {
		for x := 0; x < 80; x++ {
			huge.Set(x, y, ansi.Cell{Glyph: 'A', Rune: 'A'})
		}
	}
	rHuge := RenderText(huge, DefaultTextOptions())
	if !hasWarningContaining(rHuge.Warnings, "16,383") && !hasWarningContaining(rHuge.Warnings, "16383") {
		t.Fatalf("expected Mattermost 16383 rune warning, got %v", rHuge.Warnings)
	}

	lat := ansi.NewCanvas(3, 1)
	lat.Encoding = cp437.Latin1
	lat.Set(0, 0, ansi.Cell{Glyph: 0xE9}) // 'é' via Latin1ToRune
	lat.Set(1, 0, ansi.Cell{Rune: 0x01})  // C0 visual CP437 ☺
	lat.Set(2, 0, ansi.Cell{Rune: 0x7F})  // DEL visual CP437 ⌂
	rLat := RenderText(lat, TextOptions{})
	if rLat.Text != "é☺⌂" {
		t.Fatalf("Latin1/C0/DEL text = %q, want %q", rLat.Text, "é☺⌂")
	}

	// 3. RenderPNG: custom bezel color + Rune-only cells (Glyph==0) for CP437 & Amiga + legacy TrueColor NRGBA.
	cRuneOnly := ansi.NewCanvas(3, 1)
	cRuneOnly.Set(0, 0, ansi.Cell{Rune: '█', FG: ansi.VGA(ansi.VGAWhite), BG: ansi.VGA(ansi.VGABlack)})
	cRuneOnly.Set(1, 0, ansi.Cell{Rune: '★', FG: ansi.VGA(ansi.VGAYellow), BG: ansi.VGA(ansi.VGABlack)}) // fallback CP437
	cRuneOnly.Set(2, 0, ansi.Cell{Rune: ' ', FG: ansi.VGA(ansi.VGALightGray), BG: ansi.VGA(ansi.VGABlack)})
	customBG := [3]uint8{0x12, 0x23, 0x34}
	imgCustom, _, err := RenderImage(cRuneOnly, PNGOptions{Scale: 1, Padding: 4, Background: customBG})
	if err != nil {
		t.Fatal(err)
	}
	br, bg, bb, _ := imgCustom.At(0, 0).RGBA()
	if br>>8 != 0x12 || bg>>8 != 0x23 || bb>>8 != 0x34 {
		t.Fatalf("custom bezel pixel = #%02X%02X%02X, want #122334", br>>8, bg>>8, bb>>8)
	}
	// Col 0 ('█' resolved via RuneToCP437) must draw white at (4, 4).
	wr, wg, wb, _ := imgCustom.At(4, 4).RGBA()
	if wr>>8 != 0xFF || wg>>8 != 0xFF || wb>>8 != 0xFF {
		t.Fatalf("Rune-only full block pixel = #%02X%02X%02X, want #FFFFFF", wr>>8, wg>>8, wb>>8)
	}

	cAmigaRune := ansi.NewCanvas(2, 1)
	cAmigaRune.Encoding = cp437.Latin1
	cAmigaRune.Set(0, 0, ansi.Cell{Rune: 'é', FG: ansi.VGA(ansi.VGAWhite), BG: ansi.VGA(ansi.VGABlack)})
	cAmigaRune.Set(1, 0, ansi.Cell{Rune: '★', FG: ansi.VGA(ansi.VGAWhite), BG: ansi.VGA(ansi.VGABlack)})
	if _, _, err := RenderImage(cAmigaRune, PNGOptions{Scale: 1, Padding: NoPadding}); err != nil {
		t.Fatalf("Amiga Rune-only RenderImage: %v", err)
	}

	// Legacy aspect + >256 TrueColor cells -> lossless *image.NRGBA.
	cLegTC := ansi.NewCanvas(30, 10)
	for i := 0; i < 300; i++ {
		cLegTC.Set(i%30, i/30, ansi.Cell{
			Glyph: 0xDB,
			Rune:  '█',
			FG:    ansi.RGB(uint8(i%256), uint8((i/256)*80), uint8((i*5)%256)),
			BG:    ansi.VGA(ansi.VGABlack),
		})
	}
	imgLegTC, metaLegTC, err := RenderImage(cLegTC, PNGOptions{Scale: 1, Padding: NoPadding, Aspect: "legacy"})
	if err != nil {
		t.Fatal(err)
	}
	if !metaLegTC.IsTrueColor {
		t.Fatalf("expected IsTrueColor=true for legacy 300-color canvas, got %T", imgLegTC)
	}

	// 4. RenderBlinkGIF: error guards, BlinkMS clamping, MaxPixelFrames scale-down & exceeded, TrueColor quantization.
	if _, _, err := RenderBlinkGIF(nil, GIFOptions{}); !errors.Is(err, ErrNilCanvas) {
		t.Fatalf("RenderBlinkGIF(nil) = %v, want ErrNilCanvas", err)
	}
	if _, _, err := RenderBlinkGIF(ansi.NewCanvas(10, 0), GIFOptions{}); !errors.Is(err, ErrEmptyCanvas) {
		t.Fatalf("RenderBlinkGIF(empty) = %v, want ErrEmptyCanvas", err)
	}

	cBlinkTC := ansi.NewCanvas(30, 10)
	for i := 0; i < 300; i++ {
		cBlinkTC.Set(i%30, i/30, ansi.Cell{
			Glyph: 0xDB,
			Rune:  '█',
			FG:    ansi.RGB(uint8(i%256), uint8((i/256)*90), uint8((i*7)%256)),
			BG:    ansi.VGA(ansi.VGABlack),
			Blink: i == 5,
		})
	}
	// Tight budget forces Scale 2 -> Scale 1 AND BlinkMS=5 clamps to 2 cs AND >255 colors quantizes!
	// Scale 1 size: 240x160 = 38,400 px -> 2 frames = 76,800 <= 100,000; Scale 2: 480x320*2 = 307,200 > 100,000.
	bBlinkTC, mBlinkTC, err := RenderBlinkGIF(cBlinkTC, GIFOptions{
		PNGOptions:     PNGOptions{Scale: 2, Padding: NoPadding},
		BlinkMS:        5,
		MaxPixelFrames: 100_000,
	})
	if err != nil {
		t.Fatalf("TrueColor RenderBlinkGIF: %v", err)
	}
	if mBlinkTC.Width != 240 || mBlinkTC.Height != 160 || mBlinkTC.PaletteSize > 256 {
		t.Fatalf("unexpected TrueColor blink meta: %+v", mBlinkTC)
	}
	if !hasWarningContaining(mBlinkTC.Warnings, "scale reduced") ||
		!hasWarningContaining(mBlinkTC.Warnings, "clamped") ||
		!hasWarningContaining(mBlinkTC.Warnings, "quantized") {
		t.Fatalf("expected scale/clamp/quantized warnings, got %v", mBlinkTC.Warnings)
	}
	if _, err := gif.DecodeAll(bytes.NewReader(bBlinkTC)); err != nil {
		t.Fatalf("gif.DecodeAll TrueColor blink: %v", err)
	}

	if _, _, err := RenderBlinkGIF(cBlinkTC, GIFOptions{MaxPixelFrames: 10}); !errors.Is(err, ErrPixelBudgetExceeded) {
		t.Fatalf("expected ErrPixelBudgetExceeded for impossible blink budget, got %v", err)
	}

	// 5. RenderBaudGIF: empty payload, plain .diz, ESC[2J clear-screen, no-op delay accumulation,
	// HoldCS < 0 & HoldCS == 1, custom bezel, and transient >255 color overflow mid-stream!
	if _, _, err := RenderBaudGIF(nil, ansi.Options{}, GIFOptions{}); !errors.Is(err, ErrEmptyCanvas) {
		t.Fatalf("RenderBaudGIF(nil) = %v, want ErrEmptyCanvas", err)
	}

	// Plain .diz without ANSI CSI + HoldCS < 0 (uses DelayCS) + custom bezel.
	diz := []byte("╔══════════════╗\r\n║ FILE_ID.DIZ! ║\r\n╚══════════════╝")
	bDiz, mDiz, err := RenderBaudGIF(diz, ansi.Options{Format: "diz"}, GIFOptions{
		PNGOptions: PNGOptions{Scale: 1, Padding: 6, Background: customBG},
		Baud:       2400,
		DelayCS:    4,
		HoldCS:     -1,
	})
	if err != nil {
		t.Fatalf("plain .diz RenderBaudGIF: %v", err)
	}
	gDiz, err := gif.DecodeAll(bytes.NewReader(bDiz))
	if err != nil {
		t.Fatal(err)
	}
	if gDiz.Delay[len(gDiz.Delay)-1] != 4 || mDiz.Frames != len(gDiz.Image) {
		t.Fatalf("HoldCS=-1 final delay = %d, want 4", gDiz.Delay[len(gDiz.Delay)-1])
	}

	// ESC[2J clear screen + long no-op SGR sequence (triggers addFrameDelay) + HoldCS=1 clamp.
	var clearSeq bytes.Buffer
	clearSeq.WriteString("\x1b[1;31mFIRST SCREEN\r\nLINE TWO")
	// Long sequence of harmless SGR/cursor no-ops that span chunks without changing pixels.
	clearSeq.WriteString(strings.Repeat("\x1b[0m", 40))
	clearSeq.WriteString("\x1b[44m\x1b[2J\x1b[1;37mCLEARED!")
	bClr, mClr, err := RenderBaudGIF(clearSeq.Bytes(), ansi.Options{Width: 16}, GIFOptions{
		PNGOptions: PNGOptions{Scale: 1, Padding: NoPadding},
		Baud:       2400,
		DelayCS:    5,
		HoldCS:     1, // clamps to 2
	})
	if err != nil {
		t.Fatalf("ESC[2J RenderBaudGIF: %v", err)
	}
	if !hasWarningContaining(mClr.Warnings, "HoldCS") {
		t.Fatalf("expected HoldCS clamp warning, got %v", mClr.Warnings)
	}
	gClr, err := gif.DecodeAll(bytes.NewReader(bClr))
	if err != nil {
		t.Fatal(err)
	}
	snapsClr := compositeGIF(t, gClr)
	wantClrCanvas, _ := ansi.Parse(clearSeq.Bytes(), ansi.Options{Width: 16})
	wantClrImg, _, _ := RenderImage(wantClrCanvas, PNGOptions{Scale: 1, Padding: NoPadding})
	assertImagesEqualRGB(t, snapsClr[len(snapsClr)-1], wantClrImg, "ESC[2J baud GIF final frame")

	// Transient color overflow: draws 270 distinct RGB cells across a 30x9 grid,
	// then clears the entire screen with ESC[2J so finalCanvas has only 2 colors,
	// forcing encodeBaudStream's dynamic mid-stream quantization retry path!
	var trans bytes.Buffer
	for y := 0; y < 9; y++ {
		for x := 0; x < 30; x++ {
			i := y*30 + x
			fmt.Fprintf(&trans, "\x1b[38;2;%d;%d;%dm█", i%256, (i/256)*100+10, (i*3+5)%256)
		}
		if y < 8 {
			trans.WriteString("\r\n")
		}
	}
	trans.WriteString("\x1b[0m\x1b[2J\x1b[32mX")
	bTrans, mTrans, err := RenderBaudGIF(trans.Bytes(), ansi.Options{Width: 30}, GIFOptions{
		PNGOptions: PNGOptions{Scale: 1, Padding: NoPadding},
		Baud:       9600,
		DelayCS:    5,
		MaxFrames:  180,
	})
	if err != nil {
		t.Fatalf("transient color overflow RenderBaudGIF: %v", err)
	}
	if !hasWarningContaining(mTrans.Warnings, "quantized") || mTrans.PaletteSize > 256 {
		t.Fatalf("expected mid-stream quantization warning & <=256 palette, got %+v", mTrans)
	}
	if _, err := gif.DecodeAll(bytes.NewReader(bTrans)); err != nil {
		t.Fatalf("gif.DecodeAll transient overflow: %v", err)
	}
}
