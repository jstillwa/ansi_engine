package bbs

import (
	"errors"
	"strings"
	"testing"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/figlet"
	"github.com/jstillwa/ansi_engine/pkg/sauce"
)

func TestComposeMessageFullBulletin(t *testing.T) {
	c, err := ComposeMessage(MessageOptions{
		Title:      "SYSOP BULLETIN",
		Banner:     "BBS",
		BannerFont: "small",
		Body:       "|14Welcome|07 to @X1ENightfall BBS@X07!\nAll file areas are online & ready for downloads.",
		Fields: []Field{
			{Key: "SysOp", Value: "|11DarkStar"},
			{Key: "Modem", Value: "28800 BPS v.34 || CP437"},
		},
		Footer: "28800 BPS | CP437 | ANSI-BBS",
		Frame:  FrameDouble,
		Shadow: true,
		Width:  60,
		Theme:  ThemeClassicBBS,
		Author: "DarkStar",
		Group:  "Nightfall",
		Date:   "19960704",
	})
	if err != nil {
		t.Fatalf("ComposeMessage failed: %v", err)
	}

	if c.Width != 60 {
		t.Errorf("canvas.Width = %d, want 60 (shadow must stay within requested Width)", c.Width)
	}
	if c.Height < 12 {
		t.Errorf("canvas.Height = %d, expected >= 12", c.Height)
	}

	// Verify SAUCE metadata.
	if c.Sauce == nil {
		t.Fatal("expected populated c.Sauce")
	}
	if c.Sauce.Title != "SYSOP BULLETIN" || c.Sauce.Author != "DarkStar" || c.Sauce.Group != "Nightfall" || c.Sauce.Date != "19960704" {
		t.Errorf("unexpected SAUCE metadata: %+v", c.Sauce)
	}
	if c.Sauce.DataType != sauce.DataTypeCharacter || c.Sauce.FileType != sauce.FileTypeANSi {
		t.Errorf("unexpected SAUCE DataType/FileType: %v/%d", c.Sauce.DataType, c.Sauce.FileType)
	}
	if c.Sauce.Width() != c.Width || c.Sauce.Height() != c.Height {
		t.Errorf("SAUCE dims %dx%d != canvas dims %dx%d", c.Sauce.Width(), c.Sauce.Height(), c.Width, c.Height)
	}
	if c.Sauce.FontName() != "IBM VGA" || c.FontName != "IBM VGA" {
		t.Errorf("unexpected font metadata: sauce=%q canvas=%q", c.Sauce.FontName(), c.FontName)
	}

	text := canvasText(c)
	for _, needle := range []string{
		"[ SYSOP BULLETIN ]",
		"Welcome to Nightfall BBS!",
		"SysOp : DarkStar",
		"Modem : 28800 BPS v.34 | CP437",
		"[ 28800 BPS | CP437 | ANSI-BBS ]",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("composed message missing %q:\n%s", needle, text)
		}
	}

	// Verify inline color on "Welcome" (Yellow from |14) and "Nightfall BBS" (Yellow on Blue from @X1E).
	foundWelcome := false
	foundNightfall := false
	for y := 0; y < c.Height; y++ {
		rowStr := canvasRowString(c, y)
		if idx := strings.Index(rowStr, "Welcome"); idx >= 0 {
			foundWelcome = true
			if cell := c.At(idx, y); cell.FG != ansi.VGA(ansi.VGAYellow) {
				t.Errorf("'Welcome' FG = %+v, want Yellow", cell.FG)
			}
		}
		if idx := strings.Index(rowStr, "Nightfall BBS"); idx >= 0 {
			foundNightfall = true
			if cell := c.At(idx, y); cell.FG != ansi.VGA(ansi.VGAYellow) || cell.BG != ansi.VGA(ansi.VGABlue) {
				t.Errorf("'Nightfall BBS' = FG %+v BG %+v, want Yellow on Blue", cell.FG, cell.BG)
			}
		}
	}
	if !foundWelcome || !foundNightfall {
		t.Errorf("failed to locate styled body spans (welcome=%v, nightfall=%v)", foundWelcome, foundNightfall)
	}

	// Verify ANSI encode + parse round-trip preserves dimensions & SAUCE cleanly.
	encoded := ansi.EncodeANSI(c)
	reparsed, err := ansi.Parse(encoded, ansi.Options{})
	if err != nil {
		t.Fatalf("ansi.Parse(EncodeANSI) failed: %v", err)
	}
	if reparsed.Sauce == nil || reparsed.Sauce.Title != "SYSOP BULLETIN" || reparsed.Sauce.Author != "DarkStar" {
		t.Errorf("reparsed SAUCE mismatch: %+v", reparsed.Sauce)
	}
	if reparsed.Width != c.Width || reparsed.Height != c.Height {
		t.Errorf("reparsed dims %dx%d != original %dx%d", reparsed.Width, reparsed.Height, c.Width, c.Height)
	}
}

func TestComposeMessageWidthsFramesThemesAndICE(t *testing.T) {
	// Test 44-col mobile width, 60-col default, 80-col classic, and FrameNone.
	for _, w := range []int{0, 44, 60, 80} {
		c, err := ComposeMessage(MessageOptions{
			Title:  "TEST",
			Banner: "HELLO",
			Body:   "Compact BBS card rendered cleanly at every target width.",
			Width:  w,
			Shadow: true,
			Theme:  Theme{Name: "ice-blue"},
		})
		if err != nil {
			t.Fatalf("width=%d failed: %v", w, err)
		}
		wantW := w
		if wantW == 0 {
			wantW = DefaultMessageWidth
		}
		if c.Width != wantW {
			t.Errorf("width=%d: got c.Width=%d, want %d", w, c.Width, wantW)
		}
		// Theme ice-blue uses Blue panel background.
		if c.At(2, 2).BG != ansi.VGA(ansi.VGABlue) {
			t.Errorf("width=%d: expected ice-blue PanelBG=Blue, got %+v", w, c.At(2, 2).BG)
		}
	}

	// Verify iCE auto-detection when bright BG pipe code |25 is used in Body.
	iceCanvas, err := ComposeMessage(MessageOptions{
		Body:  "|15|25BRIGHT ICE BG",
		Frame: FrameSingle,
		Theme: ThemeAmber,
	})
	if err != nil {
		t.Fatalf("ComposeMessage iCE failed: %v", err)
	}
	if !iceCanvas.ICEColors || !iceCanvas.Sauce.ICEColors() {
		t.Errorf("expected ICEColors=true on canvas and SAUCE when |25 bright BG is present")
	}

	// Verify BlinkMode keeps ICEColors=false and marks cells blinking.
	blinkCanvas, err := ComposeMessage(MessageOptions{
		Body:   "@X9EFLASHING",
		Markup: &MarkupOptions{BlinkMode: true},
		Theme:  ThemeGreenCRT,
	})
	if err != nil {
		t.Fatalf("ComposeMessage blink failed: %v", err)
	}
	if blinkCanvas.ICEColors || !blinkCanvas.HasBlinkingCells() {
		t.Errorf("expected ICEColors=false and HasBlinkingCells=true, got ice=%v blink=%v",
			blinkCanvas.ICEColors, blinkCanvas.HasBlinkingCells())
	}

	// Verify FrameNone renders without box borders and keeps clean width.
	plain, err := ComposeMessage(MessageOptions{
		Title:  "PLAIN NOTICE",
		Body:   "No border frame here.",
		Footer: "END",
		Frame:  FrameNone,
		Width:  40,
	})
	if err != nil {
		t.Fatalf("FrameNone failed: %v", err)
	}
	if plain.Width != 40 {
		t.Errorf("FrameNone width = %d, want 40", plain.Width)
	}
	if strings.Contains(canvasText(plain), "╔") {
		t.Errorf("FrameNone should not draw double borders:\n%s", canvasText(plain))
	}

	// Verify solid BannerColor override works.
	c, err := ComposeMessage(MessageOptions{
		Banner:      "HI",
		BannerFont:  "small",
		BannerColor: ansi.VGA(ansi.VGABrightRed),
		Width:       40,
	})
	if err != nil {
		t.Fatalf("BannerColor override failed: %v", err)
	}
	sawBannerGlyph := false
	for y := 1; y < c.Height-1; y++ {
		for x := 1; x < c.Width-1; x++ {
			cell := c.At(x, y)
			if !cell.IsBlank() {
				sawBannerGlyph = true
				if cell.FG != ansi.VGA(ansi.VGABrightRed) {
					t.Errorf("banner cell(%d,%d) FG=%+v, want BrightRed", x, y, cell.FG)
				}
			}
		}
	}
	if !sawBannerGlyph {
		t.Error("expected non-blank banner glyphs")
	}
}

func TestComposeBanner(t *testing.T) {
	// Auto-sized compact hybrid banner.
	c, err := ComposeBanner("ANSI", "", 0, ThemeCyber)
	if err != nil {
		t.Fatalf("ComposeBanner failed: %v", err)
	}
	if c.Width < 20 || c.Height < 4 || c.Height > 10 {
		t.Errorf("unexpected banner dimensions: %dx%d", c.Width, c.Height)
	}
	if c.Sauce == nil || c.Sauce.Title != "ANSI" || c.Sauce.Width() != c.Width || c.Sauce.Height() != c.Height {
		t.Errorf("unexpected banner SAUCE: %+v", c.Sauce)
	}

	// Fixed-width banner auto-falls back from "standard" to "small" for wider text.
	narrow, err := ComposeBanner("SYSTEM", "", 40, ThemeAmber)
	if err != nil {
		t.Fatalf("ComposeBanner fixed width failed: %v", err)
	}
	if narrow.Width != 40 {
		t.Errorf("narrow banner width = %d, want 40", narrow.Width)
	}
	// Corners intact (no overflow).
	if narrow.At(0, 0).Rune != '╔' || narrow.At(39, 0).Rune != '╗' ||
		narrow.At(0, narrow.Height-1).Rune != '╚' || narrow.At(39, narrow.Height-1).Rune != '╝' {
		t.Errorf("banner frame corners corrupted:\n%s", canvasText(narrow))
	}

	// Error cases: blank text, unknown font, unknown theme, negative width.
	if _, err := ComposeBanner("   ", "", 40, Theme{}); !errors.Is(err, ErrEmptyBanner) {
		t.Errorf("expected ErrEmptyBanner, got %v", err)
	}
	if _, err := ComposeBanner("HI", "does-not-exist", 40, Theme{}); !errors.Is(err, figlet.ErrUnknownFont) {
		t.Errorf("expected figlet.ErrUnknownFont, got %v", err)
	}
	if _, err := ComposeBanner("HI", "", 40, Theme{Name: "nope"}); !errors.Is(err, ErrUnknownTheme) {
		t.Errorf("expected ErrUnknownTheme, got %v", err)
	}
	if _, err := ComposeBanner("HI", "", -10, Theme{}); !errors.Is(err, ErrInvalidWidth) {
		t.Errorf("expected ErrInvalidWidth, got %v", err)
	}
}

func TestComposeMessageErrors(t *testing.T) {
	if _, err := ComposeMessage(MessageOptions{Width: -1}); !errors.Is(err, ErrInvalidWidth) {
		t.Errorf("expected ErrInvalidWidth, got %v", err)
	}
	if _, err := ComposeMessage(MessageOptions{Frame: "weird"}); !errors.Is(err, ErrUnknownFrameStyle) {
		t.Errorf("expected ErrUnknownFrameStyle, got %v", err)
	}
	if _, err := ComposeMessage(MessageOptions{Theme: Theme{Name: "weird"}}); !errors.Is(err, ErrUnknownTheme) {
		t.Errorf("expected ErrUnknownTheme, got %v", err)
	}
	if _, err := ComposeMessage(MessageOptions{Banner: "HI", BannerFont: "missing"}); !errors.Is(err, figlet.ErrUnknownFont) {
		t.Errorf("expected figlet.ErrUnknownFont, got %v", err)
	}
}
