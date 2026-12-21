// Package ansi implements the core ANSI/ASCII/BBS cell canvas model, authentic
// IBM VGA and xterm-256 color palettes, streaming CSI/SGR/PabloDraw state
// machine parser, and ANSI serializer.
package ansi

import "fmt"

// ColorKind identifies the representation of a Color.
type ColorKind uint8

const (
	// ColorIndexed16 is an authentic 16-color IBM DOS/VGA palette index (0..15).
	ColorIndexed16 ColorKind = iota
	// ColorIndexed256 is an xterm 256-color palette index (0..255).
	ColorIndexed256
	// ColorRGB is a 24-bit TrueColor RGB triple.
	ColorRGB
)

// DOS/VGA 4-bit palette index constants (BGR bit order: bit0=Blue, bit1=Green,
// bit2=Red, bit3=Bright).
const (
	VGABlack         uint8 = 0
	VGABlue          uint8 = 1
	VGAGreen         uint8 = 2
	VGACyan          uint8 = 3
	VGARed           uint8 = 4
	VGAMagenta       uint8 = 5
	VGABrown         uint8 = 6
	VGALightGray     uint8 = 7
	VGADarkGray      uint8 = 8
	VGABrightBlue    uint8 = 9
	VGABrightGreen   uint8 = 10
	VGABrightCyan    uint8 = 11
	VGABrightRed     uint8 = 12
	VGABrightMagenta uint8 = 13
	VGAYellow        uint8 = 14
	VGAWhite         uint8 = 15
)

// VGAPalette holds the exact 16-color IBM DOS VGA 6-bit DAC palette mapped to
// 8-bit RGB (0, 21, 42, 63 -> 0x00, 0x55, 0xAA, 0xFF), including authentic
// hardware brown (#AA5500) at index 6.
var VGAPalette = [16][3]uint8{
	0:  {0x00, 0x00, 0x00}, // Black
	1:  {0x00, 0x00, 0xAA}, // Blue
	2:  {0x00, 0xAA, 0x00}, // Green
	3:  {0x00, 0xAA, 0xAA}, // Cyan
	4:  {0xAA, 0x00, 0x00}, // Red
	5:  {0xAA, 0x00, 0xAA}, // Magenta
	6:  {0xAA, 0x55, 0x00}, // Brown (CGA/EGA/VGA dark yellow)
	7:  {0xAA, 0xAA, 0xAA}, // Light Gray (default FG)
	8:  {0x55, 0x55, 0x55}, // Dark Gray (Bright Black)
	9:  {0x55, 0x55, 0xFF}, // Bright Blue
	10: {0x55, 0xFF, 0x55}, // Bright Green
	11: {0x55, 0xFF, 0xFF}, // Bright Cyan
	12: {0xFF, 0x55, 0x55}, // Bright Red
	13: {0xFF, 0x55, 0xFF}, // Bright Magenta
	14: {0xFF, 0xFF, 0x55}, // Yellow (Bright Brown)
	15: {0xFF, 0xFF, 0xFF}, // Bright White
}

// ANSIToVGA remaps a 3-bit ANSI SGR color offset (0..7: RGB order) to a 3-bit
// IBM DOS/VGA palette index (0..7: BGR order).
var ANSIToVGA = [8]uint8{0, 4, 2, 6, 1, 5, 3, 7}

// VGAToANSI remaps a 3-bit IBM DOS/VGA base index (0..7) back to an ANSI SGR
// color offset (0..7).
var VGAToANSI = [8]uint8{0, 4, 2, 6, 1, 5, 3, 7}

// XtermPalette holds the standard 256-color xterm palette:
//   - 0..15:   IBM VGA 16-color palette in ANSI index order
//   - 16..231: 6x6x6 RGB color cube with levels [0, 95, 135, 175, 215, 255]
//   - 232..255: 24-step grayscale ramp (v = 8 + 10*(n-232))
var XtermPalette [256][3]uint8

func init() {
	for i := 0; i < 8; i++ {
		XtermPalette[i] = VGAPalette[ANSIToVGA[i]]
		XtermPalette[i+8] = VGAPalette[ANSIToVGA[i]+8]
	}
	levels := [6]uint8{0, 95, 135, 175, 215, 255}
	for n := 16; n <= 231; n++ {
		idx := n - 16
		r := levels[idx/36]
		g := levels[(idx/6)%6]
		b := levels[idx%6]
		XtermPalette[n] = [3]uint8{r, g, b}
	}
	for n := 232; n <= 255; n++ {
		v := uint8(8 + 10*(n-232))
		XtermPalette[n] = [3]uint8{v, v, v}
	}
}

// Color represents a cell foreground or background color in 16-color VGA,
// 256-color xterm, or 24-bit TrueColor RGB space.
type Color struct {
	Kind    ColorKind
	Index   uint8 // 0..15 for ColorIndexed16 (VGA index), 0..255 for ColorIndexed256
	R, G, B uint8 // used when Kind == ColorRGB
}

// VGA constructs a 16-color IBM VGA palette Color (index 0..15).
func VGA(index uint8) Color {
	return Color{Kind: ColorIndexed16, Index: index & 0x0F}
}

// Xterm constructs a 256-color xterm palette Color (index 0..255).
func Xterm(index uint8) Color {
	return Color{Kind: ColorIndexed256, Index: index}
}

// RGB constructs a 24-bit TrueColor RGB Color.
func RGB(r, g, b uint8) Color {
	return Color{Kind: ColorRGB, R: r, G: g, B: b}
}

// RGB resolves the Color to its 8-bit (r, g, b) triple.
func (c Color) RGB() (r, g, b uint8) {
	switch c.Kind {
	case ColorIndexed16:
		rgb := VGAPalette[c.Index&0x0F]
		return rgb[0], rgb[1], rgb[2]
	case ColorIndexed256:
		rgb := XtermPalette[c.Index]
		return rgb[0], rgb[1], rgb[2]
	case ColorRGB:
		return c.R, c.G, c.B
	default:
		return 0, 0, 0
	}
}

// RGBArray resolves the Color to a [3]uint8 triple.
func (c Color) RGBArray() [3]uint8 {
	r, g, b := c.RGB()
	return [3]uint8{r, g, b}
}

// Hex returns the Color formatted as uppercase "#RRGGBB".
func (c Color) Hex() string {
	r, g, b := c.RGB()
	return fmt.Sprintf("#%02X%02X%02X", r, g, b)
}

// EqualRGB reports whether c and other resolve to the same 24-bit RGB triple.
func (c Color) EqualRGB(other Color) bool {
	return c.RGBArray() == other.RGBArray()
}
