package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/cp437"
	"github.com/jstillwa/ansi_engine/pkg/render"
	"github.com/jstillwa/ansi_engine/pkg/sauce"
)

const (
	exitOK    = 0
	exitErr   = 1
	exitUsage = 2
)

// stringSliceFlag collects repeatable string flags (e.g. --field, --item).
type stringSliceFlag []string

func (s *stringSliceFlag) String() string {
	return strings.Join(*s, ", ")
}

func (s *stringSliceFlag) Set(v string) error {
	*s = append(*s, v)
	return nil
}

type boolFlagger interface {
	IsBoolFlag() bool
}

// parseFlagsInterspersed parses flags even when positional arguments (such as
// <file>) appear before flags, e.g. `ansi-engine inspect file.ans --json`.
func parseFlagsInterspersed(fs *flag.FlagSet, args []string) error {
	var flagArgs []string
	var posArgs []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			posArgs = append(posArgs, args[i+1:]...)
			break
		}
		if len(arg) < 2 || arg[0] != '-' {
			posArgs = append(posArgs, arg)
			continue
		}

		// Strip one or two leading dashes.
		trimmed := arg[1:]
		if strings.HasPrefix(trimmed, "-") {
			trimmed = trimmed[1:]
		}
		if trimmed == "" {
			posArgs = append(posArgs, arg)
			continue
		}

		// Inline --flag=value form.
		if strings.ContainsRune(trimmed, '=') {
			flagArgs = append(flagArgs, arg)
			continue
		}

		f := fs.Lookup(trimmed)
		if f == nil {
			// Let fs.Parse emit standard unknown-flag / help error.
			flagArgs = append(flagArgs, arg)
			continue
		}
		if bf, ok := f.Value.(boolFlagger); ok && bf.IsBoolFlag() {
			flagArgs = append(flagArgs, arg)
			continue
		}
		flagArgs = append(flagArgs, arg)
		if i+1 < len(args) {
			i++
			flagArgs = append(flagArgs, args[i])
		}
	}

	reordered := make([]string, 0, len(flagArgs)+1+len(posArgs))
	reordered = append(reordered, flagArgs...)
	if len(posArgs) > 0 {
		reordered = append(reordered, "--")
		reordered = append(reordered, posArgs...)
	}
	return fs.Parse(reordered)
}

func visitedFlags(fs *flag.FlagSet) map[string]bool {
	visited := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) {
		visited[f.Name] = true
	})
	return visited
}

func newFlagSet(name string, stderr io.Writer, header string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	if header != "" {
		fs.Usage = func() {
			fmt.Fprint(stderr, header)
			fs.PrintDefaults()
		}
	}
	return fs
}

func readInputBytes(path string, stdin io.Reader) ([]byte, string, error) {
	if path == "-" {
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, "", fmt.Errorf("read stdin: %w", err)
		}
		return data, "stdin", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", fmt.Errorf("read %s: %w", path, err)
	}
	return data, path, nil
}

func writeOutputBytes(outPath string, data []byte, stdout io.Writer) error {
	if outPath == "" || outPath == "-" {
		_, err := stdout.Write(data)
		return err
	}
	dir := filepath.Dir(outPath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create output directory %s: %w", dir, err)
		}
	}
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", outPath, err)
	}
	return nil
}

func marshalPrettyJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func printWarnings(stderr io.Writer, warnings []string) {
	seen := make(map[string]struct{}, len(warnings))
	for _, w := range warnings {
		w = strings.TrimSpace(w)
		if w == "" {
			continue
		}
		if _, ok := seen[w]; ok {
			continue
		}
		seen[w] = struct{}{}
		fmt.Fprintf(stderr, "warning: %s\n", w)
	}
}

func dedupWarnings(lists ...[]string) []string {
	var out []string
	seen := make(map[string]struct{})
	for _, list := range lists {
		for _, w := range list {
			w = strings.TrimSpace(w)
			if w == "" {
				continue
			}
			if _, ok := seen[w]; ok {
				continue
			}
			seen[w] = struct{}{}
			out = append(out, w)
		}
	}
	return out
}

func inferInputFormat(path string, override string) string {
	if s := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(override)), "."); s != "" {
		return s
	}
	if path == "" || path == "-" || path == "stdin" {
		return "ans"
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	if ext == "" {
		return "ans"
	}
	return ext
}

type parseInputFlags struct {
	width       int
	ice         bool
	encoding    string
	inputFormat string
}

func registerParseFlags(fs *flag.FlagSet, p *parseInputFlags) {
	fs.IntVar(&p.width, "width", 0, "override canvas column width (0 = auto from SAUCE/format)")
	fs.BoolVar(&p.ice, "ice", false, "force iCE colors (bright backgrounds instead of blink)")
	fs.StringVar(&p.encoding, "encoding", "auto", "character encoding: auto|cp437|utf-8|latin1")
	fs.StringVar(&p.inputFormat, "input-format", "", "input format hint when reading stdin (ans|ascii|asc|nfo|diz)")
}

func buildANSIOptions(path string, p parseInputFlags, visited map[string]bool) (ansi.Options, error) {
	enc, err := cp437.ParseEncoding(p.encoding)
	if err != nil {
		return ansi.Options{}, err
	}
	opts := ansi.Options{
		Width:    p.width,
		Format:   inferInputFormat(path, p.inputFormat),
		Encoding: enc,
	}
	if visited["ice"] {
		if p.ice {
			opts.ICEColors = true
		} else {
			opts.DisableICE = true
		}
	}
	return opts, nil
}

type pngRenderFlags struct {
	font      string
	ninePx    bool
	scale     int
	aspect    string
	scanlines bool
	padding   int
}

func registerPNGFlags(fs *flag.FlagSet, f *pngRenderFlags) {
	fs.StringVar(&f.font, "font", "auto", "bitmap font: auto|vga8x16|vga8x8|topaz")
	fs.BoolVar(&f.ninePx, "9px", false, "enable IBM VGA 9-pixel letter spacing (LGE 0xC0-0xDF)")
	fs.IntVar(&f.scale, "scale", render.DefaultScale, "integer horizontal pixel scale factor (1, 2, ...)")
	fs.StringVar(&f.aspect, "aspect", "auto", "pixel aspect ratio: auto|square|legacy")
	fs.BoolVar(&f.scanlines, "scanlines", false, "apply subtle CRT scanline dimming (requires scale >= 2)")
	fs.IntVar(&f.padding, "padding", render.DefaultPadding, "opaque dark bezel padding in output pixels (0 = none)")
}

func buildPNGOptions(f pngRenderFlags, visited map[string]bool) render.PNGOptions {
	opts := render.DefaultPNGOptions()
	opts.Font = f.font
	if visited["9px"] {
		v := f.ninePx
		opts.NinePixel = &v
	}
	if f.scale > 0 {
		opts.Scale = f.scale
	}
	opts.Aspect = f.aspect
	opts.Scanlines = f.scanlines
	if visited["padding"] && f.padding <= 0 {
		opts.Padding = render.NoPadding
	} else if f.padding < 0 {
		opts.Padding = render.NoPadding
	} else {
		opts.Padding = f.padding
	}
	return opts
}

type gifRenderFlags struct {
	animate   string
	baud      int
	blinkMS   int
	delayCS   int
	holdCS    int
	maxFrames int
	loop      int
}

func registerGIFFlags(fs *flag.FlagSet, g *gifRenderFlags) {
	fs.StringVar(&g.animate, "animate", "auto", "GIF animation mode: auto|blink|baud")
	fs.IntVar(&g.baud, "baud", render.DefaultBaud, "simulated modem speed in bps for baud GIFs")
	fs.IntVar(&g.blinkMS, "blink-ms", render.DefaultBlinkMS, "VGA blink half-cycle duration in milliseconds")
	fs.IntVar(&g.delayCS, "delay-cs", render.DefaultDelayCS, "inter-frame delay in centiseconds (>= 2)")
	fs.IntVar(&g.holdCS, "hold-cs", render.DefaultHoldCS, "final hold frame duration in centiseconds")
	fs.IntVar(&g.maxFrames, "max-frames", render.DefaultMaxFrames, "maximum frame count for baud-rate GIFs")
	fs.IntVar(&g.loop, "loop", 0, "GIF loop count (0 = infinite, -1 = play once)")
}

func buildGIFOptions(pngOpts render.PNGOptions, g gifRenderFlags) render.GIFOptions {
	opts := render.DefaultGIFOptions()
	opts.PNGOptions = pngOpts
	opts.Baud = g.baud
	opts.BlinkMS = g.blinkMS
	opts.DelayCS = g.delayCS
	opts.HoldCS = g.holdCS
	opts.MaxFrames = g.maxFrames
	opts.LoopCount = g.loop
	return opts
}

type mosaicRenderFlags struct {
	mode        string
	maxCols     int
	emojiPrefix string
	noAspect    bool
}

func registerMosaicFlags(fs *flag.FlagSet, m *mosaicRenderFlags) {
	fs.StringVar(&m.mode, "mosaic-mode", "unicode", "mosaic tile mode: unicode|vga-emoji")
	fs.IntVar(&m.maxCols, "max-cols", render.DefaultMosaicMaxCols, "maximum mosaic width in emoji tiles")
	fs.StringVar(&m.emojiPrefix, "emoji-prefix", render.DefaultMosaicEmojiPrefix, "custom emoji shortcode prefix for vga-emoji mode")
	fs.BoolVar(&m.noAspect, "no-aspect", false, "disable 8x16 cell aspect ratio correction")
}

func buildMosaicOptions(m mosaicRenderFlags) (render.MosaicOptions, error) {
	mode, err := render.ParseMosaicMode(m.mode)
	if err != nil {
		return render.MosaicOptions{}, err
	}
	opts := render.DefaultMosaicOptions()
	opts.Mode = mode
	if m.maxCols > 0 {
		opts.MaxCols = m.maxCols
	}
	if m.emojiPrefix != "" {
		opts.EmojiPrefix = m.emojiPrefix
	}
	opts.AspectCorrect = !m.noAspect
	return opts, nil
}

// renderCanvasGIF renders either a 2-frame blink GIF or a simulated baud-rate
// draw-in GIF depending on animate ("auto", "blink", "baud").
// Returns encoded GIF bytes, ImageMeta, chosen kind ("blink" or "baud"), and error.
func renderCanvasGIF(
	c *ansi.Canvas,
	rawANSI []byte,
	parseOpts ansi.Options,
	animate string,
	gifOpts render.GIFOptions,
) ([]byte, render.ImageMeta, string, error) {
	mode := strings.ToLower(strings.TrimSpace(animate))
	if mode == "" || mode == "auto" {
		if c.HasBlinkingCells() && !c.ICEColors {
			mode = "blink"
		} else {
			mode = "baud"
		}
	}

	switch mode {
	case "blink":
		data, meta, err := render.RenderBlinkGIF(c, gifOpts)
		if err != nil {
			return nil, render.ImageMeta{}, "", err
		}
		return data, meta, "blink", nil
	case "baud":
		if len(rawANSI) == 0 {
			rawANSI = ansi.EncodeANSI(c)
		}
		data, meta, err := render.RenderBaudGIF(rawANSI, parseOpts, gifOpts)
		if err != nil {
			return nil, render.ImageMeta{}, "", err
		}
		return data, meta, "baud", nil
	default:
		return nil, render.ImageMeta{}, "", fmt.Errorf("unknown --animate mode %q (want auto, blink, or baud)", animate)
	}
}

// hasCanvasColor reports whether the canvas contains any non-default foreground
// or background colors (beyond standard light gray #AAAAAA on black #000000).
func hasCanvasColor(c *ansi.Canvas) bool {
	if c == nil {
		return false
	}
	defFG := ansi.VGAPalette[ansi.VGALightGray]
	black := ansi.VGAPalette[ansi.VGABlack]
	for i := range c.Cells {
		cell := c.Cells[i]
		if cell.BG.RGBArray() != black {
			return true
		}
		if !cell.IsBlank() && cell.FG.RGBArray() != defFG {
			return true
		}
	}
	return false
}

// hasCP437BoxOrBlock reports whether the canvas uses CP437 box-drawing or block
// element glyphs (U+2500..U+259F).
func hasCP437BoxOrBlock(c *ansi.Canvas) bool {
	if c == nil {
		return false
	}
	for i := range c.Cells {
		r := c.Cells[i].Rune
		if r >= 0x2500 && r <= 0x259F {
			return true
		}
	}
	return false
}

// recommendPlatformMode returns the recommended mode ("gif", "image", or "card")
// and a concise explanation for a parsed canvas on the given platform.
func recommendPlatformMode(c *ansi.Canvas, platform string) (mode string, reason string) {
	if c == nil {
		return "text", "empty canvas"
	}
	if c.HasBlinkingCells() && !c.ICEColors {
		return "gif", "canvas contains VGA blinking cells without iCE colors (2-frame animated blink GIF preserves hardware blink)"
	}
	colored := hasCanvasColor(c)
	boxOrBlock := hasCP437BoxOrBlock(c)

	if colored || c.Format == "ans" || c.Format == "ice" {
		return "image", fmt.Sprintf("colored %s artwork (%dx%d) renders losslessly as 2x palette-indexed PNG (chat platforms do not support raw ANSI colors)", strings.ToUpper(c.Format), c.Width, c.Height)
	}
	if platform == "slack" {
		if c.Width > 60 {
			return "image", fmt.Sprintf("width (%d cols) exceeds Slack thread/mobile safe widths (44-60 cols); PNG prevents wrapping", c.Width)
		}
		if boxOrBlock && c.Width > 44 {
			return "image", fmt.Sprintf("width (%d cols) exceeds Slack mobile width (44 cols) and CP437 box/block glyphs show ~1.47x line-height gaps", c.Width)
		}
		return "card", fmt.Sprintf("compact monochrome %dx%d artwork fits cleanly inside a Slack BBS Styled Card (or PNG for seamless CP437 box lines)", c.Width, c.Height)
	}
	// Mattermost
	if boxOrBlock && c.Height > 30 {
		return "image", fmt.Sprintf("tall CP437 art (%dx%d) triggers Mattermost 600px collapse and 1.5x line-height seams; PNG preserves exact pixels", c.Width, c.Height)
	}
	if c.Width <= 80 && !colored {
		return "card", fmt.Sprintf("compact monochrome %dx%d artwork renders crisply inside a Mattermost ```ascii BBS Card (or PNG for zero-gap CP437 borders)", c.Width, c.Height)
	}
	return "image", fmt.Sprintf("wide %dx%d artwork renders cleanly as lossless PNG (<=1920px untouched preview)", c.Width, c.Height)
}

func colorDepthLabel(c *ansi.Canvas) string {
	if c == nil {
		return "none"
	}
	if c.HasTrueColor() {
		return "24-bit TrueColor"
	}
	if c.Has256Color() {
		return "256-color xterm"
	}
	return "16-color VGA"
}

func defaultArtworkFilename(inputPath string, ext string) string {
	ext = "." + strings.TrimPrefix(ext, ".")
	if inputPath == "" || inputPath == "-" || inputPath == "stdin" {
		return "artwork" + ext
	}
	base := filepath.Base(inputPath)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if stem == "" {
		stem = "artwork"
	}
	return stem + ext
}

func defaultTitleFromCanvas(c *ansi.Canvas, inputPath string, override string) string {
	if s := strings.TrimSpace(override); s != "" {
		return s
	}
	if c != nil && c.Sauce != nil && strings.TrimSpace(c.Sauce.Title) != "" {
		return strings.TrimSpace(c.Sauce.Title)
	}
	if inputPath != "" && inputPath != "-" && inputPath != "stdin" {
		return filepath.Base(inputPath)
	}
	return "ANSI Artwork"
}

func parseCanvasFromBytes(raw []byte, path string, opts ansi.Options) (*ansi.Canvas, *sauce.Record, error) {
	rec, _, err := sauce.Parse(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("parse SAUCE: %w", err)
	}
	c, err := ansi.Parse(raw, opts)
	if err != nil {
		return nil, rec, fmt.Errorf("parse ANSI: %w", err)
	}
	return c, rec, nil
}

func isHelpErr(err error) bool {
	return errors.Is(err, flag.ErrHelp)
}
