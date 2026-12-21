package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/mattermost"
	"github.com/jstillwa/ansi_engine/pkg/render"
	"github.com/jstillwa/ansi_engine/pkg/slack"
)

func cmdSend(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var (
		platform  string
		channel   string
		threadTS  string
		rootID    string
		mode      string
		autoJoin  bool
		snippet   bool
		username  string
		iconEmoji string
		iconURL   string
		dryRun    bool
		mediaOut  string
		title     string
		footer    string
		pFlags    parseInputFlags
		pngFlags  pngRenderFlags
		gifFlags  gifRenderFlags
	)

	fs := newFlagSet("send", stderr, `Usage:
  ansi-engine send <file|-> --platform slack|mattermost [flags]

Delivers rendered ANSI/ASCII/BBS art directly to Slack or Mattermost.
Use --dry-run to inspect the exact HTTP API plan and JSON payloads offline
without making any network requests.

Environment variables:
  Slack:       SLACK_BOT_TOKEN (required for PNG/GIF/snippet uploads) or SLACK_WEBHOOK_URL
  Mattermost:  MATTERMOST_URL + MATTERMOST_TOKEN (required for PNG/GIF uploads) or MATTERMOST_WEBHOOK_URL

Flags:
`)

	fs.StringVar(&platform, "platform", "", "target platform: slack|mattermost (required)")
	fs.StringVar(&channel, "channel", "", "target Slack channel ID or Mattermost channel ID")
	fs.StringVar(&threadTS, "thread", "", "Slack thread_ts to reply inside a thread")
	fs.StringVar(&rootID, "root-id", "", "Mattermost root_id to reply inside a thread")
	fs.StringVar(&mode, "mode", "auto", "delivery mode: auto|image|gif|card|text (plus katex for mattermost)")
	fs.BoolVar(&autoJoin, "auto-join", false, "Slack: call conversations.join and retry on not_in_channel")
	fs.BoolVar(&snippet, "snippet", false, "Slack: attach companion raw CP437 text snippet (<= 1 MiB)")
	fs.StringVar(&username, "username", "", "persona display username override")
	fs.StringVar(&iconEmoji, "icon-emoji", "", "persona icon emoji override (e.g. :pager:)")
	fs.StringVar(&iconURL, "icon-url", "", "persona icon URL override")
	fs.BoolVar(&dryRun, "dry-run", false, "print exact DryRunPlan JSON without touching the network")
	fs.StringVar(&mediaOut, "media-out", "", "optional path to also save rendered PNG/GIF bytes locally")
	fs.StringVar(&title, "title", "", "override artwork title")
	fs.StringVar(&footer, "footer", "", "optional footer text")
	registerParseFlags(fs, &pFlags)
	registerPNGFlags(fs, &pngFlags)
	registerGIFFlags(fs, &gifFlags)
	// Override animate help text to mention 'none' option supported by send.
	if f := fs.Lookup("animate"); f != nil {
		f.Usage = "GIF animation mode: auto|none|blink|baud"
	}

	if err := parseFlagsInterspersed(fs, args); err != nil {
		if isHelpErr(err) {
			return exitOK
		}
		return exitUsage
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "error: send requires exactly one <file> argument (or '-' for stdin)")
		fs.Usage()
		return exitUsage
	}

	plat := strings.ToLower(strings.TrimSpace(platform))
	if plat != "slack" && plat != "mattermost" {
		fmt.Fprintf(stderr, "error: --platform must be 'slack' or 'mattermost' (got %q)\n", platform)
		fs.Usage()
		return exitUsage
	}

	anim := strings.ToLower(strings.TrimSpace(gifFlags.animate))
	if anim != "" && anim != "auto" && anim != "none" && anim != "blink" && anim != "baud" {
		fmt.Fprintf(stderr, "error: unknown --animate %q (want auto, none, blink, or baud)\n", gifFlags.animate)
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

	c, _, err := parseCanvasFromBytes(raw, displayPath, parseOpts)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitErr
	}

	resolvedMode, err := resolvePlatformMode(c, plat, mode, anim, visited["animate"])
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitUsage
	}
	if resolvedMode == "gif" && anim == "none" {
		fmt.Fprintln(stderr, "error: --mode gif cannot be combined with --animate none")
		return exitUsage
	}

	pngOpts := buildPNGOptions(pngFlags, visited)
	gifOpts := buildGIFOptions(pngOpts, gifFlags)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	switch plat {
	case "slack":
		return executeSendSlack(ctx, sendSlackParams{
			canvas:    c,
			rawANSI:   raw,
			parseOpts: parseOpts,
			inputPath: displayPath,
			mode:      resolvedMode,
			animate:   anim,
			pngOpts:   pngOpts,
			gifOpts:   gifOpts,
			channel:   channel,
			threadTS:  threadTS,
			autoJoin:  autoJoin,
			snippet:   snippet,
			username:  username,
			iconEmoji: iconEmoji,
			iconURL:   iconURL,
			title:     title,
			footer:    footer,
			dryRun:    dryRun,
			mediaOut:  mediaOut,
		}, stdout, stderr)
	case "mattermost":
		return executeSendMattermost(ctx, sendMattermostParams{
			canvas:    c,
			rawANSI:   raw,
			parseOpts: parseOpts,
			inputPath: displayPath,
			mode:      resolvedMode,
			animate:   anim,
			pngOpts:   pngOpts,
			gifOpts:   gifOpts,
			channel:   channel,
			rootID:    rootID,
			username:  username,
			iconEmoji: iconEmoji,
			iconURL:   iconURL,
			title:     title,
			footer:    footer,
			dryRun:    dryRun,
			mediaOut:  mediaOut,
		}, stdout, stderr)
	}
	return exitUsage
}

type sendSlackParams struct {
	canvas    *ansi.Canvas
	rawANSI   []byte
	parseOpts ansi.Options
	inputPath string
	mode      string
	animate   string
	pngOpts   render.PNGOptions
	gifOpts   render.GIFOptions
	channel   string
	threadTS  string
	autoJoin  bool
	snippet   bool
	username  string
	iconEmoji string
	iconURL   string
	title     string
	footer    string
	dryRun    bool
	mediaOut  string
}

func executeSendSlack(ctx context.Context, p sendSlackParams, stdout, stderr io.Writer) int {
	token := strings.TrimSpace(os.Getenv("SLACK_BOT_TOKEN"))
	webhookURL := strings.TrimSpace(os.Getenv("SLACK_WEBHOOK_URL"))
	baseURL := strings.TrimSpace(os.Getenv("SLACK_API_BASE_URL"))

	client := &slack.Client{
		Token:      token,
		WebhookURL: webhookURL,
		BaseURL:    baseURL,
	}

	textRes := render.RenderText(p.canvas, render.DefaultTextOptions())
	msgOpts := slack.MessageOptions{
		Channel:   p.channel,
		ThreadTS:  p.threadTS,
		Title:     p.title,
		Footer:    p.footer,
		Username:  p.username,
		IconEmoji: p.iconEmoji,
		IconURL:   p.iconURL,
	}

	// Media upload paths: image, gif, or standalone text --snippet.
	if p.mode == "image" || p.mode == "gif" || (p.mode == "text" && p.snippet) {
		var (
			data        []byte
			contentType string
			filename    string
			snippetType string
			altText     string
			warnings    []string
		)
		artTitle := defaultTitleFromCanvas(p.canvas, p.inputPath, p.title)

		switch p.mode {
		case "image":
			pngBytes, meta, err := render.RenderPNG(p.canvas, p.pngOpts)
			if err != nil {
				fmt.Fprintf(stderr, "error: render PNG: %v\n", err)
				return exitErr
			}
			data = pngBytes
			contentType = "image/png"
			filename = defaultArtworkFilename(p.inputPath, "png")
			altText = fmt.Sprintf("ANSI artwork: %s (%dx%d)", artTitle, p.canvas.Width, p.canvas.Height)
			msgOpts.MediaFormat = "PNG"
			warnings = append(warnings, meta.Warnings...)

		case "gif":
			gifBytes, meta, kind, err := renderCanvasGIF(p.canvas, p.rawANSI, p.parseOpts, p.animate, p.gifOpts)
			if err != nil {
				fmt.Fprintf(stderr, "error: render GIF: %v\n", err)
				return exitErr
			}
			data = gifBytes
			contentType = "image/gif"
			filename = defaultArtworkFilename(p.inputPath, "gif")
			altText = fmt.Sprintf("Animated ANSI artwork: %s (%dx%d, %d frames)", artTitle, p.canvas.Width, p.canvas.Height, meta.Frames)
			if kind == "blink" {
				msgOpts.MediaFormat = "BLINK GIF"
			} else {
				msgOpts.MediaFormat = "BAUD GIF"
			}
			warnings = append(warnings, meta.Warnings...)

		case "text":
			data = []byte(textRes.Text)
			contentType = "text/plain; charset=utf-8"
			filename = defaultArtworkFilename(p.inputPath, "txt")
			snippetType = "text"
			msgOpts.MediaFormat = "TEXT SNIPPET"
			warnings = append(warnings, textRes.Warnings...)
		}

		if p.mediaOut != "" && (p.mode == "image" || p.mode == "gif") {
			if err := writeOutputBytes(p.mediaOut, data, stdout); err != nil {
				fmt.Fprintf(stderr, "error: write --media-out: %v\n", err)
				return exitErr
			}
		}

		blocks, blkWarnings := slack.BuildMediaBlocks(p.canvas, msgOpts)
		warnings = dedupWarnings(warnings, blkWarnings)

		req := slack.UploadRequest{
			ChannelID:   p.channel,
			ThreadTS:    p.threadTS,
			Filename:    filename,
			Title:       artTitle,
			AltText:     altText,
			Data:        data,
			ContentType: contentType,
			SnippetType: snippetType,
			Blocks:      blocks,
			AutoJoin:    p.autoJoin,
		}
		if p.snippet && (p.mode == "image" || p.mode == "gif") {
			req.CompanionText = textRes.Text
		}

		if p.dryRun {
			plan := client.BuildDryRunPlan(slack.DryRunOptions{
				ChannelID: p.channel,
				Upload:    &req,
				Warnings:  warnings,
			})
			printWarnings(stderr, plan.Warnings)
			return writeDryRunJSON("", plan, stdout, stderr)
		}

		if token == "" {
			if webhookURL != "" {
				fmt.Fprintln(stderr, "error: Slack Incoming Webhooks cannot upload PNG/GIF/snippet files; set SLACK_BOT_TOKEN (with files:write scope) or use --mode card/text")
			} else {
				fmt.Fprintln(stderr, "error: SLACK_BOT_TOKEN environment variable is required to upload media to Slack")
			}
			return exitErr
		}
		if strings.TrimSpace(p.channel) == "" {
			fmt.Fprintln(stderr, "error: --channel <CHANNEL_ID> is required when uploading to Slack (e.g. C0123456789)")
			return exitUsage
		}

		res, err := client.UploadAndShare(ctx, req)
		if err != nil {
			fmt.Fprintf(stderr, "error: Slack upload failed: %v\n", err)
			return exitErr
		}
		printWarnings(stderr, dedupWarnings(warnings, res.Warnings))
		return writeJSONOutput("", res, stdout, stderr)
	}

	// Text or BBS Card message paths (Bot API or Webhook).
	var (
		payload  *slack.MessagePayload
		warnings []string
		err      error
	)
	if p.mode == "card" {
		if p.snippet {
			warnings = append(warnings, "--snippet attaches a file upload and is ignored in --mode card")
		}
		payload, warnings, err = slack.BuildCardMessage(p.canvas, textRes.Text, msgOpts)
	} else {
		payload, warnings, err = slack.BuildTextMessage(p.canvas, textRes.Text, msgOpts)
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: build Slack payload: %v\n", err)
		return exitErr
	}

	if p.dryRun {
		dryOpts := slack.DryRunOptions{
			ChannelID: p.channel,
			Payload:   payload,
			Warnings:  warnings,
		}
		if token == "" && webhookURL != "" {
			dryOpts.WebhookURL = webhookURL
		}
		plan := client.BuildDryRunPlan(dryOpts)
		printWarnings(stderr, plan.Warnings)
		return writeDryRunJSON("", plan, stdout, stderr)
	}

	if token != "" {
		if strings.TrimSpace(p.channel) == "" {
			fmt.Fprintln(stderr, "error: --channel <CHANNEL_ID> is required for Slack chat.postMessage")
			return exitUsage
		}
		res, err := client.PostMessage(ctx, p.channel, payload)
		if err != nil {
			fmt.Fprintf(stderr, "error: Slack chat.postMessage failed: %v\n", err)
			return exitErr
		}
		if res.Warning != "" {
			warnings = append(warnings, "Slack API warning: "+res.Warning)
		}
		printWarnings(stderr, warnings)
		return writeJSONOutput("", res, stdout, stderr)
	}

	if webhookURL != "" {
		if err := client.PostWebhook(ctx, payload); err != nil {
			fmt.Fprintf(stderr, "error: Slack webhook failed: %v\n", err)
			return exitErr
		}
		printWarnings(stderr, warnings)
		return writeJSONOutput("", map[string]any{"ok": true, "transport": "webhook"}, stdout, stderr)
	}

	fmt.Fprintln(stderr, "error: set SLACK_BOT_TOKEN or SLACK_WEBHOOK_URL (or pass --dry-run to inspect offline)")
	return exitErr
}

type sendMattermostParams struct {
	canvas    *ansi.Canvas
	rawANSI   []byte
	parseOpts ansi.Options
	inputPath string
	mode      string
	animate   string
	pngOpts   render.PNGOptions
	gifOpts   render.GIFOptions
	channel   string
	rootID    string
	username  string
	iconEmoji string
	iconURL   string
	title     string
	footer    string
	dryRun    bool
	mediaOut  string
}

func executeSendMattermost(ctx context.Context, p sendMattermostParams, stdout, stderr io.Writer) int {
	baseURL := strings.TrimSpace(os.Getenv("MATTERMOST_URL"))
	token := strings.TrimSpace(os.Getenv("MATTERMOST_TOKEN"))
	webhookURL := strings.TrimSpace(os.Getenv("MATTERMOST_WEBHOOK_URL"))

	client := &mattermost.Client{
		BaseURL:    baseURL,
		Token:      token,
		WebhookURL: webhookURL,
	}

	textRes := render.RenderText(p.canvas, render.DefaultTextOptions())
	postOpts := mattermost.PostOptions{
		ChannelID:         p.channel,
		RootID:            p.rootID,
		Title:             p.title,
		Footer:            p.footer,
		OverrideUsername:  p.username,
		OverrideIconEmoji: p.iconEmoji,
		OverrideIconURL:   p.iconURL,
	}

	// Media upload paths: image or gif.
	if p.mode == "image" || p.mode == "gif" {
		var (
			data      []byte
			filename  string
			mediaInfo mattermost.MediaInfo
			warnings  []string
			planMode  string
		)
		if p.mode == "image" {
			pngBytes, meta, err := render.RenderPNG(p.canvas, p.pngOpts)
			if err != nil {
				fmt.Fprintf(stderr, "error: render PNG: %v\n", err)
				return exitErr
			}
			data = pngBytes
			filename = defaultArtworkFilename(p.inputPath, "png")
			mediaInfo = mattermost.MediaInfo{
				Format:   "png",
				Filename: filename,
				Width:    meta.Width,
				Height:   meta.Height,
				Frames:   1,
				ByteSize: int64(len(pngBytes)),
			}
			warnings = append(warnings, meta.Warnings...)
			planMode = "image"
		} else {
			gifBytes, meta, kind, err := renderCanvasGIF(p.canvas, p.rawANSI, p.parseOpts, p.animate, p.gifOpts)
			if err != nil {
				fmt.Fprintf(stderr, "error: render GIF: %v\n", err)
				return exitErr
			}
			data = gifBytes
			filename = defaultArtworkFilename(p.inputPath, "gif")
			mediaInfo = mattermost.MediaInfo{
				Format:   "gif",
				Filename: filename,
				Width:    meta.Width,
				Height:   meta.Height,
				Frames:   meta.Frames,
				ByteSize: int64(len(gifBytes)),
			}
			warnings = append(warnings, meta.Warnings...)
			planMode = "gif-" + kind
		}

		if p.mediaOut != "" {
			if err := writeOutputBytes(p.mediaOut, data, stdout); err != nil {
				fmt.Fprintf(stderr, "error: write --media-out: %v\n", err)
				return exitErr
			}
		}

		postOpts.IncludeCard = true

		if p.dryRun {
			post, postWarnings, err := mattermost.BuildMediaPost(p.canvas, "<file_id>", mediaInfo, postOpts)
			if err != nil {
				fmt.Fprintf(stderr, "error: build Mattermost media post: %v\n", err)
				return exitErr
			}
			plan := client.BuildDryRunPlan(mattermost.DryRunOptions{
				Mode:      planMode,
				ChannelID: p.channel,
				Filename:  filename,
				Media:     &mediaInfo,
				Posts:     []*mattermost.PostPayload{post},
				Warnings:  dedupWarnings(warnings, postWarnings),
			})
			printWarnings(stderr, plan.Warnings)
			return writeMattermostPlanJSON("", plan, stdout, stderr)
		}

		if baseURL == "" || token == "" {
			if webhookURL != "" {
				fmt.Fprintln(stderr, "error: Mattermost Incoming Webhooks cannot upload PNG/GIF files; set MATTERMOST_URL and MATTERMOST_TOKEN or use --mode card/text/katex")
			} else {
				fmt.Fprintln(stderr, "error: MATTERMOST_URL and MATTERMOST_TOKEN environment variables are required to upload media to Mattermost")
			}
			return exitErr
		}
		if strings.TrimSpace(p.channel) == "" {
			fmt.Fprintln(stderr, "error: --channel <CHANNEL_ID> is required when uploading to Mattermost")
			return exitUsage
		}

		resp, postWarnings, err := client.UploadAndPost(ctx, p.channel, filename, data, p.canvas, mediaInfo, postOpts)
		if err != nil {
			fmt.Fprintf(stderr, "error: Mattermost upload/post failed: %v\n", err)
			return exitErr
		}
		printWarnings(stderr, dedupWarnings(warnings, postWarnings))
		return writeJSONOutput("", resp, stdout, stderr)
	}

	// Text, Card, or KaTeX paths (REST API or Incoming Webhook).
	var (
		posts    []*mattermost.PostPayload
		warnings []string
		err      error
	)
	switch p.mode {
	case "card":
		var post *mattermost.PostPayload
		post, warnings, err = mattermost.BuildCardPost(p.canvas, textRes.Text, postOpts)
		if post != nil {
			posts = []*mattermost.PostPayload{post}
		}
	case "katex":
		var post *mattermost.PostPayload
		post, warnings, err = mattermost.BuildKaTeXPost(p.canvas, postOpts)
		if post != nil {
			posts = []*mattermost.PostPayload{post}
		}
	default: // "text"
		posts, warnings, err = mattermost.BuildTextPosts(p.canvas, textRes.Text, postOpts)
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: build Mattermost post: %v\n", err)
		return exitErr
	}

	useWebhook := (baseURL == "" || token == "") && webhookURL != ""

	if p.dryRun {
		if useWebhook && len(posts) == 1 {
			wp, whWarn, whErr := mattermost.BuildWebhookPayload(posts[0], p.channel)
			if whErr != nil {
				fmt.Fprintf(stderr, "error: build Mattermost webhook payload: %v\n", whErr)
				return exitErr
			}
			plan := client.BuildDryRunPlan(mattermost.DryRunOptions{
				Mode:       p.mode,
				WebhookURL: webhookURL,
				Webhook:    wp,
				Warnings:   dedupWarnings(warnings, whWarn),
			})
			printWarnings(stderr, plan.Warnings)
			return writeMattermostPlanJSON("", plan, stdout, stderr)
		}
		plan := client.BuildDryRunPlan(mattermost.DryRunOptions{
			Mode:      p.mode,
			ChannelID: p.channel,
			Posts:     posts,
			Warnings:  warnings,
		})
		printWarnings(stderr, plan.Warnings)
		return writeMattermostPlanJSON("", plan, stdout, stderr)
	}

	if baseURL != "" && token != "" {
		if strings.TrimSpace(p.channel) == "" {
			fmt.Fprintln(stderr, "error: --channel <CHANNEL_ID> is required for Mattermost POST /api/v4/posts")
			return exitUsage
		}
		responses := make([]*mattermost.PostResponse, 0, len(posts))
		for _, post := range posts {
			resp, err := client.CreatePost(ctx, post)
			if err != nil {
				fmt.Fprintf(stderr, "error: Mattermost CreatePost failed: %v\n", err)
				return exitErr
			}
			responses = append(responses, resp)
		}
		printWarnings(stderr, warnings)
		if len(responses) == 1 {
			return writeJSONOutput("", responses[0], stdout, stderr)
		}
		return writeJSONOutput("", responses, stdout, stderr)
	}

	if webhookURL != "" {
		for _, post := range posts {
			wp, whWarn, whErr := mattermost.BuildWebhookPayload(post, p.channel)
			if whErr != nil {
				fmt.Fprintf(stderr, "error: build Mattermost webhook payload: %v\n", whErr)
				return exitErr
			}
			warnings = dedupWarnings(warnings, whWarn)
			if err := client.PostWebhook(ctx, wp); err != nil {
				fmt.Fprintf(stderr, "error: Mattermost webhook failed: %v\n", err)
				return exitErr
			}
		}
		printWarnings(stderr, warnings)
		return writeJSONOutput("", map[string]any{"ok": true, "transport": "webhook", "posts": len(posts)}, stdout, stderr)
	}

	fmt.Fprintln(stderr, "error: set MATTERMOST_URL + MATTERMOST_TOKEN or MATTERMOST_WEBHOOK_URL (or pass --dry-run to inspect offline)")
	return exitErr
}
