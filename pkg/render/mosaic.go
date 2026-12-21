package render

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/cp437"
	"github.com/jstillwa/ansi_engine/pkg/font"
)

// Mosaic rendering defaults and Slack emoji rendering thresholds.
const (
	// DefaultMosaicMaxCols is the default mobile-friendly mosaic column cap.
	DefaultMosaicMaxCols = 16
	// DefaultMosaicEmojiPrefix is the default custom emoji shortcode prefix
	// producing :vga_0:..:vga_15: and matching vga_0.png..vga_15.png filenames.
	DefaultMosaicEmojiPrefix = "vga_"
	// DefaultVGAEmojiSize is Slack's recommended square custom emoji tile size (128x128 px).
	DefaultVGAEmojiSize = 128

	// SlackMosaicMobileMaxCols is the approximate emoji column ceiling before
	// lines wrap on Slack iOS/Android mobile screens (~12–14 emojis).
	SlackMosaicMobileMaxCols = 14
	// SlackJumbomojiDropCount is Slack's Jumbomoji threshold: messages with >= 24
	// emojis drop from enlarged Jumbomoji down to standard inline emoji size.
	SlackJumbomojiDropCount = 24
)

// MosaicMode selects the emoji tile alphabet used by RenderMosaic.
type MosaicMode uint8

const (
	// MosaicUnicode uses the 9 built-in Unicode colored squares
	// (⬛🟦🟩🟥🟨🟧🟪🟫⬜) requiring zero custom workspace emojis.
	MosaicUnicode MosaicMode = iota
	// MosaicVGAEmoji uses 16 custom emoji shortcodes (:vga_0:..:vga_15:,
	// configurable via MosaicOptions.EmojiPrefix) matching the IBM VGA palette.
	MosaicVGAEmoji
)

// String returns the canonical lowercase name of the MosaicMode.
func (m MosaicMode) String() string {
	switch m {
	case MosaicUnicode:
		return "unicode"
	case MosaicVGAEmoji:
		return "vga-emoji"
	default:
		return fmt.Sprintf("MosaicMode(%d)", m)
	}
}

// ParseMosaicMode parses a mosaic mode name ("unicode", "vga-emoji", "emoji", "vga").
func ParseMosaicMode(s string) (MosaicMode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "unicode", "squares":
		return MosaicUnicode, nil
	case "vga-emoji", "vga_emoji", "vgaemoji", "vga", "emoji":
		return MosaicVGAEmoji, nil
	default:
		return MosaicUnicode, fmt.Errorf("render: unknown mosaic mode %q (want unicode or vga-emoji)", s)
	}
}

// MosaicOptions configures colored character-block emoji mosaic rendering.
type MosaicOptions struct {
	// Mode selects MosaicUnicode (9 built-in colored squares) or
	// MosaicVGAEmoji (16 custom :vga_0:..:vga_15: shortcodes).
	Mode MosaicMode
	// MaxCols caps horizontal mosaic width in emoji tiles (default 16).
	MaxCols int
	// EmojiPrefix sets the shortcode prefix for MosaicVGAEmoji (default "vga_").
	EmojiPrefix string
	// AspectCorrect compensates for non-square 8x16 terminal cells vs 1:1 square
	// emojis (sampling top/bottom half-cells on 16px-tall fonts) so artwork is
	// not squished vertically.
	AspectCorrect bool
}

// DefaultMosaicOptions returns MosaicOptions with mobile-safe defaults
// (MosaicUnicode, MaxCols: 16, EmojiPrefix: "vga_", AspectCorrect: true).
func DefaultMosaicOptions() MosaicOptions {
	return MosaicOptions{
		Mode:          MosaicUnicode,
		MaxCols:       DefaultMosaicMaxCols,
		EmojiPrefix:   DefaultMosaicEmojiPrefix,
		AspectCorrect: true,
	}
}

// MosaicResult holds the rendered emoji mosaic text, tile dimensions, total
// emoji count, and Slack rendering advisories.
type MosaicResult struct {
	Text       string
	Cols       int
	Rows       int
	EmojiCount int
	Warnings   []string
}

type labColor struct {
	l, a, b float64
}

type unicodeSquareEntry struct {
	glyph string
	rgb   [3]uint8
	lab   labColor
}

var (
	unicodeSquares = []unicodeSquareEntry{
		{glyph: "⬛", rgb: [3]uint8{0x11, 0x11, 0x11}},
		{glyph: "🟦", rgb: [3]uint8{0x26, 0x72, 0xD9}},
		{glyph: "🟩", rgb: [3]uint8{0x2E, 0xB8, 0x44}},
		{glyph: "🟥", rgb: [3]uint8{0xDD, 0x2E, 0x35}},
		{glyph: "🟨", rgb: [3]uint8{0xFF, 0xDC, 0x35}},
		{glyph: "🟧", rgb: [3]uint8{0xF4, 0x82, 0x14}},
		{glyph: "🟪", rgb: [3]uint8{0xAA, 0x38, 0xC8}},
		{glyph: "🟫", rgb: [3]uint8{0x9E, 0x56, 0x2A}},
		{glyph: "⬜", rgb: [3]uint8{0xEC, 0xEC, 0xEC}},
	}

	vgaLabPalette [16]labColor
)

func init() {
	for i := range unicodeSquares {
		unicodeSquares[i].lab = rgbToLab(unicodeSquares[i].rgb)
	}
	for i, rgb := range ansi.VGAPalette {
		vgaLabPalette[i] = rgbToLab(rgb)
	}
}

// RenderMosaic converts an ansi.Canvas into a colored emoji mosaic using either
// the 9 built-in Unicode colored squares (MosaicUnicode) or 16 custom IBM VGA
// emoji shortcodes (MosaicVGAEmoji).
//
// Each canvas cell's effective RGB color is computed by weighting FG and BG
// colors by exact bitmap glyph pixel coverage (handling ░▒▓█▄▀, text, underlines,
// and blank spaces accurately). When AspectCorrect is true, 8x16 cells are
// sampled as square upper/lower half-cells and area-downsampled to preserve
// visual aspect ratio on 1:1 emoji tiles.
func RenderMosaic(c *ansi.Canvas, opts MosaicOptions) MosaicResult {
	if c == nil || c.Width <= 0 || c.Height <= 0 {
		return MosaicResult{}
	}

	maxCols := opts.MaxCols
	if maxCols <= 0 {
		maxCols = DefaultMosaicMaxCols
	}

	prefix := opts.EmojiPrefix
	if prefix == "" {
		prefix = DefaultMosaicEmojiPrefix
	}

	fontSpec := strings.TrimSpace(c.FontName)
	if fontSpec == "" && c.Encoding == cp437.Latin1 {
		fontSpec = font.NameTopaz8x16
	}
	fnt := font.Resolve(fontSpec)
	cellW := fnt.CellWidth(c.NinePixel)
	cellH := fnt.Height
	underlineRow := cellH - 2
	if cellH <= 8 {
		underlineRow = cellH - 1
	}

	// Build source RGB grid. With AspectCorrect on 16px-tall fonts, split each
	// 8x16 cell vertically into two square 8x8 half-cells so ▀/▄ half-blocks
	// stay crisp instead of blending together.
	subRows := 1
	if opts.AspectCorrect && cellH >= 2*cellW {
		subRows = 2
	}

	srcW := c.Width
	srcH := c.Height * subRows
	srcRGB := make([][3]float64, srcW*srcH)

	for cy := 0; cy < c.Height; cy++ {
		row := c.Row(cy)
		for cx := 0; cx < c.Width; cx++ {
			cell := row[cx]
			fg := cell.FG.RGBArray()
			bg := cell.BG.RGBArray()
			g := resolveGlyph(cell, fnt)

			if subRows == 1 {
				cov := glyphBandCoverage(fnt, g, 0, cellH, cell.Underline, underlineRow)
				srcRGB[cy*srcW+cx] = blendRGBFloat(fg, bg, cov)
			} else {
				mid := cellH / 2
				covTop := glyphBandCoverage(fnt, g, 0, mid, cell.Underline, underlineRow)
				covBot := glyphBandCoverage(fnt, g, mid, cellH, cell.Underline, underlineRow)
				srcRGB[(cy*2)*srcW+cx] = blendRGBFloat(fg, bg, covTop)
				srcRGB[(cy*2+1)*srcW+cx] = blendRGBFloat(fg, bg, covBot)
			}
		}
	}

	cols := c.Width
	if cols > maxCols {
		cols = maxCols
	}
	if cols < 1 {
		cols = 1
	}

	var rows int
	if opts.AspectCorrect {
		rows = int(math.Round(float64(cols) * float64(c.Height*cellH) / float64(c.Width*cellW)))
	} else if c.Width <= maxCols {
		rows = c.Height
	} else {
		rows = int(math.Round(float64(c.Height) * float64(cols) / float64(c.Width)))
	}
	if rows < 1 {
		rows = 1
	}

	var sb strings.Builder
	// Pre-size builder generously for either UTF-8 squares or :vga_15: shortcodes.
	if opts.Mode == MosaicVGAEmoji {
		sb.Grow(rows * (cols*(len(prefix)+4) + 1))
	} else {
		sb.Grow(rows * (cols*4 + 1))
	}

	for dy := 0; dy < rows; dy++ {
		if dy > 0 {
			sb.WriteByte('\n')
		}
		y0 := float64(dy) * float64(srcH) / float64(rows)
		y1 := float64(dy+1) * float64(srcH) / float64(rows)

		for dx := 0; dx < cols; dx++ {
			x0 := float64(dx) * float64(srcW) / float64(cols)
			x1 := float64(dx+1) * float64(srcW) / float64(cols)

			rgb := areaSampleGrid(srcRGB, srcW, srcH, x0, y0, x1, y1)
			switch opts.Mode {
			case MosaicVGAEmoji:
				idx := nearestVGAIndex(rgb)
				fmt.Fprintf(&sb, ":%s%d:", prefix, idx)
			default:
				sb.WriteString(nearestUnicodeSquare(rgb))
			}
		}
	}

	emojiCount := cols * rows
	var warnings []string
	if cols > SlackMosaicMobileMaxCols {
		warnings = append(warnings,
			fmt.Sprintf("mosaic width (%d cols) exceeds Slack mobile safe emoji width (~%d cols) and may wrap on phones",
				cols, SlackMosaicMobileMaxCols))
	}
	if emojiCount >= SlackJumbomojiDropCount {
		warnings = append(warnings,
			fmt.Sprintf("mosaic emoji count (%d) meets/exceeds Slack's %d-emoji Jumbomoji threshold (renders at standard inline size)",
				emojiCount, SlackJumbomojiDropCount))
	}

	return MosaicResult{
		Text:       sb.String(),
		Cols:       cols,
		Rows:       rows,
		EmojiCount: emojiCount,
		Warnings:   warnings,
	}
}

// RenderVGAEmojiPack generates 16 crisp solid-color 1-entry palette-indexed PNGs
// keyed by filename ("vga_0.png".."vga_15.png") matching the default
// :vga_0:..:vga_15: shortcodes of MosaicVGAEmoji. When size <= 0, size defaults
// to DefaultVGAEmojiSize (128 px).
func RenderVGAEmojiPack(size int) (map[string][]byte, error) {
	return RenderVGAEmojiPackWithPrefix(DefaultMosaicEmojiPrefix, size)
}

// RenderVGAEmojiPackWithPrefix generates the 16 solid-color IBM VGA palette
// emoji PNGs using a custom filename stem prefix ("<prefix>0.png".."<prefix>15.png").
func RenderVGAEmojiPackWithPrefix(prefix string, size int) (map[string][]byte, error) {
	if prefix == "" {
		prefix = DefaultMosaicEmojiPrefix
	}
	if size <= 0 {
		size = DefaultVGAEmojiSize
	}

	pack := make(map[string][]byte, len(ansi.VGAPalette))
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	rect := image.Rect(0, 0, size, size)

	for i, rgb := range ansi.VGAPalette {
		pal := color.Palette{color.RGBA{R: rgb[0], G: rgb[1], B: rgb[2], A: 0xFF}}
		// NewPaletted zero-initializes Pix to index 0 (the solid VGA color).
		img := image.NewPaletted(rect, pal)
		var buf bytes.Buffer
		if err := enc.Encode(&buf, img); err != nil {
			return nil, fmt.Errorf("render: encode vga emoji %d: %w", i, err)
		}
		pack[fmt.Sprintf("%s%d.png", prefix, i)] = buf.Bytes()
	}
	return pack, nil
}

// glyphBandCoverage computes the fraction [0, 1] of foreground pixels set in
// glyph g across scanlines [yStart, yEnd), honoring cell underline if present.
func glyphBandCoverage(fnt *font.Font, g byte, yStart, yEnd int, underline bool, underlineRow int) float64 {
	if yEnd <= yStart {
		return 0
	}
	on := 0
	total := (yEnd - yStart) * 8
	for py := yStart; py < yEnd; py++ {
		if underline && py == underlineRow {
			on += 8
			continue
		}
		b := fnt.RowByte(g, py)
		// Fast 8-bit popcount.
		for b != 0 {
			b &= b - 1
			on++
		}
	}
	return float64(on) / float64(total)
}

func blendRGBFloat(fg, bg [3]uint8, cov float64) [3]float64 {
	inv := 1.0 - cov
	return [3]float64{
		float64(fg[0])*cov + float64(bg[0])*inv,
		float64(fg[1])*cov + float64(bg[1])*inv,
		float64(fg[2])*cov + float64(bg[2])*inv,
	}
}

// areaSampleGrid computes the exact area-weighted average RGB color over the
// continuous box [x0, x1) x [y0, y1) in a srcW x srcH RGB grid.
func areaSampleGrid(grid [][3]float64, srcW, srcH int, x0, y0, x1, y1 float64) [3]uint8 {
	ixStart := int(math.Floor(x0))
	ixEnd := int(math.Ceil(x1)) - 1
	iyStart := int(math.Floor(y0))
	iyEnd := int(math.Ceil(y1)) - 1

	if ixStart < 0 {
		ixStart = 0
	}
	if ixEnd >= srcW {
		ixEnd = srcW - 1
	}
	if ixEnd < ixStart {
		ixEnd = ixStart
	}
	if iyStart < 0 {
		iyStart = 0
	}
	if iyEnd >= srcH {
		iyEnd = srcH - 1
	}
	if iyEnd < iyStart {
		iyEnd = iyStart
	}

	var rSum, gSum, bSum, wSum float64
	for sy := iyStart; sy <= iyEnd; sy++ {
		wy := math.Min(y1, float64(sy+1)) - math.Max(y0, float64(sy))
		if wy <= 0 {
			continue
		}
		rowOff := sy * srcW
		for sx := ixStart; sx <= ixEnd; sx++ {
			wx := math.Min(x1, float64(sx+1)) - math.Max(x0, float64(sx))
			if wx <= 0 {
				continue
			}
			w := wx * wy
			c := grid[rowOff+sx]
			rSum += c[0] * w
			gSum += c[1] * w
			bSum += c[2] * w
			wSum += w
		}
	}

	if wSum <= 0 {
		c := grid[iyStart*srcW+ixStart]
		return [3]uint8{
			clampUint8(int(math.Round(c[0]))),
			clampUint8(int(math.Round(c[1]))),
			clampUint8(int(math.Round(c[2]))),
		}
	}
	return [3]uint8{
		clampUint8(int(math.Round(rSum / wSum))),
		clampUint8(int(math.Round(gSum / wSum))),
		clampUint8(int(math.Round(bSum / wSum))),
	}
}

func nearestUnicodeSquare(rgb [3]uint8) string {
	target := rgbToLab(rgb)
	bestIdx := 0
	bestDist := math.MaxFloat64
	for i := range unicodeSquares {
		// Weight chromaticity higher than lightness for the 9-square hue palette
		// so dark/bright hue variants stay on their true hue and grays stay ⬛/⬜.
		d := labDistSq(target, unicodeSquares[i].lab, 0.15)
		if d < bestDist {
			bestDist = d
			bestIdx = i
		}
	}
	return unicodeSquares[bestIdx].glyph
}

func nearestVGAIndex(rgb [3]uint8) uint8 {
	// Fast exact match check for native 16-color IBM VGA colors.
	for i, c := range ansi.VGAPalette {
		if c == rgb {
			return uint8(i)
		}
	}
	target := rgbToLab(rgb)
	bestIdx := 0
	bestDist := math.MaxFloat64
	for i := range vgaLabPalette {
		// Preserve full lightness + chroma separation for the 16-color dark/bright VGA palette.
		d := labDistSq(target, vgaLabPalette[i], 1.0)
		if d < bestDist {
			bestDist = d
			bestIdx = i
		}
	}
	return uint8(bestIdx)
}

func labDistSq(a, b labColor, lWeight float64) float64 {
	dl := a.l - b.l
	da := a.a - b.a
	db := a.b - b.b
	return lWeight*dl*dl + da*da + db*db
}

// rgbToLab converts an 8-bit sRGB triple to Oklab perceptual coordinates for
// accurate hue-preserving matching (avoiding CIE Lab's blue-to-purple skew).
func rgbToLab(rgb [3]uint8) labColor {
	r := srgbToLinear(float64(rgb[0]) / 255.0)
	g := srgbToLinear(float64(rgb[1]) / 255.0)
	b := srgbToLinear(float64(rgb[2]) / 255.0)

	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)

	return labColor{
		l: 0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		a: 1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		b: 0.0259040371*l + 0.7827717662*m - 0.8086757660*s,
	}
}

func srgbToLinear(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}
