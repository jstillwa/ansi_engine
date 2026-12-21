package bbs

import (
	"errors"
	"strings"
	"testing"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/cp437"
)

func TestParseFrameStyleAndGlyphs(t *testing.T) {
	wantCorners := map[FrameStyle][4]rune{
		FrameSingle: {'┌', '┐', '└', '┘'},
		FrameDouble: {'╔', '╗', '╚', '╝'},
		FrameMixedH: {'╒', '╕', '╘', '╛'},
		FrameMixedV: {'╓', '╖', '╙', '╜'},
		FrameBlock:  {'█', '█', '█', '█'},
	}

	for style, corners := range wantCorners {
		parsed, err := ParseFrameStyle(string(style))
		if err != nil || parsed != style {
			t.Fatalf("ParseFrameStyle(%q) = (%q, %v), want %q", style, parsed, err, style)
		}
		g := style.Glyphs()
		got := [4]rune{
			cp437.ToRune(g.TopLeft),
			cp437.ToRune(g.TopRight),
			cp437.ToRune(g.BottomLeft),
			cp437.ToRune(g.BottomRight),
		}
		if got != corners {
			t.Errorf("style %q corners = %q, want %q", style, string(got[:]), string(corners[:]))
		}
	}

	if parsed, err := ParseFrameStyle(""); err != nil || parsed != FrameDouble {
		t.Errorf("empty frame style = (%q, %v), want FrameDouble", parsed, err)
	}
	if parsed, err := ParseFrameStyle("none"); err != nil || parsed != FrameNone || parsed.HasBorder() {
		t.Errorf("none frame style unexpected: %q, %v", parsed, err)
	}
	if _, err := ParseFrameStyle("bogus-style"); !errors.Is(err, ErrUnknownFrameStyle) {
		t.Errorf("expected ErrUnknownFrameStyle, got %v", err)
	}
	if len(ListFrameStyles()) != 6 {
		t.Errorf("expected 6 frame styles, got %d", len(ListFrameStyles()))
	}
}

func TestDrawFrameTitleFooterDividerShadow(t *testing.T) {
	c := ansi.NewCanvas(44, 8)
	opts := FrameOptions{
		Style:       FrameDouble,
		Shadow:      true,
		ShadowGlyph: 0xB0, // '░'
		Title:       "SYSTEM NOTICE",
		TitleAlign:  AlignLeft,
		Footer:      "28800 BPS | CP437 | ANSI-BBS",
		FooterAlign: AlignCenter,
		Theme:       ThemeClassicBBS,
	}

	DrawFrame(c, 0, 0, 42, 7, opts)
	DrawDivider(c, 0, 3, 42, "", opts)

	topRow := canvasRowString(c, 0)
	if !strings.HasPrefix(topRow, "╔══[ SYSTEM NOTICE ]═") {
		t.Errorf("top border unexpected: %q", topRow)
	}
	if c.At(41, 0).Rune != '╗' {
		t.Errorf("top-right corner = %q, want '╗'", c.At(41, 0).Rune)
	}
	// Right shadow starts at row 1 (row 0 cols 42..43 remain blank).
	if c.At(42, 0).Rune != ' ' || c.At(43, 0).Rune != ' ' {
		t.Errorf("row 0 shadow area should be blank, got %q %q", c.At(42, 0).Rune, c.At(43, 0).Rune)
	}
	for row := 1; row <= 7; row++ {
		if c.At(42, row).Rune != '░' || c.At(43, row).Rune != '░' {
			t.Errorf("row %d right shadow expected '░', got %q %q", row, c.At(42, row).Rune, c.At(43, row).Rune)
		}
	}
	// Bottom shadow spans row 7 cols 2..43; cols 0..1 remain blank.
	if c.At(0, 7).Rune != ' ' || c.At(1, 7).Rune != ' ' {
		t.Errorf("row 7 cols 0..1 should be blank, got %q %q", c.At(0, 7).Rune, c.At(1, 7).Rune)
	}
	for col := 2; col < 44; col++ {
		if c.At(col, 7).Rune != '░' {
			t.Errorf("row 7 col %d bottom shadow expected '░', got %q", col, c.At(col, 7).Rune)
		}
	}

	// Divider row uses ╠ ... ╣.
	if c.At(0, 3).Rune != '╠' || c.At(41, 3).Rune != '╣' || c.At(10, 3).Rune != '═' {
		t.Errorf("divider row unexpected: %q", canvasRowString(c, 3))
	}

	// Footer embedded cleanly in bottom border.
	botRow := canvasRowString(c, 6)
	if !strings.Contains(botRow, "[ 28800 BPS | CP437 | ANSI-BBS ]") {
		t.Errorf("bottom border missing footer: %q", botRow)
	}
	if c.At(0, 6).Rune != '╚' || c.At(41, 6).Rune != '╝' {
		t.Errorf("bottom corners unexpected: %q ... %q", c.At(0, 6).Rune, c.At(41, 6).Rune)
	}
}

func TestDrawFrameAllAlignmentsAndBlockStyle(t *testing.T) {
	c := ansi.NewCanvas(30, 5)
	DrawFrame(c, 0, 0, 30, 5, FrameOptions{
		Style:       FrameBlock,
		Title:       "HELLO",
		TitleAlign:  AlignCenter,
		Footer:      "END",
		FooterAlign: AlignRight,
		Theme:       ThemeCyber,
	})

	topRow := canvasRowString(c, 0)
	if c.At(0, 0).Rune != '█' || c.At(1, 0).Rune != '▀' || c.At(29, 0).Rune != '█' {
		t.Errorf("block top border unexpected: %q", topRow)
	}
	idx := strings.Index(topRow, "[ HELLO ]")
	if idx < 0 {
		t.Fatalf("missing [ HELLO ] in block border: %q", topRow)
	}
	runeCol := len([]rune(topRow[:idx]))
	if runeCol < 9 || runeCol > 11 {
		t.Errorf("expected centered title in block border, runeCol=%d row=%q", runeCol, topRow)
	}

	botRow := canvasRowString(c, 4)
	if c.At(0, 4).Rune != '█' || c.At(1, 4).Rune != '▄' || c.At(29, 4).Rune != '█' {
		t.Errorf("block bottom border unexpected: %q", botRow)
	}
	if !strings.HasSuffix(botRow, "[ END ]▄▄█") {
		t.Errorf("expected right-aligned footer in block border, got %q", botRow)
	}
}

func TestDrawFieldRowWrapping(t *testing.T) {
	c := ansi.NewCanvas(36, 5)
	rows := DrawFieldRow(c, 2, 1, 30, "Status", "|10Online|07 on node one ready for calls", FieldRowOptions{
		KeyWidth: 6,
		Theme:    ThemeClassicBBS,
	})
	if rows < 2 {
		t.Fatalf("expected wrapped value to span >= 2 rows, got %d", rows)
	}
	r1 := canvasRowString(c, 1)
	if !strings.Contains(r1, "Status : Online") {
		t.Errorf("row 1 = %q, want 'Status : Online'", r1)
	}
	// Verify 'O' in "Online" received Bright Green from |10 markup.
	oCol := strings.Index(r1, "Online")
	if oCol < 0 || c.At(oCol, 1).FG != ansi.VGA(ansi.VGABrightGreen) {
		t.Errorf("expected BrightGreen FG on 'Online', cell=%+v", c.At(oCol, 1))
	}
	// Continuation row aligns directly under value column (x + keyW + 3 = 11).
	if c.At(11, 2).Rune == ' ' {
		t.Errorf("expected continuation text at col 11, row 2 = %q", canvasRowString(c, 2))
	}
}

func TestThemesLookupAndPresets(t *testing.T) {
	themes := ListThemes()
	if len(themes) != 5 {
		t.Fatalf("expected 5 built-in themes, got %d", len(themes))
	}
	for _, name := range themes {
		th, ok := LookupTheme(name)
		if !ok {
			t.Errorf("LookupTheme(%q) failed", name)
		}
		if th.Name != name {
			t.Errorf("theme.Name = %q, want %q", th.Name, name)
		}
	}
	// Check alias lookup, ResolveTheme fallback, and unknown error.
	if th, ok := LookupTheme("NORTON"); !ok || th.Name != "ice-blue" {
		t.Errorf("alias NORTON = (%q, %v), want ice-blue", th.Name, ok)
	}
	if th := ResolveTheme("amber"); th.Name != "amber" {
		t.Errorf("ResolveTheme(amber) = %q, want amber", th.Name)
	}
	if th := ResolveTheme("nonexistent"); th.Name != "classic-bbs" {
		t.Errorf("ResolveTheme(nonexistent) = %q, want classic-bbs fallback", th.Name)
	}
	if th, err := ThemeNamed(""); err != nil || th.Name != "classic-bbs" {
		t.Errorf("ThemeNamed('') = (%q, %v), want classic-bbs", th.Name, err)
	}
	if _, err := ThemeNamed("missing-theme"); !errors.Is(err, ErrUnknownTheme) {
		t.Errorf("expected ErrUnknownTheme, got %v", err)
	}
}

func TestDrawTextDividerLabelAndUnframedDrawFrame(t *testing.T) {
	c := ansi.NewCanvas(32, 6)
	DrawFrame(c, 0, 0, 32, 6, FrameOptions{
		Style:  FrameNone,
		Title:  "UNFRAMED",
		Footer: "STATUS",
		Theme:  Theme{Name: "green-crt"},
	})
	DrawDivider(c, 0, 2, 32, "SECTION", FrameOptions{Style: FrameDouble, Theme: ThemeGreenCRT})
	n := DrawText(c, 2, 3, 10, "Hello World\nIgnored", ansi.VGA(ansi.VGAYellow), ansi.VGA(ansi.VGABlack), false)
	if n != 10 {
		t.Errorf("DrawText wrote %d chars, want 10 (clipped to maxW)", n)
	}
	if !strings.Contains(canvasRowString(c, 2), "[ SECTION ]") {
		t.Errorf("divider label missing: %q", canvasRowString(c, 2))
	}
	if !strings.Contains(canvasRowString(c, 3), "Hello Worl") {
		t.Errorf("DrawText row mismatch: %q", canvasRowString(c, 3))
	}
	if got := truncateRunes("ABCDEFGHIJ", 5); got != "ABCDE" {
		t.Errorf("truncateRunes = %q, want ABCDE", got)
	}
}

func canvasRowString(c *ansi.Canvas, y int) string {
	row := c.Row(y)
	var sb strings.Builder
	sb.Grow(len(row))
	for _, cell := range row {
		r := cell.Rune
		if r == 0 {
			r = ' '
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

func canvasText(c *ansi.Canvas) string {
	var lines []string
	for y := 0; y < c.Height; y++ {
		lines = append(lines, canvasRowString(c, y))
	}
	return strings.Join(lines, "\n")
}
