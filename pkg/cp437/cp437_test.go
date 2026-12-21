package cp437

import (
	"bytes"
	"testing"
)

func TestTableCompletenessAndUniqueness(t *testing.T) {
	if Table[0x00] != ' ' {
		t.Fatalf("Table[0x00] = %U, want U+0020", Table[0x00])
	}

	seen := make(map[rune]byte, 255)
	for i := 1; i < 256; i++ {
		r := Table[i]
		if r == 0 {
			t.Fatalf("Table[0x%02X] is zero", i)
		}
		if prev, dup := seen[r]; dup {
			t.Fatalf("duplicate rune %U at 0x%02X and 0x%02X", r, prev, i)
		}
		seen[r] = byte(i)
	}

	// Verify printable ASCII 0x20..0x7E is 1:1.
	for i := 0x20; i <= 0x7E; i++ {
		if Table[i] != rune(i) {
			t.Fatalf("Table[0x%02X] = %U, want %U", i, Table[i], rune(i))
		}
	}
}

func TestKeyCP437Glyphs(t *testing.T) {
	cases := []struct {
		b    byte
		want rune
	}{
		{0x00, ' '},
		{0x01, '☺'},
		{0x02, '☻'},
		{0x03, '♥'},
		{0x04, '♦'},
		{0x05, '♣'},
		{0x06, '♠'},
		{0x07, '•'},
		{0x08, '◘'},
		{0x09, '○'},
		{0x0A, '◙'},
		{0x0B, '♂'},
		{0x0C, '♀'},
		{0x0D, '♪'},
		{0x0E, '♫'},
		{0x0F, '☼'},
		{0x10, '►'},
		{0x11, '◄'},
		{0x12, '↕'},
		{0x13, '‼'},
		{0x14, '¶'},
		{0x15, '§'},
		{0x16, '▬'},
		{0x17, '↨'},
		{0x18, '↑'},
		{0x19, '↓'},
		{0x1A, '→'},
		{0x1B, '←'},
		{0x1C, '∟'},
		{0x1D, '↔'},
		{0x1E, '▲'},
		{0x1F, '▼'},
		{0x7F, '⌂'},
		{0x80, 'Ç'},
		{0x9E, '₧'},
		{0x9F, 'ƒ'},
		{0xA9, '⌐'},
		{0xB0, '░'},
		{0xB1, '▒'},
		{0xB2, '▓'},
		{0xB3, '│'},
		{0xBA, '║'},
		{0xBB, '╗'},
		{0xBC, '╝'},
		{0xBF, '┐'},
		{0xC0, '└'},
		{0xC4, '─'},
		{0xC8, '╚'},
		{0xC9, '╔'},
		{0xCD, '═'},
		{0xCE, '╬'},
		{0xD9, '┘'},
		{0xDA, '┌'},
		{0xDB, '█'},
		{0xDC, '▄'},
		{0xDD, '▌'},
		{0xDE, '▐'},
		{0xDF, '▀'},
		{0xE0, 'α'},
		{0xE1, 'ß'},
		{0xE6, 'µ'},
		{0xEA, 'Ω'},
		{0xEC, '∞'},
		{0xF0, '≡'},
		{0xF8, '°'},
		{0xF9, '∙'},
		{0xFA, '·'},
		{0xFB, '√'},
		{0xFC, 'ⁿ'},
		{0xFD, '²'},
		{0xFE, '■'},
		{0xFF, '\u00A0'},
	}

	for _, tc := range cases {
		if got := ToRune(tc.b); got != tc.want {
			t.Errorf("ToRune(0x%02X) = %U (%q), want %U (%q)", tc.b, got, got, tc.want, tc.want)
		}
		if tc.b != 0x00 {
			b, ok := RuneToCP437(tc.want)
			if !ok || b != tc.b {
				t.Errorf("RuneToCP437(%U) = (0x%02X, %v), want (0x%02X, true)", tc.want, b, ok, tc.b)
			}
		}
	}

	// Space must map to 0x20, not 0x00.
	if b, ok := RuneToCP437(' '); !ok || b != 0x20 {
		t.Fatalf("RuneToCP437(' ') = (0x%02X, %v), want (0x20, true)", b, ok)
	}
	// Unmappable runes return false.
	if _, ok := RuneToCP437('🚀'); ok {
		t.Fatalf("RuneToCP437('🚀') should be false")
	}
}

func TestEncodeAndDecodeCP437(t *testing.T) {
	art := "╔═══╗\r\n║░▒▓║\r\n╚═══╝"
	encoded := EncodeCP437(art)
	want := []byte{
		0xC9, 0xCD, 0xCD, 0xCD, 0xBB, '\r', '\n',
		0xBA, 0xB0, 0xB1, 0xB2, 0xBA, '\r', '\n',
		0xC8, 0xCD, 0xCD, 0xCD, 0xBC,
	}
	if !bytes.Equal(encoded, want) {
		t.Fatalf("EncodeCP437 = %X, want %X", encoded, want)
	}

	// Fallbacks for unmappable runes
	fb := EncodeCP437("╭─“hi”─╮🚀")
	wantFB := []byte{0xDA, 0xC4, '"', 'h', 'i', '"', 0xC4, 0xBF, '?'}
	if !bytes.Equal(fb, wantFB) {
		t.Fatalf("EncodeCP437 fallback = %X, want %X", fb, wantFB)
	}

	// Decode raw visual CP437 bytes (e.g. SAUCE metadata)
	raw := []byte{0x01, ' ', 0xDB, 0xB2, 0x00, 0x7F}
	if got := Decode(raw); got != "☺ █▓ ⌂" {
		t.Fatalf("Decode = %q, want %q", got, "☺ █▓ ⌂")
	}
}

func TestLatin1(t *testing.T) {
	if got := Latin1ToRune(0x00); got != ' ' {
		t.Fatalf("Latin1ToRune(0x00) = %U, want space", got)
	}
	if got := Latin1ToRune(0xE9); got != 'é' {
		t.Fatalf("Latin1ToRune(0xE9) = %U, want 'é'", got)
	}
	if got := Latin1ToRune(0xFF); got != 'ÿ' {
		t.Fatalf("Latin1ToRune(0xFF) = %U, want 'ÿ'", got)
	}
	if got := DecodeLatin1([]byte{'C', 'a', 'f', 0xE9, 0x00, 0xA9}); got != "Café ©" {
		t.Fatalf("DecodeLatin1 = %q, want %q", got, "Café ©")
	}
	if b, ok := RuneToLatin1('é'); !ok || b != 0xE9 {
		t.Fatalf("RuneToLatin1('é') = (0x%02X, %v), want (0xE9, true)", b, ok)
	}
	if _, ok := RuneToLatin1('█'); ok {
		t.Fatalf("RuneToLatin1('█') should be false")
	}
}

func TestDetectEncoding(t *testing.T) {
	tests := []struct {
		name     string
		payload  []byte
		fontName string
		want     Encoding
	}{
		{
			name:     "amiga sauce font triggers latin1",
			payload:  []byte("Amiga ASCII art \xE9"),
			fontName: "Amiga Topaz 2+",
			want:     Latin1,
		},
		{
			name:     "amiga font wins even over utf8-looking bytes",
			payload:  []byte("╔═╗"),
			fontName: "Amiga P0T-NOoDLE",
			want:     Latin1,
		},
		{
			name:     "cli topaz alias triggers latin1",
			payload:  []byte("plain ascii"),
			fontName: "topaz8x16",
			want:     Latin1,
		},
		{
			name:     "utf8 BOM detected even with pure ascii body",
			payload:  []byte{0xEF, 0xBB, 0xBF, 'H', 'i'},
			fontName: "",
			want:     UTF8,
		},
		{
			name:     "valid utf8 with high bytes detected as utf8",
			payload:  []byte("╔═══╗\n║BBS║\n╚═══╝"),
			fontName: "IBM VGA",
			want:     UTF8,
		},
		{
			name:     "raw cp437 box drawing invalid as utf8 -> cp437",
			payload:  []byte{0xC9, 0xCD, 0xCD, 0xBB, '\r', '\n', 0xBA, 0xDB, 0xB2, 0xBA},
			fontName: "IBM VGA",
			want:     CP437,
		},
		{
			name:     "pure ascii with low cp437 glyphs -> cp437",
			payload:  []byte{'H', 'i', ' ', 0x01, ' ', 0x10, ' ', 0x7F},
			fontName: "",
			want:     CP437,
		},
		{
			name:     "valid utf8 before 0x1A with invalid bytes after 0x1A -> utf8",
			payload:  append([]byte("╔═╗\x1A"), 0xFF, 0xFE, 0xCD),
			fontName: "",
			want:     UTF8,
		},
		{
			name:     "empty payload -> cp437",
			payload:  nil,
			fontName: "",
			want:     CP437,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := DetectEncoding(tc.payload, tc.fontName); got != tc.want {
				t.Errorf("DetectEncoding = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestParseEncoding(t *testing.T) {
	cases := map[string]Encoding{
		"":           Auto,
		"auto":       Auto,
		"CP437":      CP437,
		"ibm437":     CP437,
		"utf-8":      UTF8,
		"UTF8":       UTF8,
		"latin1":     Latin1,
		"ISO-8859-1": Latin1,
		"amiga":      Latin1,
	}
	for in, want := range cases {
		got, err := ParseEncoding(in)
		if err != nil {
			t.Errorf("ParseEncoding(%q) unexpected err: %v", in, err)
		}
		if got != want {
			t.Errorf("ParseEncoding(%q) = %v, want %v", in, got, want)
		}
	}
	if _, err := ParseEncoding("ebcdic"); err == nil {
		t.Errorf("ParseEncoding(\"ebcdic\") expected error")
	}
}
