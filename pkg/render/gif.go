package render

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"math"
	"strings"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/sauce"
)

// Default animated GIF parameters and browser/Mattermost guardrails.
const (
	// DefaultBlinkMS is the default half-cycle duration (ms) for VGA blink GIFs.
	DefaultBlinkMS = 450
	// HardwareBlinkMS is the authentic IBM VGA 2.19 Hz half-cycle blink duration (ms).
	HardwareBlinkMS = 230
	// DefaultBaud is the default simulated modem rate (bps, 8N1 = baud/10 bytes/s).
	DefaultBaud = 14400
	// DefaultDelayCS is the default frame delay (centiseconds; 5 cs = 50 ms = 20 FPS).
	DefaultDelayCS = 5
	// MinDelayCS is the minimum safe GIF frame delay (2 cs = 20 ms) so browsers,
	// Electron, Slack, and Mattermost never clamp <2 cs frames up to 10 cs.
	MinDelayCS = 2
	// DefaultHoldCS is the default final hold duration (350 cs = 3.5 seconds).
	DefaultHoldCS = 350
	// DefaultMaxFrames caps baud-rate GIF frame counts for compact uploads.
	DefaultMaxFrames = 180
	// DefaultMaxPixelFrames matches Mattermost's MaxImageResolution (33,177,600)
	// enforced on width * height * frames for animated GIFs.
	DefaultMaxPixelFrames int64 = MattermostMaxImageResolution

	gifMaxDelayCS = 65535
)

// GIFOptions configures animated blink and simulated baud-rate GIF rendering.
type GIFOptions struct {
	PNGOptions
	// BlinkMS is the blink half-cycle duration in milliseconds (default 450;
	// use HardwareBlinkMS = 230 for authentic IBM VGA hardware rate).
	BlinkMS int
	// Baud is the simulated dial-up serial rate in bps (e.g. 2400, 9600,
	// 14400, 28800, 57600; default 14400).
	Baud int
	// DelayCS is the inter-frame delay in centiseconds (default 5, strictly
	// clamped >= MinDelayCS = 2).
	DelayCS int
	// HoldCS is the final completed-frame hold delay in centiseconds (default
	// 350 = 3.5s; negative disables extra hold and uses DelayCS).
	HoldCS int
	// MaxFrames caps the maximum number of animation frames (default 180).
	MaxFrames int
	// LoopCount controls GIF looping: 0 = infinite loop, -1 = play once (no
	// loop), >0 = loop LoopCount+1 times.
	LoopCount int
	// MaxPixelFrames caps width * height * frames (default 33,177,600 to obey
	// Mattermost's MaxImageResolution).
	MaxPixelFrames int64
}

// DefaultGIFOptions returns GIFOptions populated with the canonical defaults.
func DefaultGIFOptions() GIFOptions {
	return GIFOptions{
		PNGOptions:     DefaultPNGOptions(),
		BlinkMS:        DefaultBlinkMS,
		Baud:           DefaultBaud,
		DelayCS:        DefaultDelayCS,
		HoldCS:         DefaultHoldCS,
		MaxFrames:      DefaultMaxFrames,
		LoopCount:      0,
		MaxPixelFrames: DefaultMaxPixelFrames,
	}
}

// gifPalette manages an indexed GIF color table with index 0 = opaque bezel
// background and index 1 = transparent skip pixel (transIdx = 1).
//
// In exact mode, up to 255 distinct opaque colors are recorded losslessly.
// In quantized mode (for TrueColor images exceeding 255 unique opaque colors),
// colors are mapped to a fixed 255-color palette containing the bezel color,
// exact 16-color IBM VGA palette, a 6x6x6 uniform RGB cube, and grayscale steps.
type gifPalette struct {
	palette   color.Palette
	indexMap  map[[3]uint8]uint8
	transIdx  uint8
	quantized bool
	hasLast   bool
	lastRGB   [3]uint8
	lastIdx   uint8
}

const gifTransIdx uint8 = 1

func newGIFPalette(bg [3]uint8, quantized bool) *gifPalette {
	gp := &gifPalette{
		palette:   make(color.Palette, 0, 32),
		indexMap:  make(map[[3]uint8]uint8, 64),
		transIdx:  gifTransIdx,
		quantized: quantized,
	}
	// Index 0: opaque background color (matches gif.GIF.BackgroundIndex = 0).
	gp.palette = append(gp.palette, color.RGBA{R: bg[0], G: bg[1], B: bg[2], A: 0xFF})
	gp.indexMap[bg] = 0
	// Index 1: dedicated transparent skip color for dirty-rect delta frames.
	gp.palette = append(gp.palette, color.Transparent)

	if quantized {
		gp.populateQuantized()
	}
	return gp
}

func (gp *gifPalette) addOpaque(rgb [3]uint8) (uint8, bool) {
	if idx, ok := gp.indexMap[rgb]; ok {
		return idx, true
	}
	if len(gp.palette) >= 256 {
		return 0, false
	}
	idx := uint8(len(gp.palette))
	gp.palette = append(gp.palette, color.RGBA{R: rgb[0], G: rgb[1], B: rgb[2], A: 0xFF})
	gp.indexMap[rgb] = idx
	return idx, true
}

func (gp *gifPalette) populateQuantized() {
	// 1. Exact 16-color IBM VGA palette so VGA artwork mixed with TrueColor stays exact.
	for _, rgb := range ansi.VGAPalette {
		gp.addOpaque(rgb)
	}
	// 2. Uniform 6x6x6 RGB color cube (216 colors, deduplicating entries already present).
	levels := [6]uint8{0, 51, 102, 153, 204, 255}
	for _, r := range levels {
		for _, g := range levels {
			for _, b := range levels {
				gp.addOpaque([3]uint8{r, g, b})
			}
		}
	}
	// 3. Smooth grayscale ramp filling remaining slots up to 256 total entries.
	// Exclude gray levels already present (0, 51, 85, 102, 153, 170, 204, 255).
	graySteps := []uint8{
		10, 20, 30, 40, 61, 71, 80, 92, 112, 122,
		132, 142, 162, 178, 186, 194, 214, 222, 230, 238,
		245, 250, 15, 137, 218,
	}
	for _, v := range graySteps {
		if len(gp.palette) >= 256 {
			break
		}
		gp.addOpaque([3]uint8{v, v, v})
	}
}

// mapColor resolves rgb to a palette index. In exact mode it returns ok=false
// if adding rgb would exceed 255 opaque colors (256 total including transparent).
func (gp *gifPalette) mapColor(rgb [3]uint8) (uint8, bool) {
	if gp.hasLast && rgb == gp.lastRGB {
		return gp.lastIdx, true
	}
	if idx, ok := gp.indexMap[rgb]; ok {
		gp.lastRGB = rgb
		gp.lastIdx = idx
		gp.hasLast = true
		return idx, true
	}
	if !gp.quantized {
		idx, ok := gp.addOpaque(rgb)
		if ok {
			gp.lastRGB = rgb
			gp.lastIdx = idx
			gp.hasLast = true
		}
		return idx, ok
	}
	bestIdx := uint8(0)
	bestDist := int64(1 << 60)
	r0, g0, b0 := int64(rgb[0]), int64(rgb[1]), int64(rgb[2])
	for i, c := range gp.palette {
		if uint8(i) == gp.transIdx {
			continue
		}
		rgba := c.(color.RGBA)
		dr := r0 - int64(rgba.R)
		dg := g0 - int64(rgba.G)
		db := b0 - int64(rgba.B)
		dist := dr*dr + dg*dg + db*db
		if dist < bestDist {
			bestDist = dist
			bestIdx = uint8(i)
			if dist == 0 {
				break
			}
		}
	}
	gp.indexMap[rgb] = bestIdx
	gp.lastRGB = rgb
	gp.lastIdx = bestIdx
	gp.hasLast = true
	return bestIdx, true
}

// RenderBlinkGIF renders a compact 2-frame animated GIF for canvases containing
// VGA blinking cells (c.HasBlinkingCells() && !c.ICEColors).
//
// Frame 0 is the full opaque canvas (blink on, DisposalNone). Frame 1 is a
// minimal dirty bounding-box sub-rectangle covering only the blinking cells
// (blink off, with transparent skip pixels and DisposalPrevious) so frame
// cycling produces zero ghosting.
func RenderBlinkGIF(c *ansi.Canvas, opts GIFOptions) ([]byte, ImageMeta, error) {
	if c == nil {
		return nil, ImageMeta{}, ErrNilCanvas
	}
	if c.Width <= 0 || c.Height <= 0 {
		return nil, ImageMeta{}, ErrEmptyCanvas
	}
	if !c.HasBlinkingCells() || c.ICEColors {
		return nil, ImageMeta{}, ErrNoBlinkingCells
	}

	maxPixelFrames := opts.MaxPixelFrames
	if maxPixelFrames <= 0 {
		maxPixelFrames = DefaultMaxPixelFrames
	}

	pngOpts := opts.PNGOptions
	pngOpts.BlinkOff = false
	lay, err := resolveLayout(c, pngOpts)
	if err != nil {
		return nil, ImageMeta{}, err
	}

	warnings := append([]string(nil), lay.warnings...)

	// Enforce width * height * 2 <= maxPixelFrames, dropping scale toward 1 if needed.
	if int64(lay.outW)*int64(lay.outH)*2 > maxPixelFrames && lay.scale > 1 {
		origScale := lay.scale
		chosen := 1
		for s := lay.scale - 1; s >= 1; s-- {
			tryOpts := pngOpts
			tryOpts.Scale = s
			tryLay, tryErr := resolveLayout(c, tryOpts)
			if tryErr == nil && int64(tryLay.outW)*int64(tryLay.outH)*2 <= maxPixelFrames {
				chosen = s
				break
			}
		}
		pngOpts.Scale = chosen
		lay, err = resolveLayout(c, pngOpts)
		if err != nil {
			return nil, ImageMeta{}, err
		}
		warnings = append([]string(nil), lay.warnings...)
		warnings = append(warnings,
			fmt.Sprintf("scale reduced from %d to %d to fit MaxPixelFrames (%d)", origScale, chosen, maxPixelFrames))
	}

	if int64(lay.outW)*int64(lay.outH)*2 > maxPixelFrames {
		return nil, ImageMeta{}, fmt.Errorf("%w: 2-frame blink GIF %dx%d (%d pixel-frames) exceeds MaxPixelFrames (%d)",
			ErrPixelBudgetExceeded, lay.outW, lay.outH, int64(lay.outW)*int64(lay.outH)*2, maxPixelFrames)
	}

	blinkMS := opts.BlinkMS
	if blinkMS <= 0 {
		blinkMS = DefaultBlinkMS
	}
	delayCS := (blinkMS + 5) / 10
	if delayCS < MinDelayCS {
		delayCS = MinDelayCS
		warnings = append(warnings, fmt.Sprintf("BlinkMS (%d ms) clamped to minimum %d cs (%d ms) for browser/Slack/Mattermost compatibility",
			blinkMS, MinDelayCS, MinDelayCS*10))
	}
	if delayCS > gifMaxDelayCS {
		delayCS = gifMaxDelayCS
	}

	var plans []vRowPlan
	if lay.aspect == "legacy" {
		plans = buildVerticalPlans(lay.nativeH, lay.artH)
	}

	layOn := lay
	layOn.blinkOff = false
	layOff := lay
	layOff.blinkOff = true

	buildBlinkFrames := func(quantized bool) (*gifPalette, []uint8, []uint8, bool) {
		gpal := newGIFPalette(lay.bg, quantized)
		bufOn := make([]uint8, lay.outW*lay.outH)
		bufOff := make([]uint8, lay.outW*lay.outH)
		if renderRowsToIndexed(c, layOn, plans, 0, lay.artH, gpal, bufOn) {
			return nil, nil, nil, true
		}
		if renderRowsToIndexed(c, layOff, plans, 0, lay.artH, gpal, bufOff) {
			return nil, nil, nil, true
		}
		return gpal, bufOn, bufOff, false
	}

	gpal, bufOn, bufOff, overflowed := buildBlinkFrames(false)
	if overflowed {
		gpal, bufOn, bufOff, _ = buildBlinkFrames(true)
		warnings = append(warnings, "exceeded 255 unique colors for GIF; quantized to 255-color VGA+6x6x6+grayscale palette")
	}

	// Copy bufOn so diffToDeltaFrame does not mutate Frame 0's pixel slice.
	scratchPrev := make([]uint8, len(bufOn))
	copy(scratchPrev, bufOn)

	frame1, changed := diffToDeltaFrame(
		scratchPrev, bufOff,
		lay.outW,
		lay.pad, lay.pad+lay.artW,
		lay.pad, lay.pad+lay.artH,
		gpal,
	)
	if !changed {
		return nil, ImageMeta{}, ErrNoBlinkingCells
	}

	frame0 := image.NewPaletted(image.Rect(0, 0, lay.outW, lay.outH), gpal.palette)
	copy(frame0.Pix, bufOn)
	frame1.Palette = gpal.palette

	g := &gif.GIF{
		Image:           []*image.Paletted{frame0, frame1},
		Delay:           []int{delayCS, delayCS},
		Disposal:        []byte{gif.DisposalNone, gif.DisposalPrevious},
		LoopCount:       opts.LoopCount,
		BackgroundIndex: 0,
		Config: image.Config{
			ColorModel: gpal.palette,
			Width:      lay.outW,
			Height:     lay.outH,
		},
	}

	var out bytes.Buffer
	if err := gif.EncodeAll(&out, g); err != nil {
		return nil, ImageMeta{}, fmt.Errorf("render: encode blink gif: %w", err)
	}

	warnings = appendImageDimensionWarnings(warnings, lay.outW, lay.outH, 2)
	meta := ImageMeta{
		Width:            lay.outW,
		Height:           lay.outH,
		Frames:           2,
		PaletteSize:      len(gpal.palette),
		IsTrueColor:      false,
		PixelFrameBudget: int64(lay.outW) * int64(lay.outH) * 2,
		Warnings:         warnings,
	}
	return out.Bytes(), meta, nil
}

// RenderBaudGIF renders a simulated dial-up baud-rate draw-in animated GIF from
// raw ANSI/ASCII bytes.
//
// It pre-parses once to determine final canvas geometry and color requirements,
// drives ansi.NewParser via Feed stepping bytesPerFrame while advancing past
// any in-progress escape sequence (InEscape()), enforces both MaxFrames and
// width * height * frames <= MaxPixelFrames (Mattermost's 33,177,600 cap), and
// emits compact dirty-rect delta frames with DisposalNone ending in a HoldCS frame.
func RenderBaudGIF(rawANSI []byte, parseOpts ansi.Options, opts GIFOptions) ([]byte, ImageMeta, error) {
	finalCanvas, err := ansi.Parse(rawANSI, parseOpts)
	if err != nil {
		return nil, ImageMeta{}, fmt.Errorf("render: parse ansi: %w", err)
	}
	if finalCanvas == nil || finalCanvas.Width <= 0 || finalCanvas.Height <= 0 {
		return nil, ImageMeta{}, ErrEmptyCanvas
	}

	rec, payload, err := sauce.Parse(rawANSI)
	if err != nil {
		return nil, ImageMeta{}, fmt.Errorf("render: parse sauce: %w", err)
	}
	if idx := bytes.IndexByte(payload, sauce.EOFByte); idx >= 0 {
		payload = payload[:idx]
	}

	streamOpts := buildStreamParseOptions(parseOpts, rec, finalCanvas, payload)

	baud := opts.Baud
	if baud <= 0 {
		baud = DefaultBaud
	}

	var warnings []string

	delayCS := opts.DelayCS
	if delayCS <= 0 {
		delayCS = DefaultDelayCS
	} else if delayCS < MinDelayCS {
		warnings = append(warnings,
			fmt.Sprintf("DelayCS (%d) clamped to minimum %d cs so Slack/Mattermost/browsers never clamp to 10 cs",
				delayCS, MinDelayCS))
		delayCS = MinDelayCS
	}
	if delayCS > gifMaxDelayCS {
		delayCS = gifMaxDelayCS
	}

	holdCS := opts.HoldCS
	switch {
	case holdCS == 0:
		holdCS = DefaultHoldCS
	case holdCS < 0:
		holdCS = delayCS
	case holdCS < MinDelayCS:
		warnings = append(warnings,
			fmt.Sprintf("HoldCS (%d) clamped to minimum %d cs", holdCS, MinDelayCS))
		holdCS = MinDelayCS
	}
	if holdCS > gifMaxDelayCS {
		holdCS = gifMaxDelayCS
	}

	maxFrames := opts.MaxFrames
	if maxFrames <= 0 {
		maxFrames = DefaultMaxFrames
	}

	maxPixelFrames := opts.MaxPixelFrames
	if maxPixelFrames <= 0 {
		maxPixelFrames = DefaultMaxPixelFrames
	}

	pngOpts := opts.PNGOptions
	lay, err := resolveLayout(finalCanvas, pngOpts)
	if err != nil {
		return nil, ImageMeta{}, err
	}

	baseBytesPerFrame := (baud / 10) * delayCS / 100
	if baseBytesPerFrame < 1 {
		baseBytesPerFrame = 1
	}

	estFrames := 1
	if len(payload) > 0 {
		estFrames = (len(payload) + baseBytesPerFrame - 1) / baseBytesPerFrame
		if estFrames < 1 {
			estFrames = 1
		}
		if estFrames > maxFrames {
			estFrames = maxFrames
		}
	}

	// If initial scale would exceed MaxPixelFrames for the estimated frame count,
	// step Scale down toward 1 before raising bytesPerFrame so animation stays smooth.
	framePixels := int64(lay.outW) * int64(lay.outH)
	if lay.scale > 1 && framePixels*int64(estFrames) > maxPixelFrames {
		origScale := lay.scale
		chosen := 1
		for s := lay.scale - 1; s >= 1; s-- {
			tryOpts := pngOpts
			tryOpts.Scale = s
			tryLay, tryErr := resolveLayout(finalCanvas, tryOpts)
			if tryErr == nil && int64(tryLay.outW)*int64(tryLay.outH)*int64(estFrames) <= maxPixelFrames {
				chosen = s
				break
			}
		}
		pngOpts.Scale = chosen
		lay, err = resolveLayout(finalCanvas, pngOpts)
		if err != nil {
			return nil, ImageMeta{}, err
		}
		warnings = append(warnings,
			fmt.Sprintf("scale reduced from %d to %d to fit MaxPixelFrames (%d)", origScale, chosen, maxPixelFrames))
	}

	warnings = append(warnings, lay.warnings...)

	framePixels = int64(lay.outW) * int64(lay.outH)
	budgetMaxFrames := int(maxPixelFrames / framePixels)
	if budgetMaxFrames < 1 {
		return nil, ImageMeta{}, fmt.Errorf("%w: single frame %dx%d (%d px) exceeds MaxPixelFrames (%d)",
			ErrPixelBudgetExceeded, lay.outW, lay.outH, framePixels, maxPixelFrames)
	}

	effectiveMaxFrames := maxFrames
	if budgetMaxFrames < effectiveMaxFrames {
		effectiveMaxFrames = budgetMaxFrames
	}

	bytesPerFrame := baseBytesPerFrame
	if len(payload) > 0 {
		minBPF := (len(payload) + effectiveMaxFrames - 1) / effectiveMaxFrames
		if bytesPerFrame < minBPF {
			warnings = append(warnings,
				fmt.Sprintf("bytesPerFrame raised from %d to %d to stay within %d frames and %d pixel-frame budget",
					bytesPerFrame, minBPF, effectiveMaxFrames, maxPixelFrames))
			bytesPerFrame = minBPF
		}
	}

	var plans []vRowPlan
	if lay.aspect == "legacy" {
		plans = buildVerticalPlans(lay.nativeH, lay.artH)
	}

	// Pre-check whether the final canvas already exceeds 255 opaque colors
	// (e.g. 24-bit TrueColor) so we avoid a throwaway exact pass.
	startQuantized := exceeds255FinalColors(finalCanvas, lay, plans)

	g, palSize, overflowed := encodeBaudStream(
		payload, streamOpts, lay, plans,
		bytesPerFrame, delayCS, holdCS, opts.LoopCount,
		startQuantized,
	)
	if overflowed {
		startQuantized = true
		g, palSize, _ = encodeBaudStream(
			payload, streamOpts, lay, plans,
			bytesPerFrame, delayCS, holdCS, opts.LoopCount,
			true,
		)
	}
	if startQuantized {
		warnings = append(warnings, "exceeded 255 unique colors for GIF; quantized to 255-color VGA+6x6x6+grayscale palette")
	}

	var out bytes.Buffer
	if err := gif.EncodeAll(&out, g); err != nil {
		return nil, ImageMeta{}, fmt.Errorf("render: encode baud gif: %w", err)
	}

	frames := len(g.Image)
	warnings = appendImageDimensionWarnings(warnings, lay.outW, lay.outH, frames)
	meta := ImageMeta{
		Width:            lay.outW,
		Height:           lay.outH,
		Frames:           frames,
		PaletteSize:      palSize,
		IsTrueColor:      false,
		PixelFrameBudget: int64(lay.outW) * int64(lay.outH) * int64(frames),
		Warnings:         warnings,
	}
	return out.Bytes(), meta, nil
}

func buildStreamParseOptions(parseOpts ansi.Options, rec *sauce.Record, finalCanvas *ansi.Canvas, payload []byte) ansi.Options {
	s := parseOpts
	if s.Sauce == nil {
		s.Sauce = rec
	}
	s.Format = finalCanvas.Format
	s.Encoding = finalCanvas.Encoding
	s.Width = finalCanvas.Width
	s.FontName = finalCanvas.FontName
	s.NinePixel = finalCanvas.NinePixel
	s.Aspect = finalCanvas.Aspect
	if !s.PlainText && isPlainFormatName(finalCanvas.Format) && !bytes.Contains(payload, []byte{0x1B, '['}) {
		s.PlainText = true
	}
	return s
}

func isPlainFormatName(f string) bool {
	switch strings.ToLower(strings.TrimPrefix(strings.TrimSpace(f), ".")) {
	case "asc", "ascii", "nfo", "diz", "txt":
		return true
	default:
		return false
	}
}

func exceeds255FinalColors(c *ansi.Canvas, lay resolvedLayout, plans []vRowPlan) bool {
	if lay.aspect == "square" && !lay.applyScanlines {
		gpal := newGIFPalette(lay.bg, false)
		for y := 0; y < c.Height; y++ {
			row := c.Row(y)
			for x := 0; x < len(row); x++ {
				cell := row[x]
				if _, ok := gpal.mapColor(cell.BG.RGBArray()); !ok {
					return true
				}
				hideFG := lay.blinkOff && !c.ICEColors && cell.Blink
				if !hideFG && (cell.Underline || !isFontGlyphBlank(resolveGlyph(cell, lay.fnt), lay.fnt)) {
					if _, ok := gpal.mapColor(cell.FG.RGBArray()); !ok {
						return true
					}
				}
			}
		}
		return false
	}

	// For legacy vertical resampling or scanlines, test rendered rows directly.
	gpal := newGIFPalette(lay.bg, false)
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
	blended := make([][3]uint8, lay.nativeW)
	for dy := 0; dy < lay.artH; dy++ {
		if lay.aspect == "legacy" {
			plan := plans[dy]
			for k := range rowCache {
				if k < plan.syStart {
					delete(rowCache, k)
				}
			}
			blendVerticalRow(plan, getNativeRow, blended)
		} else {
			sy := dy / lay.scale
			for k := range rowCache {
				if k < sy {
					delete(rowCache, k)
				}
			}
			copy(blended, getNativeRow(sy))
		}
		if lay.applyScanlines && (dy&1) == 1 {
			for x := range blended {
				blended[x] = dimScanlineRGB(blended[x])
			}
		}
		for _, rgb := range blended {
			if _, ok := gpal.mapColor(rgb); !ok {
				return true
			}
		}
	}
	return false
}

func encodeBaudStream(
	payload []byte,
	streamOpts ansi.Options,
	lay resolvedLayout,
	plans []vRowPlan,
	bytesPerFrame, delayCS, holdCS, loopCount int,
	quantized bool,
) (*gif.GIF, int, bool) {
	gpal := newGIFPalette(lay.bg, quantized)
	p := ansi.NewParser(streamOpts)

	prevBuf := make([]uint8, lay.outW*lay.outH)
	curBuf := make([]uint8, lay.outW*lay.outH)

	var frames []*image.Paletted
	var delays []int
	var disposals []byte

	pos := 0
	for pos < len(payload) && !p.EOF() {
		end := pos + bytesPerFrame
		if end > len(payload) {
			end = len(payload)
		}
		dirty, changed := p.Feed(payload[pos:end])
		pos = end

		// Never split an in-progress ANSI escape sequence or multibyte UTF-8 rune.
		for pos < len(payload) && p.InEscape() && !p.EOF() {
			d2, c2 := p.Feed(payload[pos : pos+1])
			if c2 {
				dirty = dirty.Union(d2)
				changed = true
			}
			pos++
		}

		atEnd := pos >= len(payload) || p.EOF()

		if len(frames) == 0 {
			if !changed && !atEnd {
				continue
			}
			if renderRowsToIndexed(p.Canvas(), lay, plans, 0, lay.artH, gpal, curBuf) {
				return nil, 0, true
			}
			copy(prevBuf, curBuf)
			f0 := image.NewPaletted(image.Rect(0, 0, lay.outW, lay.outH), gpal.palette)
			copy(f0.Pix, curBuf)
			frames = append(frames, f0)
			delays = append(delays, delayCS)
			disposals = append(disposals, gif.DisposalNone)
			continue
		}

		if !changed {
			addFrameDelay(delays, delayCS)
			continue
		}

		dyStart, dyEnd := dirtyCellRowsToArtRows(dirty, lay)
		if dyStart >= dyEnd {
			addFrameDelay(delays, delayCS)
			continue
		}

		if renderRowsToIndexed(p.Canvas(), lay, plans, dyStart, dyEnd, gpal, curBuf) {
			return nil, 0, true
		}

		sub, anyDiff := diffToDeltaFrame(
			prevBuf, curBuf,
			lay.outW,
			lay.pad, lay.pad+lay.artW,
			lay.pad+dyStart, lay.pad+dyEnd,
			gpal,
		)
		if !anyDiff {
			addFrameDelay(delays, delayCS)
			continue
		}

		frames = append(frames, sub)
		delays = append(delays, delayCS)
		disposals = append(disposals, gif.DisposalNone)
	}

	if len(frames) == 0 {
		if renderRowsToIndexed(p.Canvas(), lay, plans, 0, lay.artH, gpal, curBuf) {
			return nil, 0, true
		}
		f0 := image.NewPaletted(image.Rect(0, 0, lay.outW, lay.outH), gpal.palette)
		copy(f0.Pix, curBuf)
		frames = append(frames, f0)
		delays = append(delays, holdCS)
		disposals = append(disposals, gif.DisposalNone)
	} else {
		delays[len(delays)-1] = holdCS
	}

	// Point every frame to the finalized global palette slice so gif.EncodeAll
	// emits a single global color table and zero redundant local color tables.
	for _, f := range frames {
		f.Palette = gpal.palette
	}

	g := &gif.GIF{
		Image:           frames,
		Delay:           delays,
		Disposal:        disposals,
		LoopCount:       loopCount,
		BackgroundIndex: 0,
		Config: image.Config{
			ColorModel: gpal.palette,
			Width:      lay.outW,
			Height:     lay.outH,
		},
	}
	return g, len(gpal.palette), false
}

func addFrameDelay(delays []int, delta int) {
	if len(delays) == 0 {
		return
	}
	last := len(delays) - 1
	delays[last] += delta
	if delays[last] > gifMaxDelayCS {
		delays[last] = gifMaxDelayCS
	}
}

func dirtyCellRowsToArtRows(dirty ansi.Rect, lay resolvedLayout) (dyStart, dyEnd int) {
	if dirty.Empty() {
		return 0, 0
	}
	syMin := dirty.MinY * lay.cellH
	syMax := dirty.MaxY * lay.cellH
	if syMin < 0 {
		syMin = 0
	}
	if syMax > lay.nativeH {
		syMax = lay.nativeH
	}
	if syMin >= syMax {
		return 0, 0
	}

	if lay.aspect == "square" {
		return syMin * lay.scale, syMax * lay.scale
	}

	dyStart = int(math.Floor(float64(syMin)*float64(lay.artH)/float64(lay.nativeH))) - 2
	dyEnd = int(math.Ceil(float64(syMax)*float64(lay.artH)/float64(lay.nativeH))) + 2
	if dyStart < 0 {
		dyStart = 0
	}
	if dyEnd > lay.artH {
		dyEnd = lay.artH
	}
	return dyStart, dyEnd
}

// renderRowsToIndexed renders art rows [dyStart, dyEnd) of canvas c into the
// full-canvas indexed buffer dst (outW x outH). Returns true if gpal overflowed
// 255 opaque colors in exact mode.
func renderRowsToIndexed(
	c *ansi.Canvas,
	lay resolvedLayout,
	plans []vRowPlan,
	dyStart, dyEnd int,
	gpal *gifPalette,
	dst []uint8,
) (overflowed bool) {
	if dyStart < 0 {
		dyStart = 0
	}
	if dyEnd > lay.artH {
		dyEnd = lay.artH
	}
	if dyStart >= dyEnd {
		return false
	}

	// Fast path: square pixels without scanlines.
	if lay.aspect == "square" && !lay.applyScanlines {
		nativeRow := make([][3]uint8, lay.nativeW)
		scaledRow := make([]uint8, lay.artW)

		syStart := dyStart / lay.scale
		syEnd := (dyEnd + lay.scale - 1) / lay.scale
		if syEnd > lay.nativeH {
			syEnd = lay.nativeH
		}

		for sy := syStart; sy < syEnd; sy++ {
			rasterizeNativeRow(c, lay, sy, nativeRow)
			if lay.scale == 1 {
				for x := 0; x < lay.nativeW; x++ {
					idx, ok := gpal.mapColor(nativeRow[x])
					if !ok {
						return true
					}
					scaledRow[x] = idx
				}
			} else {
				dstX := 0
				for x := 0; x < lay.nativeW; x++ {
					idx, ok := gpal.mapColor(nativeRow[x])
					if !ok {
						return true
					}
					for s := 0; s < lay.scale; s++ {
						scaledRow[dstX] = idx
						dstX++
					}
				}
			}

			for s := 0; s < lay.scale; s++ {
				dy := sy*lay.scale + s
				if dy < dyStart || dy >= dyEnd {
					continue
				}
				off := (lay.pad+dy)*lay.outW + lay.pad
				copy(dst[off:off+lay.artW], scaledRow)
			}
		}
		return false
	}

	// General path: legacy vertical area resampling and/or CRT scanlines.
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
	blended := make([][3]uint8, lay.nativeW)
	scaledRow := make([]uint8, lay.artW)

	for dy := dyStart; dy < dyEnd; dy++ {
		if lay.aspect == "legacy" {
			plan := plans[dy]
			for k := range rowCache {
				if k < plan.syStart {
					delete(rowCache, k)
				}
			}
			blendVerticalRow(plan, getNativeRow, blended)
		} else {
			sy := dy / lay.scale
			for k := range rowCache {
				if k < sy {
					delete(rowCache, k)
				}
			}
			copy(blended, getNativeRow(sy))
		}

		if lay.applyScanlines && (dy&1) == 1 {
			for x := range blended {
				blended[x] = dimScanlineRGB(blended[x])
			}
		}

		if lay.scale == 1 {
			for x := 0; x < lay.nativeW; x++ {
				idx, ok := gpal.mapColor(blended[x])
				if !ok {
					return true
				}
				scaledRow[x] = idx
			}
		} else {
			dstX := 0
			for x := 0; x < lay.nativeW; x++ {
				idx, ok := gpal.mapColor(blended[x])
				if !ok {
					return true
				}
				for s := 0; s < lay.scale; s++ {
					scaledRow[dstX] = idx
					dstX++
				}
			}
		}

		off := (lay.pad+dy)*lay.outW + lay.pad
		copy(dst[off:off+lay.artW], scaledRow)
	}
	return false
}

// diffToDeltaFrame computes the tightest bounding box where curBuf differs from
// prevBuf within [xMin, xMax) x [yMin, yMax), emits a sub-rect *image.Paletted
// using gpal.transIdx for unchanged pixels inside that box, and updates prevBuf
// in-place to reflect the new pixels.
func diffToDeltaFrame(
	prevBuf, curBuf []uint8,
	stride int,
	xMin, xMax, yMin, yMax int,
	gpal *gifPalette,
) (*image.Paletted, bool) {
	minX, minY := xMax, yMax
	maxX, maxY := -1, -1

	for y := yMin; y < yMax; y++ {
		rowOff := y * stride
		for x := xMin; x < xMax; x++ {
			if curBuf[rowOff+x] != prevBuf[rowOff+x] {
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}

	if maxX < minX || maxY < minY {
		return nil, false
	}

	rect := image.Rect(minX, minY, maxX+1, maxY+1)
	sub := image.NewPaletted(rect, gpal.palette)
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		rowOff := y * stride
		subOff := (y - rect.Min.Y) * sub.Stride
		for x := rect.Min.X; x < rect.Max.X; x++ {
			cIdx := curBuf[rowOff+x]
			if cIdx == prevBuf[rowOff+x] {
				sub.Pix[subOff+(x-rect.Min.X)] = gpal.transIdx
			} else {
				sub.Pix[subOff+(x-rect.Min.X)] = cIdx
				prevBuf[rowOff+x] = cIdx
			}
		}
	}
	return sub, true
}
