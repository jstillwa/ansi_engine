// Package cp437 provides IBM Code Page 437 and ISO-8859-1 (Amiga Latin-1)
// byte-to-Unicode tables, reverse CP437 encoding, and encoding auto-detection
// for ANSI/ASCII/BBS art files.
package cp437

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Encoding identifies the character encoding used to decode an art payload.
type Encoding uint8

const (
	// Auto selects the encoding automatically using DetectEncoding.
	Auto Encoding = iota
	// CP437 is IBM PC OEM Code Page 437 (DOS / BBS standard).
	CP437
	// UTF8 is Unicode UTF-8.
	UTF8
	// Latin1 is ISO-8859-1 (Amiga Topaz / scene ASCII standard).
	Latin1
)

// String returns the canonical lowercase name of the encoding.
func (e Encoding) String() string {
	switch e {
	case Auto:
		return "auto"
	case CP437:
		return "cp437"
	case UTF8:
		return "utf-8"
	case Latin1:
		return "latin1"
	default:
		return fmt.Sprintf("Encoding(%d)", e)
	}
}

// ParseEncoding parses an encoding name (case-insensitive).
func ParseEncoding(s string) (Encoding, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "auto":
		return Auto, nil
	case "cp437", "437", "ibm437", "oem437", "dos":
		return CP437, nil
	case "utf8", "utf-8":
		return UTF8, nil
	case "latin1", "latin-1", "iso-8859-1", "iso8859-1", "iso88591", "amiga":
		return Latin1, nil
	default:
		return Auto, fmt.Errorf("cp437: unknown encoding %q", s)
	}
}

// Table maps every CP437 byte value (0x00–0xFF) to its IBM PC visual Unicode
// rune. Unlike standard C0-preserving codecs, 0x01–0x1F and 0x7F map to their
// authentic IBM PC ROM visual glyphs (☺☻♥♦♣♠•◘○...⌂), and 0x00 maps to space
// (U+0020) for safe text export.
var Table = [256]rune{
	// 0x00–0x0F
	0x0020, 0x263A, 0x263B, 0x2665, 0x2666, 0x2663, 0x2660, 0x2022,
	0x25D8, 0x25CB, 0x25D9, 0x2642, 0x2640, 0x266A, 0x266B, 0x263C,
	// 0x10–0x1F
	0x25BA, 0x25C4, 0x2195, 0x203C, 0x00B6, 0x00A7, 0x25AC, 0x21A8,
	0x2191, 0x2193, 0x2192, 0x2190, 0x221F, 0x2194, 0x25B2, 0x25BC,
	// 0x20–0x2F
	0x0020, 0x0021, 0x0022, 0x0023, 0x0024, 0x0025, 0x0026, 0x0027,
	0x0028, 0x0029, 0x002A, 0x002B, 0x002C, 0x002D, 0x002E, 0x002F,
	// 0x30–0x3F
	0x0030, 0x0031, 0x0032, 0x0033, 0x0034, 0x0035, 0x0036, 0x0037,
	0x0038, 0x0039, 0x003A, 0x003B, 0x003C, 0x003D, 0x003E, 0x003F,
	// 0x40–0x4F
	0x0040, 0x0041, 0x0042, 0x0043, 0x0044, 0x0045, 0x0046, 0x0047,
	0x0048, 0x0049, 0x004A, 0x004B, 0x004C, 0x004D, 0x004E, 0x004F,
	// 0x50–0x5F
	0x0050, 0x0051, 0x0052, 0x0053, 0x0054, 0x0055, 0x0056, 0x0057,
	0x0058, 0x0059, 0x005A, 0x005B, 0x005C, 0x005D, 0x005E, 0x005F,
	// 0x60–0x6F
	0x0060, 0x0061, 0x0062, 0x0063, 0x0064, 0x0065, 0x0066, 0x0067,
	0x0068, 0x0069, 0x006A, 0x006B, 0x006C, 0x006D, 0x006E, 0x006F,
	// 0x70–0x7F
	0x0070, 0x0071, 0x0072, 0x0073, 0x0074, 0x0075, 0x0076, 0x0077,
	0x0078, 0x0079, 0x007A, 0x007B, 0x007C, 0x007D, 0x007E, 0x2302,
	// 0x80–0x8F
	0x00C7, 0x00FC, 0x00E9, 0x00E2, 0x00E4, 0x00E0, 0x00E5, 0x00E7,
	0x00EA, 0x00EB, 0x00E8, 0x00EF, 0x00EE, 0x00EC, 0x00C4, 0x00C5,
	// 0x90–0x9F
	0x00C9, 0x00E6, 0x00C6, 0x00F4, 0x00F6, 0x00F2, 0x00FB, 0x00F9,
	0x00FF, 0x00D6, 0x00DC, 0x00A2, 0x00A3, 0x00A5, 0x20A7, 0x0192,
	// 0xA0–0xAF
	0x00E1, 0x00ED, 0x00F3, 0x00FA, 0x00F1, 0x00D1, 0x00AA, 0x00BA,
	0x00BF, 0x2310, 0x00AC, 0x00BD, 0x00BC, 0x00A1, 0x00AB, 0x00BB,
	// 0xB0–0xBF
	0x2591, 0x2592, 0x2593, 0x2502, 0x2524, 0x2561, 0x2562, 0x2556,
	0x2555, 0x2563, 0x2551, 0x2557, 0x255D, 0x255C, 0x255B, 0x2510,
	// 0xC0–0xCF
	0x2514, 0x2534, 0x252C, 0x251C, 0x2500, 0x253C, 0x255E, 0x255F,
	0x255A, 0x2554, 0x2569, 0x2566, 0x2560, 0x2550, 0x256C, 0x2567,
	// 0xD0–0xDF
	0x2568, 0x2564, 0x2565, 0x2559, 0x2558, 0x2552, 0x2553, 0x256B,
	0x256A, 0x2518, 0x250C, 0x2588, 0x2584, 0x258C, 0x2590, 0x2580,
	// 0xE0–0xEF
	0x03B1, 0x00DF, 0x0393, 0x03C0, 0x03A3, 0x03C3, 0x00B5, 0x03C4,
	0x03A6, 0x0398, 0x03A9, 0x03B4, 0x221E, 0x03C6, 0x03B5, 0x2229,
	// 0xF0–0xFF
	0x2261, 0x00B1, 0x2265, 0x2264, 0x2320, 0x2321, 0x00F7, 0x2248,
	0x00B0, 0x2219, 0x00B7, 0x221A, 0x207F, 0x00B2, 0x25A0, 0x00A0,
}

var reverseTable map[rune]byte

// fallbackTable provides visually close 1-byte CP437/ASCII approximations for
// common Unicode typography, box-drawing, and block characters outside CP437.
var fallbackTable = map[rune]byte{
	// Canonical Greek/math equivalents
	0x03BC: 0xE6, // μ -> µ
	0x2126: 0xEA, // Ω (Ohm) -> Ω
	0x03D5: 0xED, // ϕ -> φ
	0x03B2: 0xE1, // β -> ß (classic CP437 dual-use glyph)
	0x2205: 0xED, // ∅ -> φ
	0x2212: '-',  // minus sign -> -

	// Typography
	'‘': '\'', '’': '\'', '‚': '\'', '′': '\'',
	'“': '"', '”': '"', '„': '"', '″': '"',
	'–': '-', '—': '-', '―': '-', '‐': '-', '‑': '-',
	'…': '.',
	'×': 'x',
	'©': 'c', '®': 'r',

	// Rounded & heavy Unicode box drawing -> CP437 box drawing
	'╭': 0xDA,                                             // ┌
	'╮': 0xBF,                                             // ┐
	'╰': 0xC0,                                             // └
	'╯': 0xD9,                                             // ┘
	'━': 0xC4, '┄': 0xC4, '┅': 0xC4, '┈': 0xC4, '┉': 0xC4, // ─
	'┃': 0xB3, '┆': 0xB3, '┇': 0xB3, '┊': 0xB3, '┋': 0xB3, // │
	'┏': 0xDA, '┓': 0xBF, '┗': 0xC0, '┛': 0xD9,
	'┣': 0xC3, '┫': 0xB4, '┳': 0xC2, '┻': 0xC1, '╋': 0xC5,

	// Partial block elements -> closest CP437 block
	'▁': 0xDC, '▂': 0xDC, '▃': 0xDC, // ▄
	'▅': 0xDB, '▆': 0xDB, '▇': 0xDB, // █
	'▏': 0xDD, '▎': 0xDD, '▍': 0xDD, // ▌
	'▋': 0xDB, '▊': 0xDB, '▉': 0xDB, // █
	'▔': 0xDF, // ▀
	'▕': 0xDE, // ▐

	// Geometric / bullets / arrows
	'▪': 0xFE, '▫': 0xFE, '◾': 0xFE, '◽': 0xFE, // ■
	'●': 0x07, '◉': 0x07, // •
	'◯': 0x09, '◎': 0x09, // ○
	'▸': 0x10, '▶': 0x10, '▷': 0x10, // ►
	'◂': 0x11, '◀': 0x11, '◁': 0x11, // ◄
	'▴': 0x1E, '△': 0x1E, // ▲
	'▾': 0x1F, '▽': 0x1F, // ▼
	'★': '*', '☆': '*',
	'✓': 0xFB, '✔': 0xFB, // √
	'✗': 'x', '✘': 'x',
}

func init() {
	reverseTable = make(map[rune]byte, 255)
	// Start at 0x01 so space (U+0020) maps to 0x20 rather than 0x00.
	for i := 1; i < 256; i++ {
		reverseTable[Table[i]] = byte(i)
	}
}

// ToRune converts a single CP437 byte to its visual Unicode rune.
func ToRune(b byte) rune {
	return Table[b]
}

// Decode decodes a raw CP437 byte slice into a Unicode string using the visual
// CP437 lookup table.
func Decode(data []byte) string {
	var sb strings.Builder
	sb.Grow(len(data))
	for _, b := range data {
		sb.WriteRune(Table[b])
	}
	return sb.String()
}

// RuneToCP437 maps a Unicode rune to its exact CP437 byte index (0x01–0xFF).
// Returns (0, false) if the rune has no exact CP437 glyph.
func RuneToCP437(r rune) (byte, bool) {
	if r >= 0x20 && r <= 0x7E {
		return byte(r), true
	}
	b, ok := reverseTable[r]
	return b, ok
}

// FallbackCP437 maps a Unicode rune to its exact CP437 byte when available, or
// to a visually close 1-byte CP437/ASCII fallback, defaulting to '?' (0x3F).
func FallbackCP437(r rune) byte {
	if b, ok := RuneToCP437(r); ok {
		return b
	}
	if b, ok := fallbackTable[r]; ok {
		return b
	}
	if r == 0 {
		return ' '
	}
	return '?'
}

// EncodeCP437 converts a UTF-8 string into CP437 bytes. Standard stream control
// characters (\t, \n, \r, ESC) are preserved as literal ASCII bytes; all other
// runes are mapped via RuneToCP437 with safe ASCII/CP437 fallback for
// unmappable runes.
func EncodeCP437(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		switch r {
		case '\t', '\n', '\r', 0x1B:
			out = append(out, byte(r))
		default:
			out = append(out, FallbackCP437(r))
		}
	}
	return out
}

// Latin1ToRune converts an ISO-8859-1 (Amiga Latin-1) byte to its Unicode rune.
// NUL (0x00) is mapped to space (U+0020) for safe text rendering.
func Latin1ToRune(b byte) rune {
	if b == 0x00 {
		return ' '
	}
	return rune(b)
}

// DecodeLatin1 decodes an ISO-8859-1 byte slice into a Unicode string.
func DecodeLatin1(data []byte) string {
	var sb strings.Builder
	sb.Grow(len(data))
	for _, b := range data {
		sb.WriteRune(Latin1ToRune(b))
	}
	return sb.String()
}

// RuneToLatin1 maps a Unicode rune in U+0001..U+00FF to its ISO-8859-1 byte.
func RuneToLatin1(r rune) (byte, bool) {
	if r > 0 && r <= 0xFF {
		return byte(r), true
	}
	return 0, false
}

// IsAmigaFont reports whether fontName refers to an Amiga ISO-8859-1 font
// (e.g. SAUCE TInfoS starting with "Amiga ", or CLI alias like "topaz").
func IsAmigaFont(fontName string) bool {
	lower := strings.ToLower(strings.TrimSpace(fontName))
	if lower == "" {
		return false
	}
	return lower == "amiga" ||
		strings.HasPrefix(lower, "amiga ") ||
		strings.HasPrefix(lower, "amiga-") ||
		strings.HasPrefix(lower, "amiga_") ||
		strings.HasPrefix(lower, "topaz")
}

// DetectEncoding implements the encoding auto-detection heuristic:
//  1. If fontName indicates an Amiga font (e.g. SAUCE TInfoS begins with "Amiga ") -> Latin1.
//  2. If payload begins with a UTF-8 BOM (EF BB BF) -> UTF8.
//  3. If payload (up to any 0x1A EOF marker) contains bytes >= 0x80 and is valid UTF-8 -> UTF8.
//  4. Otherwise -> CP437.
func DetectEncoding(payload []byte, fontName string) Encoding {
	if IsAmigaFont(fontName) {
		return Latin1
	}
	if len(payload) >= 3 && payload[0] == 0xEF && payload[1] == 0xBB && payload[2] == 0xBF {
		return UTF8
	}
	// Stop inspection at the first DOS EOF (0x1A) marker so trailing binary data
	// or unstripped metadata does not skew detection.
	sample := payload
	if idx := bytes.IndexByte(sample, 0x1A); idx >= 0 {
		sample = sample[:idx]
	}
	hasHighByte := false
	for _, b := range sample {
		if b >= 0x80 {
			hasHighByte = true
			break
		}
	}
	if hasHighByte && utf8.Valid(sample) {
		return UTF8
	}
	return CP437
}
