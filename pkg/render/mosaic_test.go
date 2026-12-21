package render

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
)

func TestMosaicModesAndDefaults(t *testing.T) {
	d := DefaultMosaicOptions()
	if d.Mode != MosaicUnicode || d.MaxCols != DefaultMosaicMaxCols ||
		d.EmojiPrefix != DefaultMosaicEmojiPrefix || !d.AspectCorrect {
		t.Fatalf("unexpected DefaultMosaicOptions: %+v", d)
	}

	if MosaicUnicode.String() != "unicode" || MosaicVGAEmoji.String() != "vga-emoji" {
		t.Fatalf("unexpected MosaicMode.String(): %q, %q", MosaicUnicode.String(), MosaicVGAEmoji.String())
	}

	for _, tc := range []struct {
		in   string
		want MosaicMode
	}{
		{"", MosaicUnicode},
		{"unicode", MosaicUnicode},
		{"squares", MosaicUnicode},
		{"vga-emoji", MosaicVGAEmoji},
		{"vga_emoji", MosaicVGAEmoji},
		{"vga", MosaicVGAEmoji},
		{"emoji", MosaicVGAEmoji},
	} {
		got, err := ParseMosaicMode(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("ParseMosaicMode(%q) = (%v, %v), want (%v, nil)", tc.in, got, err, tc.want)
		}
	}
	if _, err := ParseMosaicMode("bogus"); err == nil {
		t.Fatalf("expected error from ParseMosaicMode(\"bogus\")")
	}

	// Nil and empty canvases return empty result without panic.
	if res := RenderMosaic(nil, DefaultMosaicOptions()); res.Text != "" || res.Cols != 0 || res.Rows != 0 {
		t.Fatalf("RenderMosaic(nil) = %+v, want empty", res)
	}
	if res := RenderMosaic(ansi.NewCanvas(80, 0), DefaultMosaicOptions()); res.Text != "" || res.EmojiCount != 0 {
		t.Fatalf("RenderMosaic(empty) = %+v, want empty", res)
	}
}

func TestRenderMosaicUnicodeColorMapping(t *testing.T) {
	cases := []struct {
		name  string
		color ansi.Color
		want  string
	}{
		{"vga-black", ansi.VGA(ansi.VGABlack), "⬛"},
		{"vga-dark-gray", ansi.VGA(ansi.VGADarkGray), "⬛"},
		{"vga-blue", ansi.VGA(ansi.VGABlue), "🟦"},
		{"vga-bright-blue", ansi.VGA(ansi.VGABrightBlue), "🟦"},
		{"vga-green", ansi.VGA(ansi.VGAGreen), "🟩"},
		{"vga-bright-green", ansi.VGA(ansi.VGABrightGreen), "🟩"},
		{"vga-red", ansi.VGA(ansi.VGARed), "🟥"},
		{"vga-bright-red", ansi.VGA(ansi.VGABrightRed), "🟥"},
		{"vga-yellow", ansi.VGA(ansi.VGAYellow), "🟨"},
		{"vga-brown", ansi.VGA(ansi.VGABrown), "🟫"},
		{"vga-magenta", ansi.VGA(ansi.VGAMagenta), "🟪"},
		{"vga-bright-magenta", ansi.VGA(ansi.VGABrightMagenta), "🟪"},
		{"vga-light-gray", ansi.VGA(ansi.VGALightGray), "⬜"},
		{"vga-white", ansi.VGA(ansi.VGAWhite), "⬜"},
		{"truecolor-orange", ansi.RGB(0xFF, 0x88, 0x00), "🟧"},
		{"truecolor-sky-blue", ansi.RGB(0x3B, 0x88, 0xC3), "🟦"},
	}

	c := ansi.NewCanvas(len(cases), 1)
	for i, tc := range cases {
		c.Set(i, 0, ansi.Cell{
			Glyph: 0xDB,
			Rune:  '█',
			FG:    tc.color,
			BG:    ansi.VGA(ansi.VGABlack),
		})
	}

	res := RenderMosaic(c, MosaicOptions{
		Mode:          MosaicUnicode,
		MaxCols:       len(cases),
		AspectCorrect: false,
	})
	if res.Cols != len(cases) || res.Rows != 1 || res.EmojiCount != len(cases) {
		t.Fatalf("unexpected dims: %+v", res)
	}

	var wantBuilder strings.Builder
	for _, tc := range cases {
		wantBuilder.WriteString(tc.want)
	}
	if res.Text != wantBuilder.String() {
		// Report exact index that differed for easy debugging.
		gotRunes := []rune(res.Text)
		for i, tc := range cases {
			wantRune := []rune(tc.want)[0]
			if i < len(gotRunes) && gotRunes[i] != wantRune {
				t.Errorf("%s (%s): got %c, want %c", tc.name, tc.color.Hex(), gotRunes[i], wantRune)
			}
		}
		t.Fatalf("Unicode mosaic text = %q, want %q", res.Text, wantBuilder.String())
	}
}

func TestRenderMosaicVGAEmojiExactAndCustomPrefix(t *testing.T) {
	// All 16 VGA colors on a 16x1 canvas -> must map 1:1 to :vga_0:..:vga_15:.
	c := ansi.NewCanvas(16, 1)
	for i := 0; i < 16; i++ {
		c.Set(i, 0, ansi.Cell{
			Glyph: 0xDB,
			Rune:  '█',
			FG:    ansi.VGA(uint8(i)),
			BG:    ansi.VGA(ansi.VGABlack),
		})
	}

	res := RenderMosaic(c, MosaicOptions{
		Mode:          MosaicVGAEmoji,
		MaxCols:       16,
		AspectCorrect: false,
	})
	var want strings.Builder
	for i := 0; i < 16; i++ {
		fmt.Fprintf(&want, ":vga_%d:", i)
	}
	if res.Text != want.String() {
		t.Fatalf("VGA emoji text = %q, want %q", res.Text, want.String())
	}

	// Custom prefix + TrueColor nearest VGA color (bright yellow-ish -> VGA 14).
	cTC := ansi.NewCanvas(2, 1)
	cTC.Set(0, 0, ansi.Cell{Glyph: 0xDB, Rune: '█', FG: ansi.RGB(0xF8, 0xFA, 0x50), BG: ansi.VGA(ansi.VGABlack)})
	cTC.Set(1, 0, ansi.Cell{Glyph: ' ', Rune: ' ', FG: ansi.VGA(ansi.VGAWhite), BG: ansi.VGA(ansi.VGABlue)}) // blank space -> BG!
	resTC := RenderMosaic(cTC, MosaicOptions{
		Mode:          MosaicVGAEmoji,
		MaxCols:       16,
		EmojiPrefix:   "bbs_",
		AspectCorrect: false,
	})
	if resTC.Text != ":bbs_14::bbs_1:" {
		t.Fatalf("custom prefix/BG text = %q, want %q", resTC.Text, ":bbs_14::bbs_1:")
	}
}

func TestRenderMosaicShadeCoverageAndAspectCorrection(t *testing.T) {
	// 1. Shade & blank coverage: white FG on black BG across ' ', ░, ▒, ▓, █.
	// Blended luminances: 0%, 25% (64->⬛), 50% (128->⬜/grey), 75% (191->⬜), 100% (255->⬜).
	// On red BG + blue FG: ' ' -> Red, ▒ -> Purple-ish (50/50), █ -> Blue!
	cShade := ansi.NewCanvas(3, 1)
	cShade.Set(0, 0, ansi.Cell{Glyph: ' ', Rune: ' ', FG: ansi.VGA(ansi.VGABrightBlue), BG: ansi.VGA(ansi.VGARed)})
	cShade.Set(1, 0, ansi.Cell{Glyph: 0xB1, Rune: '▒', FG: ansi.VGA(ansi.VGABrightBlue), BG: ansi.VGA(ansi.VGARed)})
	cShade.Set(2, 0, ansi.Cell{Glyph: 0xDB, Rune: '█', FG: ansi.VGA(ansi.VGABrightBlue), BG: ansi.VGA(ansi.VGARed)})
	rShade := RenderMosaic(cShade, MosaicOptions{
		Mode:          MosaicUnicode,
		MaxCols:       16,
		AspectCorrect: false,
	})
	if rShade.Text != "🟥🟪🟦" {
		t.Fatalf("shade blend text = %q, want %q", rShade.Text, "🟥🟪🟦")
	}

	// 2. AspectCorrect on 80x25 VGA 8x16 (640x400, 1.6:1):
	// MaxCols=16 with AspectCorrect=true -> 16x10 (1.6:1, NOT squished to 16x5!).
	c80 := ansi.NewCanvas(80, 25)
	for y := 0; y < 25; y++ {
		for x := 0; x < 80; x++ {
			c80.Set(x, y, ansi.Cell{Glyph: 0xDB, Rune: '█', FG: ansi.VGA(ansi.VGABrightCyan), BG: ansi.VGA(ansi.VGABlack)})
		}
	}
	rAspect := RenderMosaic(c80, DefaultMosaicOptions())
	if rAspect.Cols != 16 || rAspect.Rows != 10 || rAspect.EmojiCount != 160 {
		t.Fatalf("80x25 AspectCorrect=true dims = %dx%d (%d), want 16x10 (160)",
			rAspect.Cols, rAspect.Rows, rAspect.EmojiCount)
	}
	// Both >14 cols mobile warning AND >=24 Jumbomoji warning must trigger!
	if !hasWarningContaining(rAspect.Warnings, "14") {
		t.Errorf("expected Slack mobile (>14 cols) warning, got %v", rAspect.Warnings)
	}
	if !hasWarningContaining(rAspect.Warnings, "24") || !hasWarningContaining(rAspect.Warnings, "jumbomoji") {
		t.Errorf("expected Slack Jumbomoji (>=24) warning, got %v", rAspect.Warnings)
	}

	rNoAspect := RenderMosaic(c80, MosaicOptions{Mode: MosaicUnicode, MaxCols: 16, AspectCorrect: false})
	if rNoAspect.Cols != 16 || rNoAspect.Rows != 5 {
		t.Fatalf("80x25 AspectCorrect=false dims = %dx%d, want 16x5", rNoAspect.Cols, rNoAspect.Rows)
	}

	// 3. Half-block ▀ (0xDF) crisp separation with AspectCorrect=true on 8x16 font!
	// 4x2 canvas of Red-on-Blue ▀ -> 4 cols x 4 rows: rows 0 & 2 pure Red, rows 1 & 3 pure Blue!
	cHalf := ansi.NewCanvas(4, 2)
	for y := 0; y < 2; y++ {
		for x := 0; x < 4; x++ {
			cHalf.Set(x, y, ansi.Cell{
				Glyph: 0xDF, // ▀ upper half block
				Rune:  '▀',
				FG:    ansi.VGA(ansi.VGABrightRed),
				BG:    ansi.VGA(ansi.VGABlue),
			})
		}
	}
	rHalf := RenderMosaic(cHalf, DefaultMosaicOptions())
	wantHalf := "🟥🟥🟥🟥\n🟦🟦🟦🟦\n🟥🟥🟥🟥\n🟦🟦🟦🟦"
	if rHalf.Text != wantHalf {
		t.Fatalf("half-block aspect-corrected mosaic =\n%s\nwant:\n%s", rHalf.Text, wantHalf)
	}
	// 4 cols (<=14) and 16 emojis (<24) -> ZERO warnings!
	if len(rHalf.Warnings) != 0 {
		t.Fatalf("unexpected warnings for 4x4 (16-emoji) mosaic: %v", rHalf.Warnings)
	}

	// 4. Square 8x8 font (IBM VGA50) does not double height under AspectCorrect=true.
	c50 := ansi.NewCanvas(6, 4)
	c50.FontName = "IBM VGA50"
	r50 := RenderMosaic(c50, DefaultMosaicOptions())
	if r50.Cols != 6 || r50.Rows != 4 || r50.EmojiCount != 24 {
		t.Fatalf("VGA50 6x4 mosaic = %dx%d (%d), want 6x4 (24)", r50.Cols, r50.Rows, r50.EmojiCount)
	}
	// 6 cols (<=14) -> NO mobile wrap warning; 24 emojis (>=24) -> YES Jumbomoji warning!
	if hasWarningContaining(r50.Warnings, "14") {
		t.Errorf("did not expect >14 cols warning for 6-col mosaic: %v", r50.Warnings)
	}
	if !hasWarningContaining(r50.Warnings, "24") {
		t.Errorf("expected >=24 Jumbomoji warning for 24-emoji mosaic: %v", r50.Warnings)
	}
}

func TestRenderVGAEmojiPack(t *testing.T) {
	// Default size (0 -> 128x128)
	pack, err := RenderVGAEmojiPack(0)
	if err != nil {
		t.Fatalf("RenderVGAEmojiPack(0): %v", err)
	}
	if len(pack) != 16 {
		t.Fatalf("pack length = %d, want 16", len(pack))
	}

	for i, wantRGB := range ansi.VGAPalette {
		name := fmt.Sprintf("vga_%d.png", i)
		data, ok := pack[name]
		if !ok {
			t.Fatalf("missing key %q in VGA emoji pack", name)
		}
		if len(data) == 0 || len(data) > 4096 {
			t.Fatalf("%s size = %d bytes, expected tiny compact paletted PNG", name, len(data))
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("png.Decode(%s): %v", name, err)
		}
		palImg, ok := img.(*image.Paletted)
		if !ok {
			t.Fatalf("%s decoded as %T, want *image.Paletted", name, img)
		}
		if palImg.Bounds() != image.Rect(0, 0, DefaultVGAEmojiSize, DefaultVGAEmojiSize) {
			t.Fatalf("%s bounds = %v, want 128x128", name, palImg.Bounds())
		}
		if len(palImg.Palette) != 1 {
			t.Fatalf("%s palette len = %d, want 1", name, len(palImg.Palette))
		}
		// Spot check corners and center pixel for exact opaque VGA color (including #AA5500 brown at index 6).
		for _, pt := range [][2]int{{0, 0}, {64, 64}, {127, 127}} {
			r, g, b, a := palImg.At(pt[0], pt[1]).RGBA()
			if uint8(r>>8) != wantRGB[0] || uint8(g>>8) != wantRGB[1] || uint8(b>>8) != wantRGB[2] || a != 0xFFFF {
				t.Fatalf("%s pixel (%d,%d) = (#%02X%02X%02X, a=%x), want opaque #%02X%02X%02X",
					name, pt[0], pt[1], r>>8, g>>8, b>>8, a, wantRGB[0], wantRGB[1], wantRGB[2])
			}
		}
	}

	// Custom prefix and explicit size
	customPack, err := RenderVGAEmojiPackWithPrefix("ansi_", 32)
	if err != nil {
		t.Fatalf("RenderVGAEmojiPackWithPrefix: %v", err)
	}
	if len(customPack) != 16 {
		t.Fatalf("customPack length = %d, want 16", len(customPack))
	}
	img32, err := png.Decode(bytes.NewReader(customPack["ansi_6.png"]))
	if err != nil {
		t.Fatalf("png.Decode(ansi_6.png): %v", err)
	}
	if img32.Bounds() != image.Rect(0, 0, 32, 32) {
		t.Fatalf("ansi_6.png bounds = %v, want 32x32", img32.Bounds())
	}
}
