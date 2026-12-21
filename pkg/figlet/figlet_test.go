package figlet

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

func TestBundledFontsListAndLookup(t *testing.T) {
	got := List()
	want := []string{"banner", "slant", "small", "standard"}
	if len(got) != len(want) {
		t.Fatalf("List() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("List()[%d] = %q, want %q", i, got[i], want[i])
		}
	}

	// Ensure List returns a fresh copy.
	got[0] = "mutated"
	if List()[0] != "banner" {
		t.Fatal("List() returned internal slice")
	}

	for _, name := range []string{"standard", "STANDARD", "standard.flf", " small ", "Slant", "banner"} {
		f, ok := Lookup(name)
		if !ok || f == nil {
			t.Errorf("Lookup(%q) failed", name)
		}
	}

	for _, bad := range []string{"", "   ", "nonexistent", "comic.flf"} {
		if f, ok := Lookup(bad); ok || f != nil {
			t.Errorf("Lookup(%q) = (%v, %v), want (nil, false)", bad, f, ok)
		}
	}
}

func TestRenderMultiWordEveryBundledFont(t *testing.T) {
	phrases := []string{"BBS ONLINE", "ANSI ENGINE"}

	for _, fontName := range List() {
		f, ok := Lookup(fontName)
		if !ok {
			t.Fatalf("Lookup(%q) failed", fontName)
		}

		for _, phrase := range phrases {
			lines, err := Render(phrase, fontName)
			if err != nil {
				t.Fatalf("Render(%q, %q) error: %v", phrase, fontName, err)
			}
			if len(lines) != f.Height {
				t.Errorf("Render(%q, %q) got %d lines, want %d", phrase, fontName, len(lines), f.Height)
			}

			firstWidth := utf8.RuneCountInString(lines[0])
			if firstWidth == 0 {
				t.Errorf("Render(%q, %q) produced zero-width banner", phrase, fontName)
			}

			// Compute unsmushed full width to confirm kerning/smushing reduces width.
			naiveWidth := 0
			for _, r := range phrase {
				naiveWidth += len(f.glyphs[r][0])
			}
			if firstWidth >= naiveWidth {
				t.Errorf("Render(%q, %q) width=%d >= naive full width=%d (expected kerning/smushing)",
					phrase, fontName, firstWidth, naiveWidth)
			}

			nonBlankRows := 0
			for i, line := range lines {
				if w := utf8.RuneCountInString(line); w != firstWidth {
					t.Errorf("Render(%q, %q) row %d width=%d != row 0 width=%d", phrase, fontName, i, w, firstWidth)
				}
				if strings.ContainsRune(line, f.Hardblank) {
					t.Errorf("Render(%q, %q) row %d leaked hardblank %q: %q", phrase, fontName, i, f.Hardblank, line)
				}
				if strings.TrimSpace(line) != "" {
					nonBlankRows++
				}
			}
			if nonBlankRows < 3 {
				t.Errorf("Render(%q, %q) only had %d non-blank rows", phrase, fontName, nonBlankRows)
			}

			t.Logf("\n=== %s: %q (width=%d, height=%d) ===\n%s",
				fontName, phrase, firstWidth, len(lines), strings.Join(lines, "\n"))
		}
	}
}

func TestStandardExactSmushingParity(t *testing.T) {
	// Verify exact FIGlet 2.2.5 controlled smushing on "BBS" in standard.flf
	// (opposite pairs ')' + '|' smush via hierarchy/equal rules cleanly).
	lines, err := Render("BBS", "standard")
	if err != nil {
		t.Fatalf("Render error: %v", err)
	}
	want := []string{
		` ____  ____ ____  `,
		`| __ )| __ ) ___| `,
		`|  _ \|  _ \___ \ `,
		`| |_) | |_) |__) |`,
		`|____/|____/____/ `,
		`                  `,
	}
	if len(lines) != len(want) {
		t.Fatalf("got %d lines, want %d", len(lines), len(want))
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("line %d:\n got: %q\nwant: %q", i, lines[i], want[i])
		}
	}
}

func TestRenderDefaultFontAndErrors(t *testing.T) {
	defLines, err := Render("OK", "")
	if err != nil {
		t.Fatalf("Render with empty font failed: %v", err)
	}
	stdLines, err := Render("OK", "standard")
	if err != nil {
		t.Fatalf("Render standard failed: %v", err)
	}
	if strings.Join(defLines, "\n") != strings.Join(stdLines, "\n") {
		t.Error("empty font name did not match standard font output")
	}

	_, err = Render("OK", "no-such-font")
	if !errors.Is(err, ErrUnknownFont) {
		t.Errorf("unknown font err = %v, want ErrUnknownFont", err)
	}
}

func TestRenderEmptyMultilineAndControlChars(t *testing.T) {
	f, _ := Lookup("small")

	empty := f.Render("")
	if len(empty) != f.Height {
		t.Fatalf("Render(\"\") len = %d, want %d", len(empty), f.Height)
	}
	for i, line := range empty {
		if line != "" {
			t.Errorf("Render(\"\") row %d = %q, want empty", i, line)
		}
	}

	multi := f.Render("BBS\r\nONLINE")
	if len(multi) != 2*f.Height {
		t.Fatalf("multiline len = %d, want %d", len(multi), 2*f.Height)
	}

	// Tabs act like spaces; C0 controls are ignored cleanly.
	a := f.Render("A\tB")
	b := f.Render("A B")
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Error("tab did not render equivalently to space")
	}
	c := f.Render("A\x00\x07B")
	d := f.Render("AB")
	if strings.Join(c, "\n") != strings.Join(d, "\n") {
		t.Error("control bytes were not stripped cleanly")
	}
}

func TestHardblankPreservesSpaceAndAllowsLiteralDollar(t *testing.T) {
	// Word space must widen output compared to concatenated words.
	joined, err := Render("BBSONLINE", "standard")
	if err != nil {
		t.Fatal(err)
	}
	spaced, err := Render("BBS ONLINE", "standard")
	if err != nil {
		t.Fatal(err)
	}
	if utf8.RuneCountInString(spaced[0]) <= utf8.RuneCountInString(joined[0]) {
		t.Errorf("spaced width %d should exceed joined width %d",
			utf8.RuneCountInString(spaced[0]), utf8.RuneCountInString(joined[0]))
	}

	// Literal '$' character input must still render a non-empty glyph without hardblank leaks.
	dollar, err := Render("$100", "standard")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(strings.Join(dollar, "")) == "" {
		t.Error("Render(\"$100\") produced blank output")
	}
	// Note: the '$' glyph itself in standard.flf is drawn with '_', '/', '|', '\', not '$'.
	for i, row := range dollar {
		if strings.ContainsRune(row, '$') {
			t.Errorf("row %d leaked hardblank '$': %q", i, row)
		}
	}
}

func TestUnicodeAndUnsupportedRuneFallback(t *testing.T) {
	// Code-tagged / German UTF-8 glyphs present in standard.flf.
	f, _ := Lookup("standard")
	if !f.HasGlyph('Ä') || !f.HasGlyph('ß') {
		t.Error("standard.flf should define German glyphs Ä and ß")
	}
	de := f.Render("ÜBER")
	if len(de) != f.Height || utf8.RuneCountInString(de[0]) == 0 {
		t.Fatalf("failed to render German UTF-8 text: %v", de)
	}

	// Smart quotes and em-dash normalize to ASCII equivalents.
	smart := f.Render("“BBS”—‘96’")
	ascii := f.Render(`"BBS"-'96'`)
	if strings.Join(smart, "\n") != strings.Join(ascii, "\n") {
		t.Errorf("typographic punctuation did not normalize to ASCII:\ngot:\n%s\nwant:\n%s",
			strings.Join(smart, "\n"), strings.Join(ascii, "\n"))
	}

	// Unsupported runes (emoji / CJK) fall back gracefully to '?'.
	unsupported := f.Render("BBS 🚀")
	question := f.Render("BBS ?")
	if strings.Join(unsupported, "\n") != strings.Join(question, "\n") {
		t.Errorf("unsupported rune did not fall back to '?':\ngot:\n%s\nwant:\n%s",
			strings.Join(unsupported, "\n"), strings.Join(question, "\n"))
	}
}

func TestParseCustomUTF8FontAndErrors(t *testing.T) {
	// Build a minimal valid 2-row UTF-8 block-drawing .flf font (102 required chars).
	var sb strings.Builder
	sb.WriteString("flf2a$ 2 2 6 0 1 0 64\n")
	sb.WriteString("Minimal UTF-8 test font\n")
	for code := 32; code <= 126; code++ {
		switch code {
		case ' ':
			sb.WriteString(" $ @\n $ @@\n")
		case 'A':
			sb.WriteString(" █▀█ @\n █▀█ @@\n")
		case 'B':
			sb.WriteString(" █▀▄ @\n █▄▀ @@\n")
		default:
			sb.WriteString(" ? @\n ? @@\n")
		}
	}
	for i := 0; i < 7; i++ {
		sb.WriteString(" ? @\n ? @@\n")
	}
	// Add a code-tagged Unicode character (0x2605 ★).
	sb.WriteString("0x2605 BLACK STAR\n")
	sb.WriteString(" ★ @\n ★ @@\n")

	f, err := ParseBytes("mini-utf8", []byte(sb.String()))
	if err != nil {
		t.Fatalf("ParseBytes failed: %v", err)
	}
	lines := f.Render("AB★")
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2", len(lines))
	}
	if !strings.Contains(lines[0], "█▀█") || !strings.Contains(lines[0], "★") {
		t.Errorf("UTF-8 custom font render unexpected: %q", lines)
	}
	if utf8.RuneCountInString(lines[0]) != utf8.RuneCountInString(lines[1]) {
		t.Errorf("UTF-8 row widths differ: %d vs %d",
			utf8.RuneCountInString(lines[0]), utf8.RuneCountInString(lines[1]))
	}

	// Invalid fonts return ErrInvalidFont.
	for _, bad := range []string{"", "notfiglet 2 2 6 0 0\n", "flf2a$ 0 1 6 0 0\n", "flf2a$ 2 2 6 0 0\nshort"} {
		if _, err := ParseBytes("bad", []byte(bad)); !errors.Is(err, ErrInvalidFont) {
			t.Errorf("ParseBytes(%q) err = %v, want ErrInvalidFont", bad, err)
		}
	}
}

func TestSmushingRulesDirectly(t *testing.T) {
	base := &Font{
		Hardblank:  '$',
		FullLayout: smSmush | smEqual | smLowline | smHierarchy | smPair | smBigX | smHardblank,
	}

	cases := []struct {
		l, r rune
		want rune
	}{
		{' ', 'X', 'X'},
		{'X', ' ', 'X'},
		{'$', '$', '$'},  // rule 6: hardblank
		{'$', '|', 0},    // hardblank + visible never smushes in controlled mode
		{'#', '#', '#'},  // rule 1: equal
		{'_', '/', '/'},  // rule 2: lowline
		{'|', '_', '|'},  // rule 2: lowline symmetric
		{'|', '/', '/'},  // rule 3: hierarchy | < /
		{'/', '[', '['},  // rule 3: hierarchy / < [
		{'[', '{', '{'},  // rule 3: hierarchy [ < {
		{'{', '(', '('},  // rule 3: hierarchy { < (
		{'(', '<', '<'},  // rule 3: hierarchy ( < <
		{'[', ']', '|'},  // rule 4: opposite pair
		{')', '(', '|'},  // rule 4: opposite pair
		{'/', '\\', '|'}, // rule 5: big X
		{'\\', '/', 'Y'}, // rule 5: big X
		{'>', '<', 'X'},  // rule 5: big X
		{'<', '>', 0},    // rule 5: <> must NOT smush
	}

	for _, tc := range cases {
		got := base.smushChars(tc.l, tc.r, 4, 4)
		if got != tc.want {
			t.Errorf("smushChars(%q, %q) = %q, want %q", tc.l, tc.r, got, tc.want)
		}
	}

	// Width < 2 forbids overlapping non-spaces.
	if got := base.smushChars('#', '#', 1, 4); got != 0 {
		t.Errorf("smushChars with prevWidth=1 returned %q, want 0", got)
	}

	// Universal smushing (smSmush with no rule bits 0..5).
	univ := &Font{Hardblank: '$', FullLayout: smSmush}
	if got := univ.smushChars('A', 'B', 3, 3); got != 'B' {
		t.Errorf("universal smushChars('A', 'B') = %q, want 'B'", got)
	}
	if got := univ.smushChars('A', '$', 3, 3); got != 'A' {
		t.Errorf("universal smushChars('A', '$') = %q, want 'A'", got)
	}
}

func TestOldLayoutFallbackAndFullWidth(t *testing.T) {
	// Header with only 6 parameters (no print_direction or full_layout).
	makeFont := func(oldLayout int) *Font {
		var sb strings.Builder
		sb.WriteString("flf2a$ 2 2 6 ")
		switch oldLayout {
		case -1:
			sb.WriteString("-1 0\n")
		case 0:
			sb.WriteString("0 0\n")
		default:
			sb.WriteString("15 0\n")
		}
		for code := 32; code <= 126; code++ {
			switch code {
			case ' ':
				sb.WriteString(" $ @\n $ @@\n")
			case 'A':
				sb.WriteString(" /\\ @\n /--\\ @@\n")
			default:
				sb.WriteString(" ? @\n ? @@\n")
			}
		}
		for i := 0; i < 7; i++ {
			sb.WriteString(" ? @\n ? @@\n")
		}
		f, err := ParseBytes("test-old", []byte(sb.String()))
		if err != nil {
			t.Fatalf("ParseBytes(oldLayout=%d) error: %v", oldLayout, err)
		}
		return f
	}

	fw := makeFont(-1)
	if fw.FullLayout != 0 {
		t.Errorf("oldLayout=-1 -> FullLayout=%d, want 0", fw.FullLayout)
	}
	kern := makeFont(0)
	if kern.FullLayout != smKern {
		t.Errorf("oldLayout=0 -> FullLayout=%d, want %d", kern.FullLayout, smKern)
	}
	smush := makeFont(15)
	if smush.FullLayout != (15 | smSmush) {
		t.Errorf("oldLayout=15 -> FullLayout=%d, want %d", smush.FullLayout, 15|smSmush)
	}

	// Full-width must be wider than kerned output on "AA".
	fwLines := fw.Render("AA")
	kernLines := kern.Render("AA")
	if utf8.RuneCountInString(fwLines[0]) <= utf8.RuneCountInString(kernLines[0]) {
		t.Errorf("full-width %d should exceed kerned width %d",
			utf8.RuneCountInString(fwLines[0]), utf8.RuneCountInString(kernLines[0]))
	}
}

func TestConcurrentRenderRaceSafety(t *testing.T) {
	var wg sync.WaitGroup
	fonts := List()
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				fn := fonts[(id+j)%len(fonts)]
				lines, err := Render("ANSI ENGINE", fn)
				if err != nil || len(lines) == 0 {
					t.Errorf("concurrent Render(%q) failed: %v", fn, err)
				}
			}
		}(i)
	}
	wg.Wait()
}
