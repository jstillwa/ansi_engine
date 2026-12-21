package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/jstillwa/ansi_engine/pkg/font"
	"github.com/jstillwa/ansi_engine/pkg/mattermost"
	"github.com/jstillwa/ansi_engine/pkg/render"
	"github.com/jstillwa/ansi_engine/pkg/slack"
)

type inspectSauceReport struct {
	Present       bool     `json:"present"`
	Version       string   `json:"version,omitempty"`
	Title         string   `json:"title,omitempty"`
	Author        string   `json:"author,omitempty"`
	Group         string   `json:"group,omitempty"`
	Date          string   `json:"date,omitempty"`
	DataType      string   `json:"data_type,omitempty"`
	FileType      string   `json:"file_type,omitempty"`
	Width         int      `json:"width,omitempty"`
	Height        int      `json:"height,omitempty"`
	Font          string   `json:"font,omitempty"`
	NonBlinkICE   bool     `json:"non_blink_ice"`
	LetterSpacing string   `json:"letter_spacing,omitempty"`
	AspectRatio   string   `json:"aspect_ratio,omitempty"`
	Comments      []string `json:"comments,omitempty"`
}

type inspectRecommendation struct {
	Mode   string `json:"mode"`
	Reason string `json:"reason"`
}

type inspectReport struct {
	File              string                `json:"file"`
	Bytes             int                   `json:"bytes"`
	Format            string                `json:"format"`
	Width             int                   `json:"width"`
	Height            int                   `json:"height"`
	ResolvedFont      string                `json:"resolved_font"`
	NativePixelWidth  int                   `json:"native_pixel_width"`
	NativePixelHeight int                   `json:"native_pixel_height"`
	Scale2PixelWidth  int                   `json:"scale2_pixel_width"`
	Scale2PixelHeight int                   `json:"scale2_pixel_height"`
	Encoding          string                `json:"encoding"`
	ColorDepth        string                `json:"color_depth"`
	UniqueColors      int                   `json:"unique_colors"`
	HasColor          bool                  `json:"has_color"`
	ICEColors         bool                  `json:"ice_colors"`
	HasBlinkingCells  bool                  `json:"has_blinking_cells"`
	NinePixel         bool                  `json:"nine_pixel"`
	Aspect            string                `json:"aspect"`
	DominantColorHex  string                `json:"dominant_color_hex"`
	SlackTagColor     string                `json:"slack_tag_color"`
	MaxGIFFramesMM2x  int                   `json:"max_gif_frames_mattermost_2x"`
	Sauce             inspectSauceReport    `json:"sauce"`
	RecommendedSlack  inspectRecommendation `json:"recommended_slack"`
	RecommendedMM     inspectRecommendation `json:"recommended_mattermost"`
	Advisories        []string              `json:"advisories,omitempty"`
}

func cmdInspect(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var (
		jsonOut bool
		pFlags  parseInputFlags
	)

	fs := newFlagSet("inspect", stderr, `Usage:
  ansi-engine inspect <file|-> [flags]

Inspects an .ans/.ascii/.asc/.nfo/.diz file and reports SAUCE metadata, canvas
dimensions, detected encoding, color depth, blinking/iCE flags, dominant VGA
hex color, recommended Slack & Mattermost output modes, and platform advisories.

Flags:
`)
	fs.BoolVar(&jsonOut, "json", false, "output structured JSON report")
	registerParseFlags(fs, &pFlags)

	if err := parseFlagsInterspersed(fs, args); err != nil {
		if isHelpErr(err) {
			return exitOK
		}
		return exitUsage
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "error: inspect requires exactly one <file> argument (or '-' for stdin)")
		fs.Usage()
		return exitUsage
	}

	inputPath := fs.Arg(0)
	visited := visitedFlags(fs)
	parseOpts, err := buildANSIOptions(inputPath, pFlags, visited)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitUsage
	}

	raw, displayPath, err := readInputBytes(inputPath, stdin)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitErr
	}

	c, rec, err := parseCanvasFromBytes(raw, displayPath, parseOpts)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitErr
	}

	fontSpec := strings.TrimSpace(c.FontName)
	if fontSpec == "" && c.Encoding.String() == "latin1" {
		fontSpec = font.NameTopaz8x16
	}
	resolvedFont := font.Resolve(fontSpec)
	cellW := resolvedFont.CellWidth(c.NinePixel)
	cellH := resolvedFont.Height
	nativeW := c.Width * cellW
	nativeH := c.Height * cellH
	scale2W := nativeW*render.DefaultScale + 2*render.DefaultPadding
	scale2H := nativeH*render.DefaultScale + 2*render.DefaultPadding

	domHex := c.DominantColorHex()
	slackMode, slackReason := recommendPlatformMode(c, "slack")
	mmMode, mmReason := recommendPlatformMode(c, "mattermost")

	var advisories []string
	textRes := render.RenderText(c, render.DefaultTextOptions())
	advisories = append(advisories, textRes.Warnings...)
	if c.HasBlinkingCells() && !c.ICEColors {
		advisories = append(advisories, "blinking VGA cells detected (non-iCE): use --format gif --animate blink to preserve hardware blink")
	}
	if hasCP437BoxOrBlock(c) {
		advisories = append(advisories, "CP437 box-drawing/block glyphs detected: Slack (~1.47x) and Mattermost (1.5x) code blocks show horizontal seams; PNG/GIF preserves pixel-perfect connections")
	}
	if c.Width > 0 && c.Height*4 > c.Width*5 {
		advisories = append(advisories, fmt.Sprintf("tall artwork (%dx%d, >2.5:1 aspect) will shrink in Slack inline preview (click to zoom)", c.Width, c.Height))
	}
	if scale2W > mattermost.MaxUntouchedWidth {
		advisories = append(advisories, fmt.Sprintf("2x PNG width (%d px) exceeds Mattermost %d px untouched preview width (use --scale 1 for 1:1 inline preview)", scale2W, mattermost.MaxUntouchedWidth))
	}
	maxMMFrames := mattermost.MaxGIFFrames(scale2W, scale2H)
	if maxMMFrames > 0 && maxMMFrames < render.DefaultMaxFrames {
		advisories = append(advisories, fmt.Sprintf("Mattermost MaxImageResolution (33,177,600) allows at most %d GIF frames at 2x (%dx%d); baud GIFs auto-scale to stay within budget", maxMMFrames, scale2W, scale2H))
	}
	advisories = dedupWarnings(advisories)

	sauceRep := inspectSauceReport{Present: rec != nil}
	if rec != nil {
		sauceRep.Version = rec.Version
		sauceRep.Title = strings.TrimSpace(rec.Title)
		sauceRep.Author = strings.TrimSpace(rec.Author)
		sauceRep.Group = strings.TrimSpace(rec.Group)
		sauceRep.Date = strings.TrimSpace(rec.FormattedDate())
		sauceRep.DataType = rec.DataType.String()
		sauceRep.FileType = rec.FileTypeName()
		sauceRep.Width = rec.Width()
		sauceRep.Height = rec.Height()
		sauceRep.Font = strings.TrimSpace(rec.FontName())
		sauceRep.NonBlinkICE = rec.NonBlink()
		sauceRep.LetterSpacing = rec.LetterSpacing().String()
		sauceRep.AspectRatio = rec.AspectRatio().String()
		if len(rec.Comments) > 0 {
			sauceRep.Comments = append([]string(nil), rec.Comments...)
		}
	}

	report := inspectReport{
		File:              displayPath,
		Bytes:             len(raw),
		Format:            c.Format,
		Width:             c.Width,
		Height:            c.Height,
		ResolvedFont:      resolvedFont.Name,
		NativePixelWidth:  nativeW,
		NativePixelHeight: nativeH,
		Scale2PixelWidth:  scale2W,
		Scale2PixelHeight: scale2H,
		Encoding:          c.Encoding.String(),
		ColorDepth:        colorDepthLabel(c),
		UniqueColors:      len(c.UsedPalette()),
		HasColor:          hasCanvasColor(c),
		ICEColors:         c.ICEColors,
		HasBlinkingCells:  c.HasBlinkingCells(),
		NinePixel:         c.NinePixel,
		Aspect:            c.Aspect,
		DominantColorHex:  domHex,
		SlackTagColor:     slack.TagColorFromHex(domHex),
		MaxGIFFramesMM2x:  maxMMFrames,
		Sauce:             sauceRep,
		RecommendedSlack:  inspectRecommendation{Mode: slackMode, Reason: slackReason},
		RecommendedMM:     inspectRecommendation{Mode: mmMode, Reason: mmReason},
		Advisories:        advisories,
	}

	if jsonOut {
		out, err := marshalPrettyJSON(report)
		if err != nil {
			fmt.Fprintf(stderr, "error: encode JSON: %v\n", err)
			return exitErr
		}
		if _, err := stdout.Write(out); err != nil {
			fmt.Fprintf(stderr, "error: write output: %v\n", err)
			return exitErr
		}
		return exitOK
	}

	printInspectHuman(stdout, report)
	return exitOK
}

func printInspectHuman(w io.Writer, r inspectReport) {
	fmt.Fprintf(w, "File:        %s (%d bytes, format: %s)\n", r.File, r.Bytes, r.Format)
	fmt.Fprintf(w, "Dimensions:  %dx%d cells (%dx%d px native %s; %dx%d px @2x + 12px bezel)\n",
		r.Width, r.Height, r.NativePixelWidth, r.NativePixelHeight, r.ResolvedFont, r.Scale2PixelWidth, r.Scale2PixelHeight)
	fmt.Fprintf(w, "Encoding:    %s\n", r.Encoding)
	fmt.Fprintf(w, "Color Depth: %s (%d unique colors)\n", r.ColorDepth, r.UniqueColors)
	fmt.Fprintf(w, "iCE / Blink: iCE=%v, BlinkingCells=%v, 9px=%v, Aspect=%s\n",
		r.ICEColors, r.HasBlinkingCells, r.NinePixel, r.Aspect)
	fmt.Fprintf(w, "Dominant:    %s (Slack tag color: %s)\n", r.DominantColorHex, r.SlackTagColor)

	fmt.Fprintln(w)
	if !r.Sauce.Present {
		fmt.Fprintln(w, "SAUCE:       (none)")
	} else {
		fmt.Fprintf(w, "SAUCE %s:\n", r.Sauce.Version)
		if r.Sauce.Title != "" {
			fmt.Fprintf(w, "  Title:     %s\n", r.Sauce.Title)
		}
		if r.Sauce.Author != "" {
			fmt.Fprintf(w, "  Author:    %s\n", r.Sauce.Author)
		}
		if r.Sauce.Group != "" {
			fmt.Fprintf(w, "  Group:     %s\n", r.Sauce.Group)
		}
		if r.Sauce.Date != "" {
			fmt.Fprintf(w, "  Date:      %s\n", r.Sauce.Date)
		}
		fmt.Fprintf(w, "  Type:      %s / %s\n", r.Sauce.DataType, r.Sauce.FileType)
		if r.Sauce.Width > 0 || r.Sauce.Height > 0 {
			fmt.Fprintf(w, "  Declared:  %dx%d\n", r.Sauce.Width, r.Sauce.Height)
		}
		if r.Sauce.Font != "" {
			fmt.Fprintf(w, "  Font:      %s\n", r.Sauce.Font)
		}
		fmt.Fprintf(w, "  Flags:     NonBlink(iCE)=%v, LetterSpacing=%s, AspectRatio=%s\n",
			r.Sauce.NonBlinkICE, r.Sauce.LetterSpacing, r.Sauce.AspectRatio)
		if len(r.Sauce.Comments) > 0 {
			fmt.Fprintln(w, "  Comments:")
			for _, cm := range r.Sauce.Comments {
				fmt.Fprintf(w, "    - %s\n", cm)
			}
		}
	}

	fmt.Fprintln(w)
	fmt.Fprintln(w, "Recommendations:")
	fmt.Fprintf(w, "  Slack:      %s — %s\n", r.RecommendedSlack.Mode, r.RecommendedSlack.Reason)
	fmt.Fprintf(w, "  Mattermost: %s — %s\n", r.RecommendedMM.Mode, r.RecommendedMM.Reason)

	if len(r.Advisories) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Advisories:")
		for _, a := range r.Advisories {
			fmt.Fprintf(w, "  * %s\n", a)
		}
	}
}
