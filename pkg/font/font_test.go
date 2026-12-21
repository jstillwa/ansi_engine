package font

import (
	"sync"
	"testing"
)

func TestBundledFontSizesAndMetadata(t *testing.T) {
	tests := []struct {
		name      string
		wantW     int
		wantH     int
		wantBytes int
		wantAmiga bool
	}{
		{NameVGA8x16, 8, 16, 4096, false},
		{NameVGA8x8, 8, 8, 2048, false},
		{NameTopaz8x16, 8, 16, 4096, true},
	}

	for _, tc := range tests {
		f, ok := Lookup(tc.name)
		if !ok || f == nil {
			t.Fatalf("Lookup(%q) failed", tc.name)
		}
		if f.Name != tc.name {
			t.Errorf("Font.Name = %q, want %q", f.Name, tc.name)
		}
		if f.Width != tc.wantW || f.Height != tc.wantH {
			t.Errorf("%s dimensions = %dx%d, want %dx%d", tc.name, f.Width, f.Height, tc.wantW, tc.wantH)
		}
		if len(f.Data) != tc.wantBytes {
			t.Errorf("%s len(Data) = %d, want %d", tc.name, len(f.Data), tc.wantBytes)
		}
		if f.Amiga != tc.wantAmiga {
			t.Errorf("%s Amiga = %v, want %v", tc.name, f.Amiga, tc.wantAmiga)
		}
	}
}

func TestListReturnsFreshSlice(t *testing.T) {
	list1 := List()
	want := []string{NameVGA8x16, NameVGA8x8, NameTopaz8x16}
	if len(list1) != len(want) {
		t.Fatalf("List() len = %d, want %d (%v)", len(list1), len(want), list1)
	}
	for i := range want {
		if list1[i] != want[i] {
			t.Errorf("List()[%d] = %q, want %q", i, list1[i], want[i])
		}
	}

	// Mutating returned slice must not affect subsequent calls.
	list1[0] = "mutated"
	list2 := List()
	if list2[0] != NameVGA8x16 {
		t.Fatalf("List() was mutated through returned slice: got %q", list2[0])
	}
}

func TestCellWidth(t *testing.T) {
	vga16 := Resolve("vga8x16")
	vga8 := Resolve("vga8x8")
	topaz := Resolve("topaz")

	if got := vga16.CellWidth(false); got != 8 {
		t.Errorf("vga8x16.CellWidth(false) = %d, want 8", got)
	}
	if got := vga16.CellWidth(true); got != 9 {
		t.Errorf("vga8x16.CellWidth(true) = %d, want 9", got)
	}
	if got := vga8.CellWidth(false); got != 8 {
		t.Errorf("vga8x8.CellWidth(false) = %d, want 8", got)
	}
	if got := vga8.CellWidth(true); got != 9 {
		t.Errorf("vga8x8.CellWidth(true) = %d, want 9", got)
	}
	if got := topaz.CellWidth(false); got != 8 {
		t.Errorf("topaz.CellWidth(false) = %d, want 8", got)
	}
	if got := topaz.CellWidth(true); got != 8 {
		t.Errorf("topaz.CellWidth(true) = %d, want 8 (Amiga fonts never use 9px LGE)", got)
	}
}

func TestKnownGlyphBitmaps(t *testing.T) {
	vga16 := Resolve(NameVGA8x16)
	vga8 := Resolve(NameVGA8x8)
	topaz := Resolve(NameTopaz8x16)

	// 1. Space (0x20) must be completely empty across all bundled fonts.
	for _, f := range []*Font{vga16, vga8, topaz} {
		for y := 0; y < f.Height; y++ {
			if rb := f.RowByte(0x20, y); rb != 0 {
				t.Errorf("%s space 0x20 row %d = 0x%02x, want 0x00", f.Name, y, rb)
			}
			for x := 0; x < 9; x++ {
				if f.Pixel(0x20, x, y, true) {
					t.Errorf("%s space 0x20 pixel (%d,%d) = true, want false", f.Name, x, y)
				}
			}
		}
	}

	// 2. Full block (0xDB) must be all 0xFF in both IBM VGA fonts and duplicate into 9th col.
	for _, f := range []*Font{vga16, vga8} {
		for y := 0; y < f.Height; y++ {
			if rb := f.RowByte(0xDB, y); rb != 0xFF {
				t.Errorf("%s full block 0xDB row %d = 0x%02x, want 0xFF", f.Name, y, rb)
			}
			for x := 0; x < 8; x++ {
				if !f.Pixel(0xDB, x, y, false) {
					t.Errorf("%s full block 0xDB (%d,%d) ninePx=false = false, want true", f.Name, x, y)
				}
			}
			if f.Pixel(0xDB, 8, y, false) {
				t.Errorf("%s full block 0xDB (8,%d) ninePx=false = true, want false", f.Name, y)
			}
			if !f.Pixel(0xDB, 8, y, true) {
				t.Errorf("%s full block 0xDB (8,%d) ninePx=true = false, want true", f.Name, y)
			}
		}
	}

	// 3. Horizontal box line (0xC4) duplicates into 9th col ONLY when ninePx=true.
	checkHBox := func(f *Font, barRow int) {
		for y := 0; y < f.Height; y++ {
			want := byte(0x00)
			if y == barRow {
				want = 0xFF
			}
			if rb := f.RowByte(0xC4, y); rb != want {
				t.Errorf("%s hbox 0xC4 row %d = 0x%02x, want 0x%02x", f.Name, y, rb, want)
			}
			if got := f.Pixel(0xC4, 8, y, true); got != (y == barRow) {
				t.Errorf("%s hbox 0xC4 (8,%d) ninePx=true = %v, want %v", f.Name, y, got, y == barRow)
			}
			if got := f.Pixel(0xC4, 8, y, false); got {
				t.Errorf("%s hbox 0xC4 (8,%d) ninePx=false = true, want false", f.Name, y)
			}
		}
	}
	checkHBox(vga16, 7)
	checkHBox(vga8, 4)

	// 4. Medium shade (0xB1) has alternating 0x55/0xAA rows and MUST NOT duplicate into 9th col.
	for _, f := range []*Font{vga16, vga8} {
		bit0OnRows := 0
		for y := 0; y < f.Height; y++ {
			rb := f.RowByte(0xB1, y)
			if rb != 0x55 && rb != 0xAA {
				t.Errorf("%s shade 0xB1 row %d = 0x%02x, want 0x55 or 0xAA", f.Name, y, rb)
			}
			if rb&1 != 0 {
				bit0OnRows++
			}
			if f.Pixel(0xB1, 8, y, true) {
				t.Errorf("%s shade 0xB1 (8,%d) ninePx=true = true, want false (outside 0xC0..0xDF)", f.Name, y)
			}
		}
		if bit0OnRows == 0 {
			t.Errorf("%s shade 0xB1 unexpectedly had no rows with bit 0 set", f.Name)
		}
	}

	// 5. Exact IBM VGA LGE boundary test across all 256 glyphs.
	for code := 0; code < 256; code++ {
		g := byte(code)
		inLGE := (g & 0xE0) == 0xC0
		for y := 0; y < vga16.Height; y++ {
			rb := vga16.RowByte(g, y)
			want9 := inLGE && (rb&1 != 0)
			if got := vga16.Pixel(g, 8, y, true); got != want9 {
				t.Errorf("vga8x16 LGE glyph 0x%02X (8,%d) = %v, want %v (rowByte=0x%02X)", g, y, got, want9, rb)
			}
			// Amiga Topaz must never duplicate into 9th column.
			if got := topaz.Pixel(g, 8, y, true); got {
				t.Errorf("topaz8x16 glyph 0x%02X (8,%d) = true, want false", g, y)
			}
		}
	}

	// 6. 'A' (0x41) is non-empty and matches legible known bitmap structure across all fonts.
	for _, f := range []*Font{vga16, vga8, topaz} {
		onPixels := 0
		hasCrossbar := false
		for y := 0; y < f.Height; y++ {
			rowOn := 0
			for x := 0; x < 8; x++ {
				if f.Pixel('A', x, y, false) {
					onPixels++
					rowOn++
				}
			}
			if rowOn >= 6 {
				hasCrossbar = true
			}
		}
		if onPixels < 20 {
			t.Errorf("%s 'A' has only %d on pixels; expected legible glyph", f.Name, onPixels)
		}
		if !hasCrossbar {
			t.Errorf("%s 'A' missing horizontal crossbar row", f.Name)
		}
	}
	// Verify exact VGA 8x16 'A' crossbar row (y=7 -> 0xFE = "#######.").
	if got := vga16.RowByte('A', 7); got != 0xFE {
		t.Errorf("vga8x16 'A' row 7 = 0x%02x, want 0xFE", got)
	}
}

func TestPixelOutOfBoundsAndNilSafe(t *testing.T) {
	f := Default()
	coords := [][2]int{
		{-1, 0}, {0, -1}, {9, 0}, {10, 5}, {0, 16}, {7, 100},
	}
	for _, c := range coords {
		if f.Pixel(0xDB, c[0], c[1], true) {
			t.Errorf("Pixel(0xDB, %d, %d, true) = true, want false", c[0], c[1])
		}
	}

	var nilFont *Font
	if nilFont.Pixel('A', 0, 0, true) {
		t.Error("nil Font.Pixel returned true")
	}
	if nilFont.CellWidth(true) != 8 {
		t.Errorf("nil Font.CellWidth = %d, want 8", nilFont.CellWidth(true))
	}
}

func TestLookupAndResolveSAUCEAndCLINames(t *testing.T) {
	resolveCases := []struct {
		input string
		want  string
	}{
		// Default & auto
		{"", NameVGA8x16},
		{"auto", NameVGA8x16},
		{"AUTO", NameVGA8x16},
		{"unknown-font-xyz", NameVGA8x16},

		// CLI names
		{"vga8x16", NameVGA8x16},
		{"VGA8X16", NameVGA8x16},
		{"vga8x8", NameVGA8x8},
		{"vga50", NameVGA8x8},
		{"topaz", NameTopaz8x16},
		{"topaz8x16", NameTopaz8x16},
		{"amiga-topaz", NameTopaz8x16},
		{"ega8x14", NameVGA8x16},

		// SAUCE TInfoS names (including NUL padding and codepage suffixes)
		{"IBM VGA", NameVGA8x16},
		{"IBM VGA 437", NameVGA8x16},
		{"IBM VGA 850", NameVGA8x16},
		{"IBM VGA\x00\x00\x00", NameVGA8x16},
		{"IBM VGA25G", NameVGA8x16},
		{"IBM VGA50", NameVGA8x8},
		{"IBM VGA50 437", NameVGA8x8},
		{"IBM EGA", NameVGA8x16},
		{"IBM EGA43", NameVGA8x8},
		{"Amiga Topaz 2+", NameTopaz8x16},
		{"Amiga Topaz 2", NameTopaz8x16},
		{"Amiga Topaz 1+", NameTopaz8x16},
		{"Amiga Topaz 1", NameTopaz8x16},
		{"Amiga P0T-NOoDLE", NameTopaz8x16},
		{"Amiga MicroKnight+", NameTopaz8x16},
		{"Amiga mOsOul", NameTopaz8x16},
	}

	for _, tc := range resolveCases {
		got := Resolve(tc.input)
		if got == nil {
			t.Fatalf("Resolve(%q) returned nil", tc.input)
		}
		if got.Name != tc.want {
			t.Errorf("Resolve(%q).Name = %q, want %q", tc.input, got.Name, tc.want)
		}
	}

	// Lookup should distinguish known fonts from empty/auto/unknown.
	if f, ok := Lookup(""); ok || f != nil {
		t.Errorf("Lookup(\"\") = (%v, %v), want (nil, false)", f, ok)
	}
	if f, ok := Lookup("auto"); ok || f != nil {
		t.Errorf("Lookup(\"auto\") = (%v, %v), want (nil, false)", f, ok)
	}
	if f, ok := Lookup("comic-sans"); ok || f != nil {
		t.Errorf("Lookup(\"comic-sans\") = (%v, %v), want (nil, false)", f, ok)
	}
	if f, ok := Lookup("Amiga Topaz 2+"); !ok || f.Name != NameTopaz8x16 {
		t.Errorf("Lookup(\"Amiga Topaz 2+\") = (%v, %v), want topaz8x16", f, ok)
	}
}

func TestConcurrentReadRaceSafety(t *testing.T) {
	var wg sync.WaitGroup
	names := []string{"vga8x16", "IBM VGA50", "Amiga Topaz 2+", "auto", "unknown"}
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				f := Resolve(names[(id+j)%len(names)])
				_ = f.CellWidth(j%2 == 0)
				_ = f.Pixel(byte(j), j%9, j%f.Height, j%2 == 0)
				_ = List()
			}
		}(i)
	}
	wg.Wait()
}
