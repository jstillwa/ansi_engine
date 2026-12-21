package ansi

import (
	"bytes"
	"strings"
	"testing"

	"github.com/jstillwa/ansi_engine/pkg/cp437"
	"github.com/jstillwa/ansi_engine/pkg/sauce"
)

func TestPalettesAndColors(t *testing.T) {
	// Verify authentic IBM VGA 6-bit DAC palette including Brown #AA5500.
	wantVGA := [16]string{
		"#000000", "#0000AA", "#00AA00", "#00AAAA",
		"#AA0000", "#AA00AA", "#AA5500", "#AAAAAA",
		"#555555", "#5555FF", "#55FF55", "#55FFFF",
		"#FF5555", "#FF55FF", "#FFFF55", "#FFFFFF",
	}
	for i, want := range wantVGA {
		if got := VGA(uint8(i)).Hex(); got != want {
			t.Errorf("VGA(%d).Hex() = %s, want %s", i, got, want)
		}
	}

	// ANSIToVGA and VGAToANSI must be exact inverses.
	for i := 0; i < 8; i++ {
		if VGAToANSI[ANSIToVGA[i]] != uint8(i) {
			t.Errorf("VGAToANSI[ANSIToVGA[%d]] != %d", i, i)
		}
	}

	// Xterm 256 palette spot checks.
	if got := Xterm(1).Hex(); got != "#AA0000" { // ANSI red
		t.Errorf("Xterm(1) = %s, want #AA0000", got)
	}
	if got := Xterm(3).Hex(); got != "#AA5500" { // ANSI brown
		t.Errorf("Xterm(3) = %s, want #AA5500", got)
	}
	if got := Xterm(14).Hex(); got != "#55FFFF" { // ANSI bright cyan
		t.Errorf("Xterm(14) = %s, want #55FFFF", got)
	}
	if got := Xterm(16).Hex(); got != "#000000" {
		t.Errorf("Xterm(16) = %s, want #000000", got)
	}
	if got := Xterm(196).Hex(); got != "#FF0000" {
		t.Errorf("Xterm(196) = %s, want #FF0000", got)
	}
	if got := Xterm(231).Hex(); got != "#FFFFFF" {
		t.Errorf("Xterm(231) = %s, want #FFFFFF", got)
	}
	if got := Xterm(232).Hex(); got != "#080808" {
		t.Errorf("Xterm(232) = %s, want #080808", got)
	}
	if got := Xterm(255).Hex(); got != "#EEEEEE" {
		t.Errorf("Xterm(255) = %s, want #EEEEEE", got)
	}

	// TrueColor RGB
	c := RGB(0x12, 0x34, 0x56)
	r, g, b := c.RGB()
	if r != 0x12 || g != 0x34 || b != 0x56 || c.Hex() != "#123456" {
		t.Errorf("RGB(12,34,56) = (%02X,%02X,%02X) %s", r, g, b, c.Hex())
	}
}

func TestSGROrthogonalBoldBlinkICEAndExtendedColors(t *testing.T) {
	// Test bold before/after color, persistence across color changes, 22 normal,
	// 90-97 bright without mutating bold, 100-107 solid bright BG, reverse,
	// underline, conceal, 256-color, 24-bit SGR (semicolon & colon), PabloDraw t.
	src := strings.Join([]string{
		"\x1b[1;31mA",                        // col 0: Bright Red #FF5555 (bold)
		"\x1b[32mB",                          // col 1: Bright Green #55FF55 (bold persists)
		"\x1b[22mC",                          // col 2: Dark Green #00AA00 (bold off, color persists)
		"\x1b[33;1mD",                        // col 3: Yellow #FFFF55 (1 after 33)
		"\x1b[0;91mE",                        // col 4: Bright Red via 91 (bold=false)
		"\x1b[34mF",                          // col 5: Dark Blue #0000AA (bold still false!)
		"\x1b[104mG",                         // col 6: Bright Blue BG #5555FF, NOT blinking even w/o iCE
		"\x1b[0;5;44mH",                      // col 7: Blinking FG on Dark Blue BG (when !iCE)
		"\x1b[25mI",                          // col 8: Blink off, Dark Blue BG persists
		"\x1b[0;31;47;7mJ",                   // col 9: Reverse: FG=#AAAAAA, BG=#AA0000
		"\x1b[27;4mK",                        // col 10: Reverse off, Underline on
		"\x1b[0;38;5;196;48;5;232mL",         // col 11: 256-color FG #FF0000, BG #080808
		"\x1b[38;2;10;20;30;48;2;40;50;60mM", // col 12: 24-bit semicolon
		"\x1b[38:2::11:22:33;48:5:255mN",     // col 13: ISO-8613-3 colon form
		"\x1b[1;200;100;50t\x1b[0;5;15;25tO", // col 14: PabloDraw 24-bit t
		"\x1b[0;31;44;8mP",                   // col 15: Conceal (FG == BG)
		"\x1b[;32mQ",                         // col 16: Leading empty param resets, then dark green
	}, "")

	c, err := Parse([]byte(src), Options{Width: 40})
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	if !c.HasBlinkingCells() {
		t.Errorf("expected HasBlinkingCells() == true")
	}
	if !c.HasTrueColor() {
		t.Errorf("expected HasTrueColor() == true")
	}
	if !c.Has256Color() {
		t.Errorf("expected Has256Color() == true")
	}

	checks := []struct {
		x         int
		ch        rune
		fg        string
		bg        string
		blink     bool
		underline bool
	}{
		{0, 'A', "#FF5555", "#000000", false, false},
		{1, 'B', "#55FF55", "#000000", false, false},
		{2, 'C', "#00AA00", "#000000", false, false},
		{3, 'D', "#FFFF55", "#000000", false, false},
		{4, 'E', "#FF5555", "#000000", false, false},
		{5, 'F', "#0000AA", "#000000", false, false},
		{6, 'G', "#0000AA", "#5555FF", false, false},
		{7, 'H', "#AAAAAA", "#0000AA", true, false},
		{8, 'I', "#AAAAAA", "#0000AA", false, false},
		{9, 'J', "#AAAAAA", "#AA0000", false, false},
		{10, 'K', "#AA0000", "#AAAAAA", false, true},
		{11, 'L', "#FF0000", "#080808", false, false},
		{12, 'M', "#0A141E", "#28323C", false, false},
		{13, 'N', "#0B1621", "#EEEEEE", false, false},
		{14, 'O', "#C86432", "#050F19", false, false},
		{15, 'P', "#0000AA", "#0000AA", false, false},
		{16, 'Q', "#00AA00", "#000000", false, false},
	}

	for _, tc := range checks {
		cell := c.At(tc.x, 0)
		if cell.Rune != tc.ch {
			t.Errorf("col %d: Rune = %q, want %q", tc.x, cell.Rune, tc.ch)
		}
		if cell.FG.Hex() != tc.fg {
			t.Errorf("col %d (%c): FG = %s, want %s", tc.x, tc.ch, cell.FG.Hex(), tc.fg)
		}
		if cell.BG.Hex() != tc.bg {
			t.Errorf("col %d (%c): BG = %s, want %s", tc.x, tc.ch, cell.BG.Hex(), tc.bg)
		}
		if cell.Blink != tc.blink {
			t.Errorf("col %d (%c): Blink = %v, want %v", tc.x, tc.ch, cell.Blink, tc.blink)
		}
		if cell.Underline != tc.underline {
			t.Errorf("col %d (%c): Underline = %v, want %v", tc.x, tc.ch, cell.Underline, tc.underline)
		}
	}
}

func TestICEColorsFromSAUCEFormatOptionAndSyncTERM(t *testing.T) {
	// 1. .ice format enables iCE automatically.
	c, err := Parse([]byte("\x1b[5;44mA"), Options{Format: ".ice"})
	if err != nil {
		t.Fatal(err)
	}
	if !c.ICEColors || c.At(0, 0).BG.Hex() != "#5555FF" || c.At(0, 0).Blink || c.HasBlinkingCells() {
		t.Fatalf(".ice mode failed: ice=%v bg=%s blink=%v", c.ICEColors, c.At(0, 0).BG.Hex(), c.At(0, 0).Blink)
	}

	// 2. SAUCE NonBlink enables iCE, NinePixel, Aspect, Width, FontName.
	rec := &sauce.Record{
		Title:    "iCE Test",
		DataType: sauce.DataTypeCharacter,
		FileType: sauce.FileTypeANSi,
		TInfo1:   60,
		TInfo2:   10,
		TFlags:   sauce.NewANSiFlags(true, sauce.LetterSpacing9px, sauce.AspectRatioLegacy),
		TInfoS:   "IBM VGA",
	}
	raw := sauce.Append([]byte("\x1b[5;41mX"), rec)
	c2, err := Parse(raw, Options{PreserveHeight: true})
	if err != nil {
		t.Fatal(err)
	}
	if c2.Width != 60 || c2.Height != 10 || !c2.ICEColors || !c2.NinePixel || c2.Aspect != "legacy" || c2.FontName != "IBM VGA" {
		t.Fatalf("SAUCE metadata mismatch: w=%d h=%d ice=%v 9px=%v aspect=%q font=%q",
			c2.Width, c2.Height, c2.ICEColors, c2.NinePixel, c2.Aspect, c2.FontName)
	}
	if c2.At(0, 0).BG.Hex() != "#FF5555" || c2.At(0, 0).Blink {
		t.Fatalf("SAUCE iCE cell mismatch: bg=%s blink=%v", c2.At(0, 0).BG.Hex(), c2.At(0, 0).Blink)
	}

	// 3. SyncTERM CSI ? 33 h / l toggles iCE dynamically mid-stream.
	c3, err := Parse([]byte("\x1b[5;44mA\x1b[?33hB\x1b[?33lC"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !c3.At(0, 0).Blink || c3.At(0, 0).BG.Hex() != "#0000AA" {
		t.Errorf("before ?33h: bg=%s blink=%v", c3.At(0, 0).BG.Hex(), c3.At(0, 0).Blink)
	}
	if c3.At(1, 0).Blink || c3.At(1, 0).BG.Hex() != "#5555FF" {
		t.Errorf("during ?33h: bg=%s blink=%v", c3.At(1, 0).BG.Hex(), c3.At(1, 0).Blink)
	}
	if !c3.At(2, 0).Blink || c3.At(2, 0).BG.Hex() != "#0000AA" {
		t.Errorf("after ?33l: bg=%s blink=%v", c3.At(2, 0).BG.Hex(), c3.At(2, 0).Blink)
	}

	// 4. Blinking space alone does NOT trigger HasBlinkingCells.
	c4, err := Parse([]byte("\x1b[5;44m   "), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if c4.HasBlinkingCells() {
		t.Errorf("blinking spaces should not report HasBlinkingCells() == true")
	}
}

func TestPendingWrapPreventsCRLFDoubleSpacing(t *testing.T) {
	line80 := strings.Repeat("A", 80)

	// Case 1: 80 chars + next printable char (no CRLF) -> wraps to (0, 1).
	c1, err := Parse([]byte(line80+"B"), Options{Width: 80})
	if err != nil {
		t.Fatal(err)
	}
	if c1.Height != 2 || c1.At(79, 0).Rune != 'A' || c1.At(0, 1).Rune != 'B' {
		t.Fatalf("no-CRLF wrap failed: h=%d (79,0)=%q (0,1)=%q", c1.Height, c1.At(79, 0).Rune, c1.At(0, 1).Rune)
	}

	// Case 2: 80 chars + CRLF + next printable char -> NO phantom blank line!
	c2, err := Parse([]byte(line80+"\r\nB"), Options{Width: 80})
	if err != nil {
		t.Fatal(err)
	}
	if c2.Height != 2 || c2.At(79, 0).Rune != 'A' || c2.At(0, 1).Rune != 'B' {
		t.Fatalf("CRLF wrap double-spaced: h=%d (0,1)=%q (0,2)=%q", c2.Height, c2.At(0, 1).Rune, c2.At(0, 2).Rune)
	}

	// Case 3: 80 chars + bare Unix LF + next char -> NO phantom blank line!
	c3, err := Parse([]byte(line80+"\nB"), Options{Width: 80})
	if err != nil {
		t.Fatal(err)
	}
	if c3.Height != 2 || c3.At(0, 1).Rune != 'B' {
		t.Fatalf("bare LF wrap failed: h=%d (0,1)=%q", c3.Height, c3.At(0, 1).Rune)
	}

	// Case 4: 80 chars + SGR + next char -> SGR survives pending_wrap!
	c4, err := Parse([]byte(line80+"\x1b[1;32mB"), Options{Width: 80})
	if err != nil {
		t.Fatal(err)
	}
	if c4.Height != 2 || c4.At(0, 1).Rune != 'B' || c4.At(0, 1).FG.Hex() != "#55FF55" {
		t.Fatalf("SGR across pending_wrap failed: h=%d cell=%+v", c4.Height, c4.At(0, 1))
	}

	// Case 5: Disable autowrap via CSI ? 7 l -> overwrites last column.
	c5, err := Parse([]byte("\x1b[?7l"+strings.Repeat("X", 85)+"Z"), Options{Width: 80})
	if err != nil {
		t.Fatal(err)
	}
	if c5.Height != 1 || c5.At(79, 0).Rune != 'Z' {
		t.Fatalf("autowrap off failed: h=%d (79,0)=%q", c5.Height, c5.At(79, 0).Rune)
	}
}

func TestCursorCommandsEraseTabsBSAndEOF(t *testing.T) {
	// Test CUP, HVP, CUU, CUD, CUF, CUB, CNL, CPL, CHA, SCP/RCP, DEC 7/8,
	// ED (0/1/2), EL (0/1/2), TAB, BS, OSC ignore, DSR ignore, 0x1A stop.
	src := strings.Join([]string{
		"OLD CONTENT\r\nSECOND LINE",
		"\x1b[44m\x1b[2J",                // Clear entire canvas with Blue BG & home to (0,0)
		"\x1b[0m",                        // Reset SGR
		"AB\x08C",                        // Writes 'A' at (0,0), 'B' at (1,0), BS to (1,0), 'C' at (1,0)
		"\tD",                            // Tab from col 2 -> col 8, writes 'D' at (8,0)
		"\x1b[3;5HE",                     // CUP to row 2, col 4 (0-based): 'E'
		"\x1b[s",                         // SCP at (5, 2)
		"\x1b[2A\x1b[3CF",                // CUU 2 -> row 0, CUF 3 -> col 8: overwrites 'F' at (8,0)
		"\x1b[uG",                        // RCP -> (5, 2): writes 'G'
		"\x1b[1B\x1b[2DH",                // CUD 1 -> row 3, CUB 2 -> col 4: writes 'H'
		"\x1b[1EI",                       // CNL 1 -> (0, 4): writes 'I'
		"\x1b[2FJ",                       // CPL 2 -> (0, 2): writes 'J'
		"\x1b[10GK",                      // CHA 10 -> (9, 2): writes 'K'
		"\x1b[30;1fL",                    // HVP row 30 (>25 rows! dynamic growth): (0, 29) = 'L'
		"\x1b]0;Window Title\x07",        // OSC title ignored cleanly
		"\x1b]2;Title ST\x1b\\",          // OSC ST ignored cleanly
		"\x1b[6n",                        // DSR ignored cleanly
		"\x1b[1;15HXYZ\x1b[1;16H\x1b[0K", // Write XYZ at (14..16, 0), erase from col 15 to EOL -> keeps 'X', clears 'Y','Z'
		"\x1b7\x1b[31m\x1b[2;1HM\x1b8N",  // DEC save at (15,0) default SGR, write red M at (0,1), DEC restore -> writes gray N at (15,0)
		"\x1aSHOULD_NOT_APPEAR",          // 0x1A SUB stops parsing!
	}, "")

	c, err := Parse([]byte(src), Options{Width: 40})
	if err != nil {
		t.Fatal(err)
	}
	if c.Height != 30 {
		t.Fatalf("Height = %d, want 30 (dynamic >25 row growth)", c.Height)
	}
	// Row 1 col 39 should still have Blue BG from ED(2)!
	if c.At(39, 1).BG.Hex() != "#0000AA" {
		t.Errorf("ED(2) background at (39,1) = %s, want #0000AA", c.At(39, 1).BG.Hex())
	}
	// Check individual cells
	expect := []struct {
		x, y int
		r    rune
		fg   string
	}{
		{0, 0, 'A', "#AAAAAA"},
		{1, 0, 'C', "#AAAAAA"},
		{8, 0, 'F', "#AAAAAA"},
		{4, 2, 'E', "#AAAAAA"},
		{5, 2, 'G', "#AAAAAA"},
		{4, 3, 'H', "#AAAAAA"},
		{0, 4, 'I', "#AAAAAA"},
		{0, 2, 'J', "#AAAAAA"},
		{9, 2, 'K', "#AAAAAA"},
		{0, 29, 'L', "#AAAAAA"},
		{14, 0, 'X', "#AAAAAA"},
		{15, 0, 'N', "#AAAAAA"},
		{16, 0, ' ', "#AAAAAA"},
		{0, 1, 'M', "#AA0000"},
	}
	for _, tc := range expect {
		cell := c.At(tc.x, tc.y)
		if cell.Rune != tc.r || cell.FG.Hex() != tc.fg {
			t.Errorf("At(%d,%d) = (%q, %s), want (%q, %s)", tc.x, tc.y, cell.Rune, cell.FG.Hex(), tc.r, tc.fg)
		}
	}
}

func TestASCII_NFO_DIZ_UTF8_And_AmigaLatin1(t *testing.T) {
	// 1. .diz defaults to width 45
	diz, err := Parse([]byte("FILE_ID.DIZ\r\nCool BBS Release!\r\n"), Options{Format: ".diz"})
	if err != nil {
		t.Fatal(err)
	}
	if diz.Width != 45 || diz.Height != 2 || diz.Format != "diz" {
		t.Fatalf(".diz got %dx%d fmt=%q, want 45x2 diz", diz.Width, diz.Height, diz.Format)
	}

	// 2. .nfo dynamic width > 80 (92 cols) without wrapping!
	line92 := "╔" + strings.Repeat("═", 90) + "╗"
	utf8NFO := append([]byte{0xEF, 0xBB, 0xBF}, []byte(line92+"\n║"+strings.Repeat(" ", 90)+"║\n")...)
	nfo, err := Parse(utf8NFO, Options{Format: "nfo"})
	if err != nil {
		t.Fatal(err)
	}
	if nfo.Width != 92 || nfo.Height != 2 || nfo.Encoding != cp437.UTF8 {
		t.Fatalf(".nfo got %dx%d enc=%v, want 92x2 utf-8", nfo.Width, nfo.Height, nfo.Encoding)
	}
	// Verify both Unicode Rune AND reverse-mapped CP437 Glyph are populated!
	if nfo.At(0, 0).Rune != '╔' || nfo.At(0, 0).Glyph != 0xC9 {
		t.Errorf("(0,0) = rune=%q glyph=0x%02X, want '╔' / 0xC9", nfo.At(0, 0).Rune, nfo.At(0, 0).Glyph)
	}
	if nfo.At(91, 0).Rune != '╗' || nfo.At(91, 0).Glyph != 0xBB {
		t.Errorf("(91,0) = rune=%q glyph=0x%02X, want '╗' / 0xBB", nfo.At(91, 0).Rune, nfo.At(91, 0).Glyph)
	}

	// 3. Hybrid .asc containing ANSI escape sequences parses colors!
	hybrid, err := Parse([]byte("\x1b[1;36mHYBRID\x1b[0m"), Options{Format: "asc"})
	if err != nil {
		t.Fatal(err)
	}
	if hybrid.At(0, 0).Rune != 'H' || hybrid.At(0, 0).FG.Hex() != "#55FFFF" {
		t.Fatalf("hybrid .asc failed: %+v", hybrid.At(0, 0))
	}

	// 4. Amiga Latin-1 via SAUCE TInfoS = "Amiga Topaz 2+"
	amigaRec := &sauce.Record{
		DataType: sauce.DataTypeCharacter,
		FileType: sauce.FileTypeASCII,
		TInfo1:   80,
		TInfoS:   "Amiga Topaz 2+",
	}
	amigaRaw := sauce.Append([]byte("Caf\xE9 \xA9 1994\r\n"), amigaRec)
	amiga, err := Parse(amigaRaw, Options{Format: "asc"})
	if err != nil {
		t.Fatal(err)
	}
	if amiga.Encoding != cp437.Latin1 {
		t.Fatalf("Amiga encoding = %v, want latin1", amiga.Encoding)
	}
	if amiga.At(3, 0).Rune != 'é' || amiga.At(3, 0).Glyph != 0xE9 || amiga.At(5, 0).Rune != '©' {
		t.Fatalf("Amiga Latin-1 decode failed: (3,0)=%+v (5,0)=%+v", amiga.At(3, 0), amiga.At(5, 0))
	}

	// 5. Low CP437 visual glyphs (☺, ►, ⌂) render properly in .ans stream.
	cpRaw := []byte{0x01, 0x10, 0x7F, 0xDB}
	cpCanvas, err := Parse(cpRaw, Options{Width: 10})
	if err != nil {
		t.Fatal(err)
	}
	wantRunes := []rune{'☺', '►', '⌂', '█'}
	for i, wr := range wantRunes {
		if cpCanvas.At(i, 0).Rune != wr || cpCanvas.At(i, 0).Glyph != cpRaw[i] {
			t.Errorf("cp437[%d] = (%q, 0x%02X), want (%q, 0x%02X)",
				i, cpCanvas.At(i, 0).Rune, cpCanvas.At(i, 0).Glyph, wr, cpRaw[i])
		}
	}
}

func TestStreamingParserChunkBoundariesAndDirtyRect(t *testing.T) {
	payload := []byte(
		"\x1b[?33h" +
			"\x1b[1;36;5;44m╔══╗\r\n" +
			"\x1b[1;255;128;64t║Hi║\r\n" +
			"\x1b[0;32m╚══╝\x1aIGNORED",
	)

	ref, err := Parse(payload, Options{Width: 20, Encoding: cp437.UTF8})
	if err != nil {
		t.Fatal(err)
	}

	for _, chunkSize := range []int{1, 2, 3, 5, 7, 13} {
		p := NewParser(Options{Width: 20, Encoding: cp437.UTF8})
		var totalDirty Rect
		sawInEscape := false

		for off := 0; off < len(payload); off += chunkSize {
			end := off + chunkSize
			if end > len(payload) {
				end = len(payload)
			}
			dirty, changed := p.Feed(payload[off:end])
			if p.InEscape() {
				sawInEscape = true
			}
			if changed {
				if dirty.Empty() {
					t.Fatalf("chunkSize=%d off=%d: changed=true but dirty rect empty", chunkSize, off)
				}
				totalDirty = totalDirty.Union(dirty)
			}
		}

		if chunkSize == 1 && !sawInEscape {
			t.Errorf("chunkSize=1 should have observed InEscape() == true mid-CSI/UTF-8")
		}
		if !p.EOF() {
			t.Errorf("chunkSize=%d: expected EOF() == true after 0x1A", chunkSize)
		}
		if totalDirty != (Rect{MinX: 0, MinY: 0, MaxX: 4, MaxY: 3}) {
			t.Errorf("chunkSize=%d: totalDirty = %+v, want {0,0,4,3}", chunkSize, totalDirty)
		}

		got := p.Canvas()
		if got.Width != ref.Width || got.Height != ref.Height || got.ICEColors != ref.ICEColors {
			t.Fatalf("chunkSize=%d: canvas meta mismatch got=%dx%d ice=%v vs ref=%dx%d ice=%v",
				chunkSize, got.Width, got.Height, got.ICEColors, ref.Width, ref.Height, ref.ICEColors)
		}
		for y := 0; y < ref.Height; y++ {
			for x := 0; x < ref.Width; x++ {
				if got.At(x, y) != ref.At(x, y) {
					t.Fatalf("chunkSize=%d: cell(%d,%d) got=%+v, want=%+v",
						chunkSize, x, y, got.At(x, y), ref.At(x, y))
				}
			}
		}
	}
}

func TestCanvasHelpersPaletteAndDominantColor(t *testing.T) {
	c := NewCanvas(10, 2)
	// Mostly black bg, 3 white chars, 5 bright cyan chars, 2 red chars -> Dominant = #55FFFF
	for x := 0; x < 3; x++ {
		c.Set(x, 0, Cell{Glyph: 'W', Rune: 'W', FG: VGA(VGAWhite), BG: VGA(VGABlack)})
	}
	for x := 3; x < 8; x++ {
		c.Set(x, 0, Cell{Glyph: 0xDB, Rune: '█', FG: VGA(VGABrightCyan), BG: VGA(VGABlack)})
	}
	for x := 8; x < 10; x++ {
		c.Set(x, 0, Cell{Glyph: 'R', Rune: 'R', FG: VGA(VGARed), BG: VGA(VGABlack)})
	}

	if got := c.DominantColorHex(); got != "#55FFFF" {
		t.Errorf("DominantColorHex = %s, want #55FFFF", got)
	}

	pal := c.UsedPalette()
	// Should contain black, white, bright cyan, red (4 unique colors, NOT unused default #AAAAAA!)
	if len(pal) != 4 {
		t.Errorf("UsedPalette len = %d (%v), want 4", len(pal), pal)
	}

	// Monochrome canvas falls back to non-black gray/white
	mono := NewCanvas(5, 1)
	mono.Set(0, 0, Cell{Glyph: 'A', Rune: 'A', FG: VGA(VGALightGray), BG: VGA(VGABlack)})
	if got := mono.DominantColorHex(); got != "#AAAAAA" {
		t.Errorf("mono DominantColorHex = %s, want #AAAAAA", got)
	}

	// Empty canvas -> "#000000"
	empty := NewCanvas(5, 0)
	if got := empty.DominantColorHex(); got != "#000000" {
		t.Errorf("empty DominantColorHex = %s, want #000000", got)
	}

	// Clone independence
	cp := c.Clone()
	cp.Set(0, 0, Cell{Glyph: 'Z', Rune: 'Z', FG: VGA(VGAGreen), BG: VGA(VGABlack)})
	if c.At(0, 0).Rune != 'W' {
		t.Errorf("Clone mutated original canvas")
	}
}

func TestEncodeANSIRoundTrip(t *testing.T) {
	// 1. Rich CP437 + iCE + 256-color + TrueColor + Underline + full-width row + SAUCE
	orig := NewCanvas(10, 4)
	orig.ICEColors = true
	orig.Sauce = &sauce.Record{
		Title:    "Composed BBS Card",
		Author:   "SysOp",
		Group:    "ANSI Engine",
		Date:     "20261220",
		DataType: sauce.DataTypeCharacter,
		FileType: sauce.FileTypeANSi,
		TInfo1:   10,
		TInfo2:   4,
		TFlags:   sauce.NewANSiFlags(true, sauce.LetterSpacing8px, sauce.AspectRatioSquare),
		TInfoS:   "IBM VGA",
	}

	// Full-width row 0 (10/10 cols filled — tests pending_wrap round-trip!)
	for x := 0; x < 10; x++ {
		orig.Set(x, 0, Cell{
			Glyph: 0xCD,
			Rune:  '═',
			FG:    VGA(VGABrightCyan),
			BG:    VGA(VGABrightBlue), // iCE bright BG!
		})
	}
	// Row 1: 256-color + TrueColor + Underline
	orig.Set(0, 1, Cell{Glyph: 'A', Rune: 'A', FG: Xterm(196), BG: VGA(VGABlack), Underline: true})
	orig.Set(1, 1, Cell{Glyph: 'B', Rune: 'B', FG: RGB(12, 34, 56), BG: RGB(78, 90, 123)})
	orig.Set(2, 1, Cell{Glyph: 'C', Rune: 'C', FG: VGA(VGABrown), BG: VGA(VGAGreen)})
	// Row 2: completely blank
	// Row 3: final blank row with default attrs (tests height preservation!)

	encoded := EncodeANSI(orig)
	if !bytes.Contains(encoded, []byte("SAUCE00")) {
		t.Fatalf("expected SAUCE00 in encoded output")
	}

	parsed, err := Parse(encoded, Options{})
	if err != nil {
		t.Fatalf("re-parse error: %v", err)
	}
	if parsed.Width != orig.Width || parsed.Height != orig.Height || !parsed.ICEColors {
		t.Fatalf("round-trip dimensions/iCE: got %dx%d ice=%v, want %dx%d ice=true",
			parsed.Width, parsed.Height, parsed.ICEColors, orig.Width, orig.Height)
	}
	if parsed.Sauce == nil || parsed.Sauce.Title != "Composed BBS Card" {
		t.Fatalf("round-trip SAUCE lost: %+v", parsed.Sauce)
	}

	for y := 0; y < orig.Height; y++ {
		for x := 0; x < orig.Width; x++ {
			a, b := orig.At(x, y), parsed.At(x, y)
			if a.Glyph != b.Glyph || a.Rune != b.Rune || a.BG != b.BG || a.Underline != b.Underline {
				t.Errorf("cell(%d,%d) mismatch: got=%+v want=%+v", x, y, b, a)
			}
			if !a.IsBlank() && a.FG != b.FG {
				t.Errorf("cell(%d,%d) FG mismatch: got=%+v want=%+v", x, y, b.FG, a.FG)
			}
		}
	}

	// 2. Non-iCE blinking + bright aixterm BG (100-107) round-trip (without SAUCE)
	blinkCanvas := NewCanvas(8, 1)
	blinkCanvas.ICEColors = false
	blinkCanvas.Set(0, 0, Cell{Glyph: '!', Rune: '!', FG: VGA(VGAYellow), BG: VGA(VGARed), Blink: true})
	blinkCanvas.Set(1, 0, Cell{Glyph: '@', Rune: '@', FG: VGA(VGABlack), BG: VGA(VGABrightCyan), Blink: false})

	enc2 := EncodeANSI(blinkCanvas)
	p2, err := Parse(enc2, Options{Width: 8})
	if err != nil {
		t.Fatal(err)
	}
	if !p2.At(0, 0).Blink || p2.At(0, 0).FG.Hex() != "#FFFF55" || p2.At(0, 0).BG.Hex() != "#AA0000" {
		t.Errorf("blink round-trip cell 0: %+v", p2.At(0, 0))
	}
	if p2.At(1, 0).Blink || p2.At(1, 0).FG.Hex() != "#000000" || p2.At(1, 0).BG.Hex() != "#55FFFF" {
		t.Errorf("aixterm bright BG round-trip cell 1: %+v", p2.At(1, 0))
	}

	// 3. UTF-8 canvas round-trip
	u := NewCanvas(6, 1)
	u.Encoding = cp437.UTF8
	u.Set(0, 0, Cell{Glyph: 0xC9, Rune: '╔', FG: VGA(VGAWhite), BG: VGA(VGABlack)})
	u.Set(1, 0, Cell{Glyph: '?', Rune: 'λ', FG: VGA(VGABrightGreen), BG: VGA(VGABlack)})
	enc3 := EncodeANSI(u)
	p3, err := Parse(enc3, Options{Width: 6})
	if err != nil {
		t.Fatal(err)
	}
	if p3.Encoding != cp437.UTF8 || p3.At(0, 0).Rune != '╔' || p3.At(0, 0).Glyph != 0xC9 || p3.At(1, 0).Rune != 'λ' {
		t.Errorf("UTF-8 round-trip failed: enc=%v (0,0)=%+v (1,0)=%+v", p3.Encoding, p3.At(0, 0), p3.At(1, 0))
	}
}

func TestEdgeCasesEraseStrictLFMalformedCSIAndBrokenUTF8(t *testing.T) {
	// 1. ED(0), ED(1), EL(1), EL(2)
	src := "11111\r\n22222\r\n33333\x1b[2;3H\x1b[0J" // erase from (2,1) to end
	c, err := Parse([]byte(src), Options{Width: 5})
	if err != nil {
		t.Fatal(err)
	}
	if c.At(1, 1).Rune != '2' || c.At(2, 1).Rune != ' ' || c.At(0, 2).Rune != ' ' {
		t.Fatalf("ED(0) failed: row1=%q%q row2=%q", c.At(1, 1).Rune, c.At(2, 1).Rune, c.At(0, 2).Rune)
	}

	c1, err := Parse([]byte("11111\r\n22222\r\n33333\x1b[2;3H\x1b[1J"), Options{Width: 5})
	if err != nil {
		t.Fatal(err)
	}
	if c1.At(0, 0).Rune != ' ' || c1.At(2, 1).Rune != ' ' || c1.At(3, 1).Rune != '2' || c1.At(0, 2).Rune != '3' {
		t.Fatalf("ED(1) failed")
	}

	c2, err := Parse([]byte("ABCDE\x1b[1;3H\x1b[1K\r\nFGHIJ\x1b[2;2H\x1b[2K"), Options{Width: 5})
	if err != nil {
		t.Fatal(err)
	}
	if c2.At(2, 0).Rune != ' ' || c2.At(3, 0).Rune != 'D' || c2.At(0, 1).Rune != ' ' || c2.At(4, 1).Rune != ' ' {
		t.Fatalf("EL(1)/EL(2) failed")
	}

	// 2. StrictLF preserves column on bare LF
	sLF, err := Parse([]byte("AB\nC"), Options{Width: 10, StrictLF: true})
	if err != nil {
		t.Fatal(err)
	}
	if sLF.At(2, 1).Rune != 'C' || sLF.At(0, 1).Rune != ' ' {
		t.Fatalf("StrictLF failed: (0,1)=%q (2,1)=%q", sLF.At(0, 1).Rune, sLF.At(2, 1).Rune)
	}

	// 3. Truncated SGR 38;2;7;5m must NOT trigger reverse(7) or blink(5)
	mal, err := Parse([]byte("\x1b[38;2;7;5mA\x1b[8;25;80tB"), Options{Width: 10})
	if err != nil {
		t.Fatal(err)
	}
	if mal.At(0, 0).Reverse || mal.At(0, 0).Blink || mal.At(0, 0).Rune != 'A' || mal.At(1, 0).Rune != 'B' {
		t.Fatalf("malformed SGR/CSI corrupted state: %+v %+v", mal.At(0, 0), mal.At(1, 0))
	}

	// 4. 0x1A mid-CSI resets InEscape() and stops further Feed calls
	p := NewParser(Options{Width: 10})
	p.Feed([]byte("A\x1b[1;"))
	if !p.InEscape() {
		t.Fatalf("expected InEscape() == true mid-CSI")
	}
	_, ch := p.Feed([]byte("\x1a31mB"))
	if ch || !p.EOF() || p.InEscape() {
		t.Fatalf("0x1A mid-CSI: changed=%v eof=%v inEscape=%v", ch, p.EOF(), p.InEscape())
	}
	if _, ch2 := p.Feed([]byte("XYZ")); ch2 {
		t.Fatalf("Feed after EOF should not modify canvas")
	}

	// 5. DisableICE overrides .ice and SyncTERM CSI ? 33 h
	noICE, err := Parse([]byte("\x1b[?33h\x1b[5;44mA"), Options{Format: "ice", DisableICE: true})
	if err != nil {
		t.Fatal(err)
	}
	if noICE.ICEColors || !noICE.At(0, 0).Blink || noICE.At(0, 0).BG.Hex() != "#0000AA" {
		t.Fatalf("DisableICE failed: ice=%v cell=%+v", noICE.ICEColors, noICE.At(0, 0))
	}

	// 6. Broken UTF-8 sequence in explicit UTF-8 mode falls back cleanly without stalling
	broken, err := Parse([]byte{0xE2, 0x95, 'A', 0xFF, 'B'}, Options{Width: 10, Encoding: cp437.UTF8})
	if err != nil {
		t.Fatal(err)
	}
	if broken.At(2, 0).Rune != 'A' || broken.At(4, 0).Rune != 'B' {
		t.Fatalf("broken UTF-8 recovery failed: row0=%q%q%q%q%q",
			broken.At(0, 0).Rune, broken.At(1, 0).Rune, broken.At(2, 0).Rune, broken.At(3, 0).Rune, broken.At(4, 0).Rune)
	}

	// 7. Rect helpers
	var emptyR Rect
	if !emptyR.Empty() || emptyR.Width() != 0 || emptyR.Height() != 0 {
		t.Fatalf("empty Rect failed")
	}
	r := emptyR.AddPoint(2, 3).Union(Rect{MinX: 5, MinY: 1, MaxX: 8, MaxY: 4})
	if r.MinX != 2 || r.MinY != 1 || r.MaxX != 8 || r.MaxY != 4 || r.Width() != 6 || r.Height() != 3 {
		t.Fatalf("Rect union failed: %+v", r)
	}
}
