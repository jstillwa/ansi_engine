package render

import (
	"bytes"
	"errors"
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

// Default PNG/bitmap rendering parameters and platform image limits.
const (
	// DefaultScale is the default 2x integer pixel scale for crisp HiDPI/Retina display.
	DefaultScale = 2
	// DefaultPadding is the default opaque bezel padding (in output pixels) around artwork.
	DefaultPadding = 12
	// NoPadding disables bezel padding (0 px) when passed as PNGOptions.Padding.
	NoPadding = -1

	// MattermostMaxUntouchedWidth is the maximum image width (px) Mattermost
	// previews preserve 1:1 without server-side downscaling.
	MattermostMaxUntouchedWidth = 1920
	// MattermostMaxImageResolution is Mattermost's default MaxImageResolution
	// ceiling (7680 * 4320 = 33,177,600) applied to w*h for PNG and w*h*frames for GIF.
	MattermostMaxImageResolution int64 = 33_177_600
	// SlackMaxInlineSide is Slack's longest-side inline preview ceiling (<25,000 px).
	SlackMaxInlineSide = 25_000
	// SlackMaxInlinePixels is Slack's total-pixel inline preview ceiling (<45,000,000 px).
	SlackMaxInlinePixels int64 = 45_000_000
)

// Sentinel errors returned by image and animation renderers.
var (
	ErrNilCanvas           = errors.New("render: nil canvas")
	ErrEmptyCanvas         = errors.New("render: empty canvas")
	ErrInvalidAspect       = errors.New("render: invalid aspect mode")
	ErrNoBlinkingCells     = errors.New("render: canvas has no blinking cells (or iCE colors enabled)")
	ErrPixelBudgetExceeded = errors.New("render: image dimensions exceed MaxPixelFrames budget")
)

// PNGOptions configures crisp bitmap PNG rendering (and is embedded by GIFOptions).
type PNGOptions struct {
	// Font selects the bitmap font via pkg/font.Resolve. When "" or "auto",
	// c.FontName is honored (falling back to Amiga Topaz for Latin-1 or VGA 8x16).
	Font string
	// NinePixel controls IBM VGA 9-pixel letter spacing (with LGE 0xC0-0xDF
	// 9th-column duplication). When nil, c.NinePixel is honored.
	NinePixel *bool
	// Scale is the integer horizontal pixel multiplier (default 2; 1 allowed).
	Scale int
	// Padding is the opaque bezel width in output pixels around all 4 sides.
	// 0 uses DefaultPadding (12 px); negative values (e.g. NoPadding = -1) use 0 px.
	Padding int
	// Background is the opaque RGB bezel color (default #000000 black).
	Background [3]uint8
	// Aspect controls CRT pixel aspect ratio: "auto" (default, honors c.Aspect),
	// "square" (1:1 pixels), or "legacy" (1.20x vertical stretch for 8px fonts /
	// 1.35x for 9px fonts using integer horizontal scale + vertical-only area resampling).
	Aspect string
	// Scanlines applies subtle ~25% dimming to alternating CRT scanlines when
	// effective vertical scale >= 2.
	Scanlines bool
	// BlinkOff suppresses foreground pixels (and underlines) of blinking cells
	// when !c.ICEColors, drawing only their background color.
	BlinkOff bool
}

// DefaultPNGOptions returns PNGOptions populated with the canonical defaults.
func DefaultPNGOptions() PNGOptions {
	return PNGOptions{
		Font:       "auto",
		Scale:      DefaultScale,
		Padding:    DefaultPadding,
		Background: [3]uint8{0, 0, 0},
		Aspect:     "auto",
	}
}

// ImageMeta summarizes the geometry, color representation, frame budget, and
// platform advisories for a rendered PNG or GIF.
type ImageMeta struct {
	Width            int
	Height           int
	Frames           int
	PaletteSize      int
	IsTrueColor      bool
	PixelFrameBudget int64
	Warnings         []string
}

type resolvedLayout struct {
	fnt            *font.Font
	ninePx         bool
	cellW          int
	cellH          int
	underlineRow   int
	scale          int
	pad            int
	bg             [3]uint8
	aspect         string // "square" or "legacy"
	applyScanlines bool
	blinkOff       bool
	nativeW        int
	nativeH        int
	artW           int
	artH           int
	outW           int
	outH           int
	warnings       []string
}

type vRowPlan struct {
	syStart int
	weights []float64
}

func resolveLayout(c *ansi.Canvas, opts PNGOptions) (resolvedLayout, error) {
	if c == nil {
		return resolvedLayout{}, ErrNilCanvas
	}
	if c.Width <= 0 || c.Height <= 0 {
		return resolvedLayout{}, ErrEmptyCanvas
	}

	fontSpec := strings.TrimSpace(opts.Font)
	if fontSpec == "" || strings.EqualFold(fontSpec, "auto") {
		if strings.TrimSpace(c.FontName) != "" {
			fontSpec = c.FontName
		} else if c.Encoding == cp437.Latin1 {
			fontSpec = font.NameTopaz8x16
		}
	}
	fnt := font.Resolve(fontSpec)

	ninePx := c.NinePixel
	if opts.NinePixel != nil {
		ninePx = *opts.NinePixel
	}
	if fnt.Amiga {
		ninePx = false
	}

	cellW := fnt.CellWidth(ninePx)
	cellH := fnt.Height
	underlineRow := cellH - 2
	if cellH <= 8 {
		underlineRow = cellH - 1
	}

	scale := opts.Scale
	if scale <= 0 {
		scale = DefaultScale
	}

	pad := DefaultPadding
	if opts.Padding < 0 {
		pad = 0
	} else if opts.Padding > 0 {
		pad = opts.Padding
	}

	aspect := strings.ToLower(strings.TrimSpace(opts.Aspect))
	switch aspect {
	case "", "auto":
		if strings.EqualFold(strings.TrimSpace(c.Aspect), "legacy") {
			aspect = "legacy"
		} else {
			aspect = "square"
		}
	case "square", "legacy":
		// valid
	default:
		return resolvedLayout{}, fmt.Errorf("%w: %q (want auto, square, or legacy)", ErrInvalidAspect, opts.Aspect)
	}

	nativeW := c.Width * cellW
	nativeH := c.Height * cellH
	artW := nativeW * scale
	artH := nativeH * scale
	if aspect == "legacy" {
		vStretch := 1.20
		if cellW == 9 {
			vStretch = 1.35
		}
		artH = int(math.Round(float64(nativeH*scale) * vStretch))
		if artH < 1 {
			artH = 1
		}
	}

	outW := artW + 2*pad
	outH := artH + 2*pad

	var warnings []string
	effectiveVScale := float64(artH) / float64(nativeH)
	applyScanlines := opts.Scanlines && effectiveVScale >= 2.0
	if opts.Scanlines && !applyScanlines {
		warnings = append(warnings, "scanlines ignored because effective vertical scale < 2 (use Scale >= 2 for scanlines)")
	}

	return resolvedLayout{
		fnt:            fnt,
		ninePx:         ninePx,
		cellW:          cellW,
		cellH:          cellH,
		underlineRow:   underlineRow,
		scale:          scale,
		pad:            pad,
		bg:             opts.Background,
		aspect:         aspect,
		applyScanlines: applyScanlines,
		blinkOff:       opts.BlinkOff,
		nativeW:        nativeW,
		nativeH:        nativeH,
		artW:           artW,
		artH:           artH,
		outW:           outW,
		outH:           outH,
		warnings:       warnings,
	}, nil
}

// buildVerticalPlans computes exact 1D box/area resampling weights mapping
// nativeH source scanlines onto artH destination rows.
func buildVerticalPlans(nativeH, artH int) []vRowPlan {
	plans := make([]vRowPlan, artH)
	scale := float64(nativeH) / float64(artH)

	for dy := 0; dy < artH; dy++ {
		y0 := float64(dy) * scale
		y1 := float64(dy+1) * scale
		span := y1 - y0

		syStart := int(math.Floor(y0))
		syEnd := int(math.Ceil(y1)) - 1
		if syStart < 0 {
			syStart = 0
		}
		if syEnd >= nativeH {
			syEnd = nativeH - 1
		}
		if syEnd < syStart {
			syEnd = syStart
		}

		// Collect non-negligible overlaps and normalize strictly to sum == 1.0.
		first := -1
		var weights []float64
		total := 0.0
		for sy := syStart; sy <= syEnd; sy++ {
			lo := math.Max(y0, float64(sy))
			hi := math.Min(y1, float64(sy+1))
			ov := hi - lo
			if ov <= 1e-9*span {
				continue
			}
			if first < 0 {
				first = sy
			}
			weights = append(weights, ov)
			total += ov
		}
		if len(weights) == 0 {
			first = syStart
			weights = []float64{1.0}
		} else {
			for i := range weights {
				weights[i] /= total
			}
		}
		plans[dy] = vRowPlan{syStart: first, weights: weights}
	}
	return plans
}

// RenderImage renders an ansi.Canvas into an in-memory Go image.Image.
//
// It emits a compact palette-indexed *image.Paletted whenever the rendered
// image contains <= 256 unique RGB colors (exact, zero-loss for 16-color VGA
// and 256-color xterm), and a lossless opaque *image.NRGBA when 24-bit
// TrueColor, legacy vertical resampling, or scanlines exceed 256 unique colors.
func RenderImage(c *ansi.Canvas, opts PNGOptions) (image.Image, ImageMeta, error) {
	lay, err := resolveLayout(c, opts)
	if err != nil {
		return nil, ImageMeta{}, err
	}

	var img image.Image
	var paletteSize int
	var isTrueColor bool

	if lay.aspect == "square" && !lay.applyScanlines {
		img, paletteSize, isTrueColor = renderSquareExact(c, lay)
	} else {
		img, paletteSize, isTrueColor = renderResampledOrScanlined(c, lay)
	}

	budget := int64(lay.outW) * int64(lay.outH)
	warnings := append([]string(nil), lay.warnings...)
	warnings = appendImageDimensionWarnings(warnings, lay.outW, lay.outH, 1)

	meta := ImageMeta{
		Width:            lay.outW,
		Height:           lay.outH,
		Frames:           1,
		PaletteSize:      paletteSize,
		IsTrueColor:      isTrueColor,
		PixelFrameBudget: budget,
		Warnings:         warnings,
	}
	return img, meta, nil
}

// RenderPNG renders an ansi.Canvas and encodes it as a lossless PNG byte slice.
func RenderPNG(c *ansi.Canvas, opts PNGOptions) ([]byte, ImageMeta, error) {
	img, meta, err := RenderImage(c, opts)
	if err != nil {
		return nil, ImageMeta{}, err
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, ImageMeta{}, fmt.Errorf("render: encode png: %w", err)
	}
	return buf.Bytes(), meta, nil
}

func appendImageDimensionWarnings(warnings []string, w, h, frames int) []string {
	if w > MattermostMaxUntouchedWidth {
		warnings = append(warnings,
			fmt.Sprintf("width (%d px) exceeds Mattermost %d px untouched preview cap (server will downscale preview)",
				w, MattermostMaxUntouchedWidth))
	}
	budget := int64(w) * int64(h) * int64(frames)
	if budget > MattermostMaxImageResolution {
		warnings = append(warnings,
			fmt.Sprintf("pixel-frame budget (%dx%dx%d = %d) exceeds Mattermost MaxImageResolution (%d)",
				w, h, frames, budget, MattermostMaxImageResolution))
	}
	if w >= SlackMaxInlineSide || h >= SlackMaxInlineSide || int64(w)*int64(h) >= SlackMaxInlinePixels {
		warnings = append(warnings,
			fmt.Sprintf("dimensions (%dx%d) exceed Slack inline preview ceiling (<%d px side, <%d total px)",
				w, h, SlackMaxInlineSide, SlackMaxInlinePixels))
	}
	return warnings
}

// renderSquareExact renders integer-scaled square pixels directly into either
// *image.Paletted (<= 256 unique colors) or *image.NRGBA (> 256 unique colors).
func renderSquareExact(c *ansi.Canvas, lay resolvedLayout) (image.Image, int, bool) {
	pal, colorIdx, exceeds256 := collectCanvasPalette(c, lay)
	if !exceeds256 {
		return renderSquarePaletted(c, lay, pal, colorIdx), len(pal), false
	}
	return renderSquareNRGBA(c, lay), 0, true
}

func collectCanvasPalette(c *ansi.Canvas, lay resolvedLayout) (color.Palette, map[[3]uint8]uint8, bool) {
	colorIdx := make(map[[3]uint8]uint8, 32)
	pal := make(color.Palette, 0, 32)
	add := func(rgb [3]uint8) bool {
		if _, ok := colorIdx[rgb]; ok {
			return true
		}
		if len(pal) >= 256 {
			return false
		}
		colorIdx[rgb] = uint8(len(pal))
		pal = append(pal, color.RGBA{R: rgb[0], G: rgb[1], B: rgb[2], A: 0xFF})
		return true
	}

	if lay.pad > 0 {
		add(lay.bg)
	}
	for y := 0; y < c.Height; y++ {
		row := c.Row(y)
		for x := 0; x < len(row); x++ {
			cell := row[x]
			if !add(cell.BG.RGBArray()) {
				return nil, nil, true
			}
			hideFG := lay.blinkOff && !c.ICEColors && cell.Blink
			if !hideFG && (cell.Underline || !isFontGlyphBlank(resolveGlyph(cell, lay.fnt), lay.fnt)) {
				if !add(cell.FG.RGBArray()) {
					return nil, nil, true
				}
			}
		}
	}
	// Guarantee non-empty palette even on degenerate inputs.
	if len(pal) == 0 {
		add(lay.bg)
	}
	return pal, colorIdx, false
}

func renderSquarePaletted(c *ansi.Canvas, lay resolvedLayout, pal color.Palette, colorIdx map[[3]uint8]uint8) *image.Paletted {
	img := image.NewPaletted(image.Rect(0, 0, lay.outW, lay.outH), pal)

	if lay.pad > 0 {
		bgIdx := colorIdx[lay.bg]
		if bgIdx != 0 {
			for i := range img.Pix {
				img.Pix[i] = bgIdx
			}
		}
	}

	nativeRow := make([][3]uint8, lay.nativeW)
	scaledRow := make([]uint8, lay.artW)

	var lastRGB [3]uint8
	var lastIdx uint8
	hasLast := false

	for sy := 0; sy < lay.nativeH; sy++ {
		rasterizeNativeRow(c, lay, sy, nativeRow)

		// Map native pixels to palette indices with horizontal integer scaling.
		if lay.scale == 1 {
			for x := 0; x < lay.nativeW; x++ {
				rgb := nativeRow[x]
				if !hasLast || rgb != lastRGB {
					lastRGB = rgb
					lastIdx = colorIdx[rgb]
					hasLast = true
				}
				scaledRow[x] = lastIdx
			}
		} else {
			dstX := 0
			for x := 0; x < lay.nativeW; x++ {
				rgb := nativeRow[x]
				if !hasLast || rgb != lastRGB {
					lastRGB = rgb
					lastIdx = colorIdx[rgb]
					hasLast = true
				}
				for s := 0; s < lay.scale; s++ {
					scaledRow[dstX] = lastIdx
					dstX++
				}
			}
		}

		baseY := lay.pad + sy*lay.scale
		for s := 0; s < lay.scale; s++ {
			off := (baseY+s)*img.Stride + lay.pad
			copy(img.Pix[off:off+lay.artW], scaledRow)
		}
	}
	return img
}

func renderSquareNRGBA(c *ansi.Canvas, lay resolvedLayout) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, lay.outW, lay.outH))
	fillNRGBA(img, lay.bg)

	nativeRow := make([][3]uint8, lay.nativeW)
	scaledRow := make([]byte, lay.artW*4)

	for sy := 0; sy < lay.nativeH; sy++ {
		rasterizeNativeRow(c, lay, sy, nativeRow)
		expandRowToNRGBA(nativeRow, lay.scale, scaledRow)

		baseY := lay.pad + sy*lay.scale
		for s := 0; s < lay.scale; s++ {
			off := (baseY+s)*img.Stride + lay.pad*4
			copy(img.Pix[off:off+lay.artW*4], scaledRow)
		}
	}
	return img
}

// renderResampledOrScanlined handles vertical-only area resampling (legacy CRT
// 1.20x/1.35x aspect) and/or CRT scanline dimming, automatically emitting a
// compact *image.Paletted when final unique colors <= 256 or lossless *image.NRGBA otherwise.
func renderResampledOrScanlined(c *ansi.Canvas, lay resolvedLayout) (image.Image, int, bool) {
	img := image.NewNRGBA(image.Rect(0, 0, lay.outW, lay.outH))
	fillNRGBA(img, lay.bg)

	colorIdx := make(map[[3]uint8]uint8, 64)
	pal := make(color.Palette, 0, 64)
	exceeds256 := false
	trackColor := func(rgb [3]uint8) {
		if exceeds256 {
			return
		}
		if _, ok := colorIdx[rgb]; ok {
			return
		}
		if len(pal) >= 256 {
			exceeds256 = true
			return
		}
		colorIdx[rgb] = uint8(len(pal))
		pal = append(pal, color.RGBA{R: rgb[0], G: rgb[1], B: rgb[2], A: 0xFF})
	}

	if lay.pad > 0 {
		trackColor(lay.bg)
	}

	var plans []vRowPlan
	if lay.aspect == "legacy" {
		plans = buildVerticalPlans(lay.nativeH, lay.artH)
	}

	// Small rolling cache of rasterized native rows (at most 2-4 rows needed per dy).
	rowCache := make(map[int][][3]uint8, 4)
	getNativeRow := func(sy int) [][3]uint8 {
		if r, ok := rowCache[sy]; ok {
			return r
		}
		r := make([][3]uint8, lay.nativeW)
		rasterizeNativeRow(c, lay, sy, r)
		rowCache[sy] = r
		return r
	}

	blendedRow := make([][3]uint8, lay.nativeW)
	scaledRow := make([]byte, lay.artW*4)

	for dy := 0; dy < lay.artH; dy++ {
		if lay.aspect == "legacy" {
			plan := plans[dy]
			// Evict older cached rows strictly below plan.syStart to keep memory tiny.
			for k := range rowCache {
				if k < plan.syStart {
					delete(rowCache, k)
				}
			}
			blendVerticalRow(plan, getNativeRow, blendedRow)
		} else {
			sy := dy / lay.scale
			for k := range rowCache {
				if k < sy {
					delete(rowCache, k)
				}
			}
			copy(blendedRow, getNativeRow(sy))
		}

		if lay.applyScanlines && (dy&1) == 1 {
			for x := range blendedRow {
				blendedRow[x] = dimScanlineRGB(blendedRow[x])
			}
		}

		if !exceeds256 {
			for x := range blendedRow {
				trackColor(blendedRow[x])
				if exceeds256 {
					break
				}
			}
		}

		expandRowToNRGBA(blendedRow, lay.scale, scaledRow)
		off := (lay.pad+dy)*img.Stride + lay.pad*4
		copy(img.Pix[off:off+lay.artW*4], scaledRow)
	}

	if !exceeds256 {
		if len(pal) == 0 {
			trackColor(lay.bg)
		}
		palImg := nrgbaToPaletted(img, pal, colorIdx)
		return palImg, len(pal), false
	}
	return img, 0, true
}

func blendVerticalRow(plan vRowPlan, getNativeRow func(sy int) [][3]uint8, dst [][3]uint8) {
	if len(plan.weights) == 1 {
		copy(dst, getNativeRow(plan.syStart))
		return
	}
	if len(plan.weights) == 2 {
		r0 := getNativeRow(plan.syStart)
		r1 := getNativeRow(plan.syStart + 1)
		w0 := plan.weights[0]
		w1 := plan.weights[1]
		for x := range dst {
			c0 := r0[x]
			c1 := r1[x]
			if c0 == c1 {
				dst[x] = c0
				continue
			}
			dst[x] = [3]uint8{
				uint8(math.Round(float64(c0[0])*w0 + float64(c1[0])*w1)),
				uint8(math.Round(float64(c0[1])*w0 + float64(c1[1])*w1)),
				uint8(math.Round(float64(c0[2])*w0 + float64(c1[2])*w1)),
			}
		}
		return
	}
	rows := make([][][3]uint8, len(plan.weights))
	for i := range plan.weights {
		rows[i] = getNativeRow(plan.syStart + i)
	}
	for x := range dst {
		var rSum, gSum, bSum float64
		for i, w := range plan.weights {
			c := rows[i][x]
			rSum += float64(c[0]) * w
			gSum += float64(c[1]) * w
			bSum += float64(c[2]) * w
		}
		dst[x] = [3]uint8{
			clampUint8(int(math.Round(rSum))),
			clampUint8(int(math.Round(gSum))),
			clampUint8(int(math.Round(bSum))),
		}
	}
}

// dimScanlineRGB applies subtle 25% CRT scanline dimming (0.75x rounded).
func dimScanlineRGB(rgb [3]uint8) [3]uint8 {
	return [3]uint8{
		uint8((int(rgb[0])*3 + 2) / 4),
		uint8((int(rgb[1])*3 + 2) / 4),
		uint8((int(rgb[2])*3 + 2) / 4),
	}
}

// rasterizeNativeRow renders a single 1x native scanline sy of canvas c into dst.
// Cells beyond c.Height (used during incremental baud streaming) render as
// default black background.
func rasterizeNativeRow(c *ansi.Canvas, lay resolvedLayout, sy int, dst [][3]uint8) {
	cy := sy / lay.cellH
	py := sy % lay.cellH

	if cy < 0 || cy >= c.Height {
		black := ansi.VGAPalette[ansi.VGABlack]
		for x := range dst {
			dst[x] = black
		}
		return
	}

	row := c.Row(cy)
	for cx := 0; cx < c.Width; cx++ {
		cell := row[cx]
		// Per canonical ansi.Cell contract, FG and BG are already resolved visual colors
		// (reverse video & conceal have already been applied by pkg/ansi / pkg/bbs).
		fg := cell.FG.RGBArray()
		bg := cell.BG.RGBArray()
		hideFG := lay.blinkOff && !c.ICEColors && cell.Blink

		x0 := cx * lay.cellW
		if hideFG {
			for px := 0; px < lay.cellW; px++ {
				dst[x0+px] = bg
			}
			continue
		}
		if cell.Underline && py == lay.underlineRow {
			for px := 0; px < lay.cellW; px++ {
				dst[x0+px] = fg
			}
			continue
		}

		g := resolveGlyph(cell, lay.fnt)
		rowByte := lay.fnt.RowByte(g, py)
		for px := 0; px < 8; px++ {
			if (rowByte & (0x80 >> uint(px))) != 0 {
				dst[x0+px] = fg
			} else {
				dst[x0+px] = bg
			}
		}
		if lay.cellW == 9 {
			if lay.ninePx && !lay.fnt.Amiga && (g&0xE0) == 0xC0 && (rowByte&1) != 0 {
				dst[x0+8] = fg
			} else {
				dst[x0+8] = bg
			}
		}
	}
}

func isFontGlyphBlank(g byte, fnt *font.Font) bool {
	if g == 0x00 || g == 0x20 || (g == 0xFF && !fnt.Amiga) {
		return true
	}
	return false
}

func resolveGlyph(cell ansi.Cell, fnt *font.Font) byte {
	g := cell.Glyph
	if g == 0 && cell.Rune != 0 && cell.Rune != ' ' {
		if fnt.Amiga {
			if b, ok := cp437.RuneToLatin1(cell.Rune); ok {
				return b
			}
			return cp437.FallbackCP437(cell.Rune)
		}
		if b, ok := cp437.RuneToCP437(cell.Rune); ok {
			return b
		}
		return cp437.FallbackCP437(cell.Rune)
	}
	return g
}

func fillNRGBA(img *image.NRGBA, rgb [3]uint8) {
	pix := img.Pix
	for i := 0; i < len(pix); i += 4 {
		pix[i] = rgb[0]
		pix[i+1] = rgb[1]
		pix[i+2] = rgb[2]
		pix[i+3] = 0xFF
	}
}

func expandRowToNRGBA(nativeRow [][3]uint8, scale int, dst []byte) {
	off := 0
	if scale == 1 {
		for _, c := range nativeRow {
			dst[off] = c[0]
			dst[off+1] = c[1]
			dst[off+2] = c[2]
			dst[off+3] = 0xFF
			off += 4
		}
		return
	}
	for _, c := range nativeRow {
		for s := 0; s < scale; s++ {
			dst[off] = c[0]
			dst[off+1] = c[1]
			dst[off+2] = c[2]
			dst[off+3] = 0xFF
			off += 4
		}
	}
}

func nrgbaToPaletted(src *image.NRGBA, pal color.Palette, colorIdx map[[3]uint8]uint8) *image.Paletted {
	b := src.Bounds()
	dst := image.NewPaletted(b, pal)
	w, h := b.Dx(), b.Dy()
	var lastRGB [3]uint8
	var lastIdx uint8
	hasLast := false
	for y := 0; y < h; y++ {
		sOff := y * src.Stride
		dOff := y * dst.Stride
		for x := 0; x < w; x++ {
			rgb := [3]uint8{src.Pix[sOff], src.Pix[sOff+1], src.Pix[sOff+2]}
			if !hasLast || rgb != lastRGB {
				lastRGB = rgb
				lastIdx = colorIdx[rgb]
				hasLast = true
			}
			dst.Pix[dOff+x] = lastIdx
			sOff += 4
		}
	}
	return dst
}

func clampUint8(v int) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}
