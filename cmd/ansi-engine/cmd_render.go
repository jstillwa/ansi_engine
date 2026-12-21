package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/mattermost"
	"github.com/jstillwa/ansi_engine/pkg/render"
	"github.com/jstillwa/ansi_engine/pkg/slack"
)

type canvasOutputSpec struct {
	format          string
	outPath         string
	inputPath       string
	rawANSI         []byte
	parseOpts       ansi.Options
	pngOpts         render.PNGOptions
	gifOpts         render.GIFOptions
	animate         string
	animateExplicit bool
	mosaicOpts      render.MosaicOptions
	mode            string
	channel         string
	mediaOut        string
	title           string
	footer          string
	allowANS        bool
}

func cmdRender(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var (
		format   string
		outPath  string
		pFlags   parseInputFlags
		pngFlags pngRenderFlags
		gifFlags gifRenderFlags
		mosFlags mosaicRenderFlags
		mode     string
		channel  string
		mediaOut string
		title    string
		footer   string
	)

	fs := newFlagSet("render", stderr, `Usage:
  ansi-engine render <file|-> [flags]

Translates .ans/.ascii/.asc/.nfo/.diz files into crisp PNGs, animated blink or
baud-rate GIFs, clean CP437 Unicode text, emoji mosaics, or Slack / Mattermost
JSON payloads (Block Kit, Message Attachments, KaTeX, or offline DryRun plans).

Flags:
`)
	fs.StringVar(&format, "format", "png", "output format: png|gif|text|mosaic|slack|mattermost")
	fs.StringVar(&outPath, "out", "", "output file path (defaults to stdout)")
	registerParseFlags(fs, &pFlags)
	registerPNGFlags(fs, &pngFlags)
	registerGIFFlags(fs, &gifFlags)
	registerMosaicFlags(fs, &mosFlags)
	fs.StringVar(&mode, "mode", "auto", "platform output mode: auto|image|gif|card|text (plus katex for mattermost)")
	fs.StringVar(&channel, "channel", "", "target Slack or Mattermost channel ID for JSON payload")
	fs.StringVar(&mediaOut, "media-out", "", "optional path to write rendered PNG/GIF when format=slack|mattermost")
	fs.StringVar(&title, "title", "", "override artwork title in Slack/Mattermost payloads")
	fs.StringVar(&footer, "footer", "", "optional footer text in Slack/Mattermost payloads")

	if err := parseFlagsInterspersed(fs, args); err != nil {
		if isHelpErr(err) {
			return exitOK
		}
		return exitUsage
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "error: render requires exactly one <file> argument (or '-' for stdin)")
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
	mosaicOpts, err := buildMosaicOptions(mosFlags)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitUsage
	}

	raw, displayPath, err := readInputBytes(inputPath, stdin)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitErr
	}

	c, _, err := parseCanvasFromBytes(raw, displayPath, parseOpts)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitErr
	}

	pngOpts := buildPNGOptions(pngFlags, visited)
	gifOpts := buildGIFOptions(pngOpts, gifFlags)

	spec := canvasOutputSpec{
		format:          format,
		outPath:         outPath,
		inputPath:       displayPath,
		rawANSI:         raw,
		parseOpts:       parseOpts,
		pngOpts:         pngOpts,
		gifOpts:         gifOpts,
		animate:         gifFlags.animate,
		animateExplicit: visited["animate"],
		mosaicOpts:      mosaicOpts,
		mode:            mode,
		channel:         channel,
		mediaOut:        mediaOut,
		title:           title,
		footer:          footer,
		allowANS:        false,
	}
	return writeCanvasInFormat(c, spec, stdout, stderr)
}

func writeCanvasInFormat(c *ansi.Canvas, spec canvasOutputSpec, stdout, stderr io.Writer) int {
	fmtName := strings.ToLower(strings.TrimSpace(spec.format))
	switch fmtName {
	case "ans":
		if !spec.allowANS {
			fmt.Fprintf(stderr, "error: unknown --format %q (want png, gif, text, mosaic, slack, or mattermost)\n", spec.format)
			return exitUsage
		}
		data := ansi.EncodeANSI(c)
		if err := writeOutputBytes(spec.outPath, data, stdout); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return exitErr
		}
		return exitOK

	case "png":
		data, meta, err := render.RenderPNG(c, spec.pngOpts)
		if err != nil {
			fmt.Fprintf(stderr, "error: render PNG: %v\n", err)
			return exitErr
		}
		printWarnings(stderr, meta.Warnings)
		if err := writeOutputBytes(spec.outPath, data, stdout); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return exitErr
		}
		return exitOK

	case "gif":
		data, meta, _, err := renderCanvasGIF(c, spec.rawANSI, spec.parseOpts, spec.animate, spec.gifOpts)
		if err != nil {
			fmt.Fprintf(stderr, "error: render GIF: %v\n", err)
			return exitErr
		}
		printWarnings(stderr, meta.Warnings)
		if err := writeOutputBytes(spec.outPath, data, stdout); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return exitErr
		}
		return exitOK

	case "text":
		res := render.RenderText(c, render.DefaultTextOptions())
		printWarnings(stderr, res.Warnings)
		out := []byte(res.Text + "\n")
		if err := writeOutputBytes(spec.outPath, out, stdout); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return exitErr
		}
		return exitOK

	case "mosaic":
		res := render.RenderMosaic(c, spec.mosaicOpts)
		printWarnings(stderr, res.Warnings)
		out := []byte(res.Text + "\n")
		if err := writeOutputBytes(spec.outPath, out, stdout); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return exitErr
		}
		return exitOK

	case "slack":
		return writeSlackCanvasFormat(c, spec, stdout, stderr)

	case "mattermost":
		return writeMattermostCanvasFormat(c, spec, stdout, stderr)

	default:
		valid := "png, gif, text, mosaic, slack, or mattermost"
		if spec.allowANS {
			valid = "ans, " + valid
		}
		fmt.Fprintf(stderr, "error: unknown --format %q (want %s)\n", spec.format, valid)
		return exitUsage
	}
}

func resolvePlatformMode(c *ansi.Canvas, platform, requestedMode, animate string, animateExplicit bool) (string, error) {
	m := strings.ToLower(strings.TrimSpace(requestedMode))
	anim := strings.ToLower(strings.TrimSpace(animate))

	if m == "" || m == "auto" {
		if animateExplicit && (anim == "blink" || anim == "baud") {
			return "gif", nil
		}
		rec, _ := recommendPlatformMode(c, platform)
		if anim == "none" && rec == "gif" {
			return "image", nil
		}
		return rec, nil
	}

	switch m {
	case "image", "png":
		return "image", nil
	case "gif":
		return "gif", nil
	case "card":
		return "card", nil
	case "text":
		return "text", nil
	case "katex":
		if platform != "mattermost" {
			return "", fmt.Errorf("--mode katex is only supported for Mattermost (not %s)", platform)
		}
		return "katex", nil
	default:
		if platform == "mattermost" {
			return "", fmt.Errorf("unknown Mattermost --mode %q (want auto, image, gif, card, text, or katex)", requestedMode)
		}
		return "", fmt.Errorf("unknown Slack --mode %q (want auto, image, gif, card, or text)", requestedMode)
	}
}

func writeSlackCanvasFormat(c *ansi.Canvas, spec canvasOutputSpec, stdout, stderr io.Writer) int {
	mode, err := resolvePlatformMode(c, "slack", spec.mode, spec.animate, spec.animateExplicit)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitUsage
	}

	msgOpts := slack.MessageOptions{
		Channel: spec.channel,
		Title:   spec.title,
		Footer:  spec.footer,
	}
	textRes := render.RenderText(c, render.DefaultTextOptions())

	switch mode {
	case "text":
		payload, warnings, err := slack.BuildTextMessage(c, textRes.Text, msgOpts)
		if err != nil {
			fmt.Fprintf(stderr, "error: build Slack text message: %v\n", err)
			return exitErr
		}
		printWarnings(stderr, warnings)
		return writeJSONOutput(spec.outPath, payload, stdout, stderr)

	case "card":
		payload, warnings, err := slack.BuildCardMessage(c, textRes.Text, msgOpts)
		if err != nil {
			fmt.Fprintf(stderr, "error: build Slack card message: %v\n", err)
			return exitErr
		}
		printWarnings(stderr, warnings)
		return writeJSONOutput(spec.outPath, payload, stdout, stderr)

	case "image":
		pngBytes, meta, err := render.RenderPNG(c, spec.pngOpts)
		if err != nil {
			fmt.Fprintf(stderr, "error: render PNG: %v\n", err)
			return exitErr
		}
		if spec.mediaOut != "" {
			if err := writeOutputBytes(spec.mediaOut, pngBytes, stdout); err != nil {
				fmt.Fprintf(stderr, "error: write --media-out: %v\n", err)
				return exitErr
			}
		}
		msgOpts.MediaFormat = "PNG"
		blocks, blkWarnings := slack.BuildMediaBlocks(c, msgOpts)
		allWarnings := dedupWarnings(meta.Warnings, blkWarnings)

		filename := defaultArtworkFilename(spec.inputPath, "png")
		if spec.mediaOut != "" {
			filename = defaultArtworkFilename(spec.mediaOut, "png")
		}
		title := defaultTitleFromCanvas(c, spec.inputPath, spec.title)
		plan := slack.BuildDryRunPlan(slack.DryRunOptions{
			ChannelID: spec.channel,
			Upload: &slack.UploadRequest{
				ChannelID:   spec.channel,
				Filename:    filename,
				Title:       title,
				AltText:     fmt.Sprintf("ANSI artwork: %s (%dx%d)", title, c.Width, c.Height),
				Data:        pngBytes,
				ContentType: "image/png",
				Blocks:      blocks,
			},
			Warnings: allWarnings,
		})
		printWarnings(stderr, plan.Warnings)
		return writeDryRunJSON(spec.outPath, plan, stdout, stderr)

	case "gif":
		gifBytes, meta, kind, err := renderCanvasGIF(c, spec.rawANSI, spec.parseOpts, spec.animate, spec.gifOpts)
		if err != nil {
			fmt.Fprintf(stderr, "error: render GIF: %v\n", err)
			return exitErr
		}
		if spec.mediaOut != "" {
			if err := writeOutputBytes(spec.mediaOut, gifBytes, stdout); err != nil {
				fmt.Fprintf(stderr, "error: write --media-out: %v\n", err)
				return exitErr
			}
		}
		if kind == "blink" {
			msgOpts.MediaFormat = "BLINK GIF"
		} else {
			msgOpts.MediaFormat = "BAUD GIF"
		}
		blocks, blkWarnings := slack.BuildMediaBlocks(c, msgOpts)
		allWarnings := dedupWarnings(meta.Warnings, blkWarnings)

		filename := defaultArtworkFilename(spec.inputPath, "gif")
		if spec.mediaOut != "" {
			filename = defaultArtworkFilename(spec.mediaOut, "gif")
		}
		title := defaultTitleFromCanvas(c, spec.inputPath, spec.title)
		plan := slack.BuildDryRunPlan(slack.DryRunOptions{
			ChannelID: spec.channel,
			Upload: &slack.UploadRequest{
				ChannelID:   spec.channel,
				Filename:    filename,
				Title:       title,
				AltText:     fmt.Sprintf("Animated ANSI artwork: %s (%dx%d, %d frames)", title, c.Width, c.Height, meta.Frames),
				Data:        gifBytes,
				ContentType: "image/gif",
				Blocks:      blocks,
			},
			Warnings: allWarnings,
		})
		printWarnings(stderr, plan.Warnings)
		return writeDryRunJSON(spec.outPath, plan, stdout, stderr)
	}
	return exitUsage
}

func writeMattermostCanvasFormat(c *ansi.Canvas, spec canvasOutputSpec, stdout, stderr io.Writer) int {
	mode, err := resolvePlatformMode(c, "mattermost", spec.mode, spec.animate, spec.animateExplicit)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitUsage
	}

	postOpts := mattermost.PostOptions{
		ChannelID: spec.channel,
		Title:     spec.title,
		Footer:    spec.footer,
	}
	textRes := render.RenderText(c, render.DefaultTextOptions())

	switch mode {
	case "text":
		posts, warnings, err := mattermost.BuildTextPosts(c, textRes.Text, postOpts)
		if err != nil {
			fmt.Fprintf(stderr, "error: build Mattermost text post: %v\n", err)
			return exitErr
		}
		printWarnings(stderr, warnings)
		if len(posts) == 1 {
			return writeJSONOutput(spec.outPath, posts[0], stdout, stderr)
		}
		plan := mattermost.BuildDryRunPlan(mattermost.DryRunOptions{
			Mode:      "text",
			ChannelID: spec.channel,
			Posts:     posts,
			Warnings:  warnings,
		})
		return writeMattermostPlanJSON(spec.outPath, plan, stdout, stderr)

	case "card":
		post, warnings, err := mattermost.BuildCardPost(c, textRes.Text, postOpts)
		if err != nil {
			fmt.Fprintf(stderr, "error: build Mattermost card post: %v\n", err)
			return exitErr
		}
		printWarnings(stderr, warnings)
		return writeJSONOutput(spec.outPath, post, stdout, stderr)

	case "katex":
		post, warnings, err := mattermost.BuildKaTeXPost(c, postOpts)
		if err != nil {
			fmt.Fprintf(stderr, "error: build Mattermost KaTeX post: %v\n", err)
			return exitErr
		}
		printWarnings(stderr, warnings)
		return writeJSONOutput(spec.outPath, post, stdout, stderr)

	case "image":
		pngBytes, meta, err := render.RenderPNG(c, spec.pngOpts)
		if err != nil {
			fmt.Fprintf(stderr, "error: render PNG: %v\n", err)
			return exitErr
		}
		if spec.mediaOut != "" {
			if err := writeOutputBytes(spec.mediaOut, pngBytes, stdout); err != nil {
				fmt.Fprintf(stderr, "error: write --media-out: %v\n", err)
				return exitErr
			}
		}
		filename := defaultArtworkFilename(spec.inputPath, "png")
		if spec.mediaOut != "" {
			filename = defaultArtworkFilename(spec.mediaOut, "png")
		}
		mediaInfo := mattermost.MediaInfo{
			Format:   "png",
			Filename: filename,
			Width:    meta.Width,
			Height:   meta.Height,
			Frames:   1,
			ByteSize: int64(len(pngBytes)),
		}
		postOpts.IncludeCard = true
		post, postWarnings, err := mattermost.BuildMediaPost(c, "<file_id>", mediaInfo, postOpts)
		if err != nil {
			fmt.Fprintf(stderr, "error: build Mattermost media post: %v\n", err)
			return exitErr
		}
		allWarnings := dedupWarnings(meta.Warnings, postWarnings)
		plan := mattermost.BuildDryRunPlan(mattermost.DryRunOptions{
			Mode:      "image",
			ChannelID: spec.channel,
			Filename:  filename,
			Media:     &mediaInfo,
			Posts:     []*mattermost.PostPayload{post},
			Warnings:  allWarnings,
		})
		printWarnings(stderr, plan.Warnings)
		return writeMattermostPlanJSON(spec.outPath, plan, stdout, stderr)

	case "gif":
		gifBytes, meta, kind, err := renderCanvasGIF(c, spec.rawANSI, spec.parseOpts, spec.animate, spec.gifOpts)
		if err != nil {
			fmt.Fprintf(stderr, "error: render GIF: %v\n", err)
			return exitErr
		}
		if spec.mediaOut != "" {
			if err := writeOutputBytes(spec.mediaOut, gifBytes, stdout); err != nil {
				fmt.Fprintf(stderr, "error: write --media-out: %v\n", err)
				return exitErr
			}
		}
		filename := defaultArtworkFilename(spec.inputPath, "gif")
		if spec.mediaOut != "" {
			filename = defaultArtworkFilename(spec.mediaOut, "gif")
		}
		mediaInfo := mattermost.MediaInfo{
			Format:   "gif",
			Filename: filename,
			Width:    meta.Width,
			Height:   meta.Height,
			Frames:   meta.Frames,
			ByteSize: int64(len(gifBytes)),
		}
		postOpts.IncludeCard = true
		post, postWarnings, err := mattermost.BuildMediaPost(c, "<file_id>", mediaInfo, postOpts)
		if err != nil {
			fmt.Fprintf(stderr, "error: build Mattermost media post: %v\n", err)
			return exitErr
		}
		allWarnings := dedupWarnings(meta.Warnings, postWarnings)
		plan := mattermost.BuildDryRunPlan(mattermost.DryRunOptions{
			Mode:      "gif-" + kind,
			ChannelID: spec.channel,
			Filename:  filename,
			Media:     &mediaInfo,
			Posts:     []*mattermost.PostPayload{post},
			Warnings:  allWarnings,
		})
		printWarnings(stderr, plan.Warnings)
		return writeMattermostPlanJSON(spec.outPath, plan, stdout, stderr)
	}
	return exitUsage
}

func writeJSONOutput(outPath string, v any, stdout, stderr io.Writer) int {
	out, err := marshalPrettyJSON(v)
	if err != nil {
		fmt.Fprintf(stderr, "error: encode JSON: %v\n", err)
		return exitErr
	}
	if err := writeOutputBytes(outPath, out, stdout); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitErr
	}
	return exitOK
}

func writeDryRunJSON(outPath string, plan *slack.DryRunPlan, stdout, stderr io.Writer) int {
	out, err := plan.JSON()
	if err != nil {
		fmt.Fprintf(stderr, "error: encode DryRunPlan JSON: %v\n", err)
		return exitErr
	}
	out = append(out, '\n')
	if err := writeOutputBytes(outPath, out, stdout); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitErr
	}
	return exitOK
}

func writeMattermostPlanJSON(outPath string, plan *mattermost.DryRunPlan, stdout, stderr io.Writer) int {
	out, err := marshalPrettyJSON(plan)
	if err != nil {
		fmt.Fprintf(stderr, "error: encode DryRunPlan JSON: %v\n", err)
		return exitErr
	}
	if err := writeOutputBytes(outPath, out, stdout); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitErr
	}
	return exitOK
}
