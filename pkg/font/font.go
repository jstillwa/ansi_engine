// Package font provides embedded authentic PC VGA and Amiga Topaz raw bitmap
// fonts for pixel-accurate ANSI/ASCII art rendering with zero external dependencies.
package font

import (
	_ "embed"
	"strings"
)

// Canonical bundled font names.
const (
	NameVGA8x16   = "vga8x16"
	NameVGA8x8    = "vga8x8"
	NameTopaz8x16 = "topaz8x16"
)

//go:embed data/vga8x16.bin
var vga8x16Data []byte

//go:embed data/vga8x8.bin
var vga8x8Data []byte

//go:embed data/topaz8x16.bin
var topaz8x16Data []byte

// Font represents a fixed-width 256-glyph raw 1-bit bitmap font.
//
// Each glyph occupies Height consecutive bytes in Data starting at
// int(glyph)*Height. Within each row byte, bit 7 (0x80) is the leftmost pixel
// (x=0) and bit 0 (0x01) is the rightmost native pixel (x=7).
//
// Callers must treat Data as immutable.
type Font struct {
	Name   string
	Width  int
	Height int
	Amiga  bool
	Data   []byte
}

var (
	vga8x16Font = &Font{
		Name:   NameVGA8x16,
		Width:  8,
		Height: 16,
		Amiga:  false,
		Data:   vga8x16Data,
	}

	vga8x8Font = &Font{
		Name:   NameVGA8x8,
		Width:  8,
		Height: 8,
		Amiga:  false,
		Data:   vga8x8Data,
	}

	topaz8x16Font = &Font{
		Name:   NameTopaz8x16,
		Width:  8,
		Height: 16,
		Amiga:  true,
		Data:   topaz8x16Data,
	}

	canonicalOrder = []string{
		NameVGA8x16,
		NameVGA8x8,
		NameTopaz8x16,
	}

	// aliasMap holds normalized lookup keys for exact CLI and SAUCE font names.
	aliasMap = map[string]*Font{
		// Canonical & CLI names
		"vga8x16":    vga8x16Font,
		"vga":        vga8x16Font,
		"80x25":      vga8x16Font,
		"pc80x25":    vga8x16Font,
		"cp437":      vga8x16Font,
		"dos":        vga8x16Font,
		"ega8x14":    vga8x16Font,
		"ega":        vga8x16Font,
		"vga8x8":     vga8x8Font,
		"vga50":      vga8x8Font,
		"80x50":      vga8x8Font,
		"pc80x50":    vga8x8Font,
		"ega43":      vga8x8Font,
		"topaz8x16":  topaz8x16Font,
		"topaz":      topaz8x16Font,
		"topaz2+":    topaz8x16Font,
		"topaz2":     topaz8x16Font,
		"topaz1+":    topaz8x16Font,
		"topaz1":     topaz8x16Font,
		"topaz1200":  topaz8x16Font,
		"topaz1200+": topaz8x16Font,
		"topaz500":   topaz8x16Font,
		"topaz500+":  topaz8x16Font,
		"amigatopaz": topaz8x16Font,
		"amiga":      topaz8x16Font,

		// SAUCE 00.5 standardized TInfoS font names (normalized)
		"ibmvga":            vga8x16Font,
		"ibmvga437":         vga8x16Font,
		"ibmvga25g":         vga8x16Font,
		"ibmega":            vga8x16Font,
		"ibmega437":         vga8x16Font,
		"ibmvga50":          vga8x8Font,
		"ibmvga50437":       vga8x8Font,
		"ibmega43":          vga8x8Font,
		"ibmega43437":       vga8x8Font,
		"amigatopaz2+":      topaz8x16Font,
		"amigatopaz2":       topaz8x16Font,
		"amigatopaz1+":      topaz8x16Font,
		"amigatopaz1":       topaz8x16Font,
		"amigap0tnoodle":    topaz8x16Font,
		"amigapotnoodle":    topaz8x16Font,
		"amigamicroknight":  topaz8x16Font,
		"amigamicroknight+": topaz8x16Font,
		"amigamosoul":       topaz8x16Font,
	}
)

// Default returns the default IBM VGA 8x16 CP437 font.
func Default() *Font {
	return vga8x16Font
}

// List returns the canonical names of all bundled bitmap fonts.
func List() []string {
	out := make([]string, len(canonicalOrder))
	copy(out, canonicalOrder)
	return out
}

// Lookup finds a bundled font by canonical CLI name or known SAUCE TInfoS
// alias (case-insensitive). Returns (nil, false) for empty, "auto", or
// unrecognized font names.
func Lookup(name string) (*Font, bool) {
	norm := normalizeKey(name)
	if norm == "" || norm == "auto" {
		return nil, false
	}
	if f, ok := aliasMap[norm]; ok {
		return f, true
	}
	return lookupByPrefix(norm)
}

// Resolve maps a CLI font name (including "auto" or "") or SAUCE TInfoS font
// name to the best bundled Font, always defaulting to vga8x16.
func Resolve(nameOrSAUCEFont string) *Font {
	norm := normalizeKey(nameOrSAUCEFont)
	if norm == "" || norm == "auto" {
		return vga8x16Font
	}
	if f, ok := aliasMap[norm]; ok {
		return f
	}
	if f, ok := lookupByPrefix(norm); ok {
		return f
	}
	return vga8x16Font
}

func lookupByPrefix(norm string) (*Font, bool) {
	switch {
	case strings.HasPrefix(norm, "ibmvga50"), strings.HasPrefix(norm, "ibmega43"):
		return vga8x8Font, true
	case strings.HasPrefix(norm, "ibmvga"), strings.HasPrefix(norm, "ibmega"):
		return vga8x16Font, true
	case strings.HasPrefix(norm, "amiga"):
		return topaz8x16Font, true
	default:
		return falseFont()
	}
}

func falseFont() (*Font, bool) {
	return nil, false
}

// normalizeKey strips NUL padding (from fixed-width SAUCE TInfoS fields),
// lowercases ASCII letters, and strips spaces, hyphens, and underscores.
func normalizeKey(s string) string {
	s = strings.TrimRight(s, "\x00")
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ' || c == '-' || c == '_' || c == '\t' || c == '\x00':
			continue
		case c >= 'A' && c <= 'Z':
			b.WriteByte(c + ('a' - 'A'))
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// CellWidth returns the rendered horizontal cell width in pixels: 9 when
// ninePx is enabled on a non-Amiga PC font, otherwise f.Width (8).
func (f *Font) CellWidth(ninePx bool) int {
	if f == nil {
		return 8
	}
	if ninePx && !f.Amiga {
		return 9
	}
	return f.Width
}

// RowByte returns the raw 8-pixel scanline byte for glyph at vertical offset y,
// or 0 if out of range.
func (f *Font) RowByte(glyph byte, y int) byte {
	if f == nil || y < 0 || y >= f.Height {
		return 0
	}
	idx := int(glyph)*f.Height + y
	if idx >= len(f.Data) {
		return 0
	}
	return f.Data[idx]
}

// Pixel reports whether pixel (x, y) of glyph is foreground (on).
//
// For x in [0, 7], bit (7-x) of the glyph scanline byte is tested.
// For x == 8 (9th column), exact IBM VGA Line Graphics Enable (LGE) hardware
// behavior is applied: column 7 (bit 0) is duplicated ONLY when ninePx is true,
// !f.Amiga, and (glyph & 0xE0) == 0xC0 (glyph codes 0xC0-0xDF). All other
// glyphs and out-of-bounds coordinates return false.
func (f *Font) Pixel(glyph byte, x, y int, ninePx bool) bool {
	if f == nil || x < 0 || y < 0 || y >= f.Height {
		return false
	}
	idx := int(glyph)*f.Height + y
	if idx >= len(f.Data) {
		return false
	}
	rowByte := f.Data[idx]
	if x < 8 {
		return (rowByte & (0x80 >> uint(x))) != 0
	}
	if x == 8 {
		if ninePx && !f.Amiga && (glyph&0xE0) == 0xC0 {
			return (rowByte & 1) != 0
		}
		return false
	}
	return false
}
