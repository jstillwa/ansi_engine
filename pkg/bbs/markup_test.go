package bbs

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
)

func TestParseMarkupPipeCodes(t *testing.T) {
	// Verify all 16 FG codes (|00..|15) in DOS VGA BGR order, all 8 std BG
	// codes (|16..|23), and all 8 bright iCE BG codes (|24..|31).
	for code := 0; code <= 15; code++ {
		in := "|" + twoDigits(code) + "X"
		spans := ParseMarkup(in, DefaultMarkupOptions())
		if len(spans) != 1 {
			t.Fatalf("pipe |%02d: got %d spans, want 1", code, len(spans))
		}
		if spans[0].Text != "X" {
			t.Fatalf("pipe |%02d: text=%q, want %q", code, spans[0].Text, "X")
		}
		wantFG := ansi.VGA(uint8(code))
		if spans[0].FG != wantFG {
			t.Errorf("pipe |%02d: FG=%+v, want %+v", code, spans[0].FG, wantFG)
		}
		wantBold := code >= 8
		if spans[0].Bold != wantBold {
			t.Errorf("pipe |%02d: Bold=%v, want %v", code, spans[0].Bold, wantBold)
		}
		if spans[0].BG != ansi.VGA(ansi.VGABlack) {
			t.Errorf("pipe |%02d: BG=%+v, want Black", code, spans[0].BG)
		}
	}

	// Verify BGR order specifically: |01=Blue, |04=Red, |06=Brown (#AA5500), |14=Yellow (#FFFF55).
	spans := ParseMarkup("|01B|04R|06N|14Y", MarkupOptions{})
	if len(spans) != 4 {
		t.Fatalf("got %d spans, want 4", len(spans))
	}
	if spans[0].FG.Hex() != "#0000AA" || spans[1].FG.Hex() != "#AA0000" ||
		spans[2].FG.Hex() != "#AA5500" || spans[3].FG.Hex() != "#FFFF55" {
		t.Errorf("unexpected DOS VGA BGR hexes: %s %s %s %s",
			spans[0].FG.Hex(), spans[1].FG.Hex(), spans[2].FG.Hex(), spans[3].FG.Hex())
	}

	// Verify standard BG |16..|23 and bright iCE BG |24..|31.
	for code := 16; code <= 31; code++ {
		in := "|" + twoDigits(code) + "A"
		iceSpans := ParseMarkup(in, MarkupOptions{})
		if len(iceSpans) != 1 {
			t.Fatalf("pipe |%02d (iCE): got %d spans, want 1", code, len(iceSpans))
		}
		wantBG := ansi.VGA(uint8(code - 16))
		if iceSpans[0].BG != wantBG || iceSpans[0].Blink {
			t.Errorf("pipe |%02d (iCE): BG=%+v Blink=%v, want BG=%+v Blink=false",
				code, iceSpans[0].BG, iceSpans[0].Blink, wantBG)
		}

		blinkSpans := ParseMarkup(in, MarkupOptions{BlinkMode: true})
		if len(blinkSpans) != 1 {
			t.Fatalf("pipe |%02d (blink): got %d spans, want 1", code, len(blinkSpans))
		}
		wantBlinkBG := ansi.VGA(uint8((code - 16) & 0x07))
		wantBlink := code >= 24
		if blinkSpans[0].BG != wantBlinkBG || blinkSpans[0].Blink != wantBlink {
			t.Errorf("pipe |%02d (blink): BG=%+v Blink=%v, want BG=%+v Blink=%v",
				code, blinkSpans[0].BG, blinkSpans[0].Blink, wantBlinkBG, wantBlink)
		}
	}
}

func TestParseMarkupPipeEscapesAndUnknowns(t *testing.T) {
	// Escaped '||' becomes single literal '|'; unknown |xx passes through literally.
	cases := []struct {
		in   string
		want string
	}{
		{"28800 BPS | CP437 | ANSI-BBS", "28800 BPS | CP437 | ANSI-BBS"},
		{"a||b", "a|b"},
		{"||||", "||"},
		{"|32hello|99|AB|1|", "|32hello|99|AB|1|"},
		{"|14Yellow || Still Yellow|07", "Yellow | Still Yellow"},
	}

	for _, tc := range cases {
		got := StripMarkup(tc.in, MarkupOptions{})
		if got != tc.want {
			t.Errorf("StripMarkup(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Disabled pipe parser leaves codes and || untouched.
	got := StripMarkup("|14hi||there", MarkupOptions{DisablePipe: true})
	if got != "|14hi||there" {
		t.Errorf("DisablePipe: got %q, want literal", got)
	}
}

func TestParseMarkupPCBoardCodes(t *testing.T) {
	// @X1E = Blue BG (1), Yellow FG (14)
	// @X4F = Red BG (4), Bright White FG (15)
	// @X9E = Bright Blue iCE BG (9) or blinking Blue BG (1), Yellow FG (14)
	spans := ParseMarkup("@X1EHello @X4FWorld@X9E!", MarkupOptions{})
	if len(spans) != 3 {
		t.Fatalf("got %d spans, want 3: %+v", len(spans), spans)
	}

	if spans[0].Text != "Hello " || spans[0].BG != ansi.VGA(ansi.VGABlue) || spans[0].FG != ansi.VGA(ansi.VGAYellow) || !spans[0].Bold {
		t.Errorf("span[0] unexpected: %+v", spans[0])
	}
	if spans[1].Text != "World" || spans[1].BG != ansi.VGA(ansi.VGARed) || spans[1].FG != ansi.VGA(ansi.VGAWhite) {
		t.Errorf("span[1] unexpected: %+v", spans[1])
	}
	if spans[2].Text != "!" || spans[2].BG != ansi.VGA(ansi.VGABrightBlue) || spans[2].FG != ansi.VGA(ansi.VGAYellow) || spans[2].Blink {
		t.Errorf("span[2] (iCE) unexpected: %+v", spans[2])
	}

	// BlinkMode turns @X9E into blinking dark Blue BG (1) with Yellow FG (14).
	blinkSpans := ParseMarkup("@X9EBLINK", MarkupOptions{BlinkMode: true})
	if len(blinkSpans) != 1 || blinkSpans[0].BG != ansi.VGA(ansi.VGABlue) || blinkSpans[0].FG != ansi.VGA(ansi.VGAYellow) || !blinkSpans[0].Blink {
		t.Errorf("PCBoard BlinkMode unexpected: %+v", blinkSpans)
	}

	// Invalid @X sequences and lowercase @x handles pass through literally.
	literal := StripMarkup("@XZZ @X1 @X @xdead @x1e", MarkupOptions{})
	if literal != "@XZZ @X1 @X @xdead @x1e" {
		t.Errorf("invalid/lowercase @X should pass literally, got %q", literal)
	}

	// Lowercase hex digits with uppercase @X are accepted.
	lowerHex := ParseMarkup("@X1eOK", MarkupOptions{})
	if len(lowerHex) != 1 || lowerHex[0].Text != "OK" || lowerHex[0].BG != ansi.VGA(ansi.VGABlue) || lowerHex[0].FG != ansi.VGA(ansi.VGAYellow) {
		t.Errorf("@X1e unexpected: %+v", lowerHex)
	}

	// DisablePCBoard preserves @X1E literally.
	if got := StripMarkup("@X1EOK", MarkupOptions{DisablePCBoard: true}); got != "@X1EOK" {
		t.Errorf("DisablePCBoard: got %q, want %q", got, "@X1EOK")
	}
}

func TestParseMarkupSynchronetCtrlA(t *testing.T) {
	// Test all FG letters (k/r/g/y/b/m/c/w), H (high), 0-7 (ANSI BG order), I (iCE/blink), N (normal).
	in := "\x01rRed\x01HBrRed\x01yYellow\x014OnBlue\x01IOnBrBlue\x01NBack"
	spans := ParseMarkup(in, MarkupOptions{})
	if len(spans) != 6 {
		t.Fatalf("got %d spans, want 6: %+v", len(spans), spans)
	}

	checks := []struct {
		text  string
		fg    uint8
		bg    uint8
		bold  bool
		blink bool
	}{
		{"Red", ansi.VGARed, ansi.VGABlack, false, false},
		{"BrRed", ansi.VGABrightRed, ansi.VGABlack, true, false},
		{"Yellow", ansi.VGAYellow, ansi.VGABlack, true, false},
		{"OnBlue", ansi.VGAYellow, ansi.VGABlue, true, false},
		{"OnBrBlue", ansi.VGAYellow, ansi.VGABrightBlue, true, false},
		{"Back", ansi.VGALightGray, ansi.VGABlack, false, false},
	}
	for i, want := range checks {
		got := spans[i]
		if got.Text != want.text || got.FG != ansi.VGA(want.fg) || got.BG != ansi.VGA(want.bg) || got.Bold != want.bold || got.Blink != want.blink {
			t.Errorf("span[%d] = %+v, want text=%q fg=%d bg=%d bold=%v blink=%v",
				i, got, want.text, want.fg, want.bg, want.bold, want.blink)
		}
	}

	// Verify BlinkMode with Ctrl-A I.
	bl := ParseMarkup("\x011\x01I\x01H\x01wALERT", MarkupOptions{BlinkMode: true})
	if len(bl) != 1 || bl[0].BG != ansi.VGA(ansi.VGARed) || bl[0].FG != ansi.VGA(ansi.VGAWhite) || !bl[0].Blink {
		t.Errorf("Ctrl-A BlinkMode unexpected: %+v", bl)
	}

	// Verify all 8 FG letters and all 8 BG digits map cleanly.
	fgLetters := map[byte]uint8{
		'k': ansi.VGABlack, 'r': ansi.VGARed, 'g': ansi.VGAGreen, 'y': ansi.VGABrown,
		'b': ansi.VGABlue, 'm': ansi.VGAMagenta, 'c': ansi.VGACyan, 'w': ansi.VGALightGray,
	}
	for ch, wantIdx := range fgLetters {
		sp := ParseMarkup(string([]byte{0x01, ch})+"X", MarkupOptions{})
		if len(sp) != 1 || sp[0].FG != ansi.VGA(wantIdx) {
			t.Errorf("Ctrl-A %q: got %+v, want VGA(%d)", ch, sp, wantIdx)
		}
	}
	bgDigits := map[byte]uint8{
		'0': ansi.VGABlack, '1': ansi.VGARed, '2': ansi.VGAGreen, '3': ansi.VGABrown,
		'4': ansi.VGABlue, '5': ansi.VGAMagenta, '6': ansi.VGACyan, '7': ansi.VGALightGray,
	}
	for ch, wantIdx := range bgDigits {
		sp := ParseMarkup(string([]byte{0x01, ch})+"X", MarkupOptions{})
		if len(sp) != 1 || sp[0].BG != ansi.VGA(wantIdx) {
			t.Errorf("Ctrl-A BG %q: got %+v, want VGA(%d)", ch, sp, wantIdx)
		}
	}

	// Unrecognized Ctrl-A passes through literally, and DisableCtrlA disables it.
	if got := StripMarkup("\x01!ok", MarkupOptions{}); got != "\x01!ok" {
		t.Errorf("unknown Ctrl-A got %q, want %q", got, "\x01!ok")
	}
	if got := StripMarkup("\x01rok", MarkupOptions{DisableCtrlA: true}); got != "\x01rok" {
		t.Errorf("DisableCtrlA got %q, want %q", got, "\x01rok")
	}
}

func TestMarkupToANSIRoundTrip(t *testing.T) {
	// Round-trip through pkg/ansi.Parse in iCE mode.
	input := "|14Hello |12|17World|25ICE|07\n@X4FALERT@X07 \x01H\x01cSync\x01N"
	ansBytes := MarkupToANSI(input, MarkupOptions{})
	if len(ansBytes) == 0 {
		t.Fatal("MarkupToANSI returned empty slice")
	}

	canvas, err := ansi.Parse(ansBytes, ansi.Options{Width: 40})
	if err != nil {
		t.Fatalf("ansi.Parse failed: %v", err)
	}
	if !canvas.ICEColors {
		t.Errorf("expected canvas.ICEColors=true when bright iCE BG |25 was emitted")
	}

	// Row 0: "Hello WorldICE"
	// Check 'H' (col 0) is Yellow on Black.
	if cell := canvas.At(0, 0); cell.Rune != 'H' || cell.FG != ansi.VGA(ansi.VGAYellow) || cell.BG != ansi.VGA(ansi.VGABlack) {
		t.Errorf("cell(0,0) = %+v, want 'H' Yellow on Black", cell)
	}
	// Check 'W' (col 6) is Bright Red on Blue.
	if cell := canvas.At(6, 0); cell.Rune != 'W' || cell.FG != ansi.VGA(ansi.VGABrightRed) || cell.BG != ansi.VGA(ansi.VGABlue) {
		t.Errorf("cell(6,0) = %+v, want 'W' BrightRed on Blue", cell)
	}
	// Check 'I' (col 11) is Bright Red on Bright Blue (iCE BG 9).
	if cell := canvas.At(11, 0); cell.Rune != 'I' || cell.FG != ansi.VGA(ansi.VGABrightRed) || cell.BG != ansi.VGA(ansi.VGABrightBlue) || cell.Blink {
		t.Errorf("cell(11,0) = %+v, want 'I' BrightRed on BrightBlue non-blink", cell)
	}

	// Row 1: "ALERT Sync"
	if cell := canvas.At(0, 1); cell.Rune != 'A' || cell.FG != ansi.VGA(ansi.VGAWhite) || cell.BG != ansi.VGA(ansi.VGARed) {
		t.Errorf("cell(0,1) = %+v, want 'A' White on Red", cell)
	}
	if cell := canvas.At(6, 1); cell.Rune != 'S' || cell.FG != ansi.VGA(ansi.VGABrightCyan) || cell.BG != ansi.VGA(ansi.VGABlack) {
		t.Errorf("cell(6,1) = %+v, want 'S' BrightCyan on Black", cell)
	}

	// Round-trip in BlinkMode: bright BG code must produce Blink=true on dark BG.
	blinkBytes := MarkupToANSI("@X9EBLINK@X07ok", MarkupOptions{BlinkMode: true})
	blinkCanvas, err := ansi.Parse(blinkBytes, ansi.Options{Width: 20})
	if err != nil {
		t.Fatalf("ansi.Parse (blink) failed: %v", err)
	}
	if blinkCanvas.ICEColors {
		t.Errorf("expected blinkCanvas.ICEColors=false in BlinkMode")
	}
	if !blinkCanvas.HasBlinkingCells() {
		t.Errorf("expected blinkCanvas.HasBlinkingCells()=true")
	}
	if cell := blinkCanvas.At(0, 0); cell.Rune != 'B' || !cell.Blink || cell.BG != ansi.VGA(ansi.VGABlue) || cell.FG != ansi.VGA(ansi.VGAYellow) {
		t.Errorf("blink cell(0,0) = %+v, want blinking Yellow on Blue", cell)
	}
	if cell := blinkCanvas.At(5, 0); cell.Rune != 'o' || cell.Blink || cell.BG != ansi.VGA(ansi.VGABlack) {
		t.Errorf("post-blink cell(5,0) = %+v, want non-blinking 'o' on Black", cell)
	}
}

func TestWrapStyledColorPreserving(t *testing.T) {
	// 1. Mid-word color transition stays glued together on wrap.
	spans := ParseMarkup("Hi |14Super|12Man |10flies", MarkupOptions{})
	lines := WrapStyled(spans, 10)
	// Line 0: "Hi" (len 2; "Hi SuperMan" is 11 > 10)
	// Line 1: "SuperMan" (Yellow "Super" + BrightRed "Man", len 8)
	// Line 2: "flies" (BrightGreen, len 5)
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want 3: %+v", len(lines), lines)
	}
	if got := joinSpans(lines[0]); got != "Hi" {
		t.Errorf("line 0 = %q, want %q", got, "Hi")
	}
	if got := joinSpans(lines[1]); got != "SuperMan" {
		t.Errorf("line 1 = %q, want %q", got, "SuperMan")
	}
	if len(lines[1]) != 2 || lines[1][0].Text != "Super" || lines[1][0].FG != ansi.VGA(ansi.VGAYellow) ||
		lines[1][1].Text != "Man" || lines[1][1].FG != ansi.VGA(ansi.VGABrightRed) {
		t.Errorf("line 1 lost mid-word colors: %+v", lines[1])
	}
	if got := joinSpans(lines[2]); got != "flies" || lines[2][0].FG != ansi.VGA(ansi.VGABrightGreen) {
		t.Errorf("line 2 unexpected: %+v", lines[2])
	}

	// 2. Explicit newlines and blank paragraphs preserved.
	paraSpans := ParseMarkup("|11Line1\r\n\r\n|14Line3", MarkupOptions{})
	paraLines := WrapStyled(paraSpans, 40)
	if len(paraLines) != 3 {
		t.Fatalf("got %d paragraph lines, want 3", len(paraLines))
	}
	if joinSpans(paraLines[0]) != "Line1" || joinSpans(paraLines[1]) != "" || joinSpans(paraLines[2]) != "Line3" {
		t.Errorf("paragraph lines mismatch: %q | %q | %q",
			joinSpans(paraLines[0]), joinSpans(paraLines[1]), joinSpans(paraLines[2]))
	}

	// 3. Overlong word hard-breaks cleanly at width preserving colors.
	longSpans := ParseMarkup("|11ABCDE|13FGHIJ", MarkupOptions{})
	hardLines := WrapStyled(longSpans, 4)
	if len(hardLines) != 3 {
		t.Fatalf("hard break got %d lines, want 3", len(hardLines))
	}
	if joinSpans(hardLines[0]) != "ABCD" || joinSpans(hardLines[1]) != "EFGH" || joinSpans(hardLines[2]) != "IJ" {
		t.Errorf("hard break texts: %q, %q, %q", joinSpans(hardLines[0]), joinSpans(hardLines[1]), joinSpans(hardLines[2]))
	}
	// Line 1 ("EFGH") must split into 'E' (BrightCyan) and "FGH" (BrightMagenta).
	if len(hardLines[1]) != 2 || hardLines[1][0].Text != "E" || hardLines[1][0].FG != ansi.VGA(ansi.VGABrightCyan) ||
		hardLines[1][1].Text != "FGH" || hardLines[1][1].FG != ansi.VGA(ansi.VGABrightMagenta) {
		t.Errorf("hard break line 1 colors wrong: %+v", hardLines[1])
	}

	// 4. Invariant: every wrapped line has rune count <= width.
	for _, w := range []int{5, 12, 20, 44} {
		in := "  |14Welcome|07 to |11ANSI_ENGINE_SUPERCALIFRAGILISTIC|07 BBS! Enjoy @X1Eyour@X07 stay."
		wrapped := WrapStyled(ParseMarkup(in, MarkupOptions{}), w)
		for idx, ln := range wrapped {
			if n := utf8.RuneCountInString(joinSpans(ln)); n > w {
				t.Errorf("width=%d line[%d] rune count %d exceeds width: %q", w, idx, n, joinSpans(ln))
			}
		}
	}

	// 5. width <= 0 preserves paragraphs without word wrapping; tabs expand to spaces.
	tabLines := WrapStyled(ParseMarkup("a\tb\nc", MarkupOptions{}), 0)
	if len(tabLines) != 2 || joinSpans(tabLines[0]) != "a    b" || joinSpans(tabLines[1]) != "c" {
		t.Errorf("width=0 tab lines unexpected: %+v", tabLines)
	}
	if WrapStyled(nil, 20) != nil {
		t.Errorf("WrapStyled(nil) expected nil")
	}
}

func TestMarkupCustomRGBAndXtermDefaults(t *testing.T) {
	opts := MarkupOptions{
		DefaultFG: ansi.RGB(255, 180, 0),
		DefaultBG: ansi.Xterm(235),
	}
	spans := ParseMarkup("Amber|14VGA\x01NReset", opts)
	if len(spans) != 3 {
		t.Fatalf("got %d spans, want 3", len(spans))
	}
	if spans[0].FG != opts.DefaultFG || spans[0].BG != opts.DefaultBG {
		t.Errorf("span[0] custom default lost: %+v", spans[0])
	}
	if spans[1].FG != ansi.VGA(ansi.VGAYellow) || spans[1].BG != opts.DefaultBG {
		t.Errorf("span[1] VGA override unexpected: %+v", spans[1])
	}
	if spans[2].FG != opts.DefaultFG || spans[2].BG != opts.DefaultBG {
		t.Errorf("span[2] Ctrl-A N reset should restore custom defaults: %+v", spans[2])
	}

	// MarkupToANSI round-trips RGB and xterm-256 colors cleanly.
	out := MarkupToANSI("Amber|14VGA\x01NReset", opts)
	c, err := ansi.Parse(out, ansi.Options{Width: 40})
	if err != nil {
		t.Fatalf("ansi.Parse RGB/256 failed: %v", err)
	}
	if !c.HasTrueColor() || !c.Has256Color() {
		t.Errorf("expected HasTrueColor & Has256Color true")
	}
	if c.At(0, 0).FG != opts.DefaultFG || c.At(0, 0).BG != opts.DefaultBG {
		t.Errorf("reparsed cell(0,0) = %+v, want RGB FG + Xterm BG", c.At(0, 0))
	}

	// Empty inputs return nil/empty cleanly.
	if ParseMarkup("", opts) != nil || MarkupToANSI("", opts) != nil || StripMarkup("", opts) != "" {
		t.Errorf("empty markup inputs should return empty")
	}
}

func twoDigits(n int) string {
	return string([]byte{'0' + byte(n/10), '0' + byte(n%10)})
}

func joinSpans(spans []StyledSpan) string {
	var sb strings.Builder
	for _, sp := range spans {
		sb.WriteString(sp.Text)
	}
	return sb.String()
}
