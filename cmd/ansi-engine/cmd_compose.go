package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/bbs"
)

func cmdCompose(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var (
		title      string
		banner     string
		bannerFont string
		body       string
		fieldsRaw  stringSliceFlag
		frameName  string
		shadow     bool
		themeName  string
		width      int
		footer     string
		author     string
		group      string
		blinkMode  bool

		format   string
		outPath  string
		pngFlags pngRenderFlags
		gifFlags gifRenderFlags
		mosFlags mosaicRenderFlags
		mode     string
		channel  string
		mediaOut string
	)

	fs := newFlagSet("compose", stderr, `Usage:
  ansi-engine compose [flags]

Composes styled BBS bulletins and announcements with optional FIGlet banners,
inline BBS color markup (Mystic/Renegade |00-|31, PCBoard @X, Synchronet Ctrl-A),
CP437 frames, DOS drop shadows, aligned metadata fields, and SAUCE records.

Outputs: --format ans|png|gif|text|mosaic|slack|mattermost

Flags:
`)

	fs.StringVar(&title, "title", "", "bulletin title embedded in top frame border")
	fs.StringVar(&banner, "banner", "", "optional FIGlet header banner text")
	fs.StringVar(&bannerFont, "banner-font", "", "FIGlet font: standard|small|slant|banner (empty auto-fits)")
	fs.StringVar(&body, "body", "", "bulletin body text (supports BBS color markup; pass '-' to read from stdin)")
	fs.Var(&fieldsRaw, "field", `key-value metadata field in "Key=Value" format (repeatable)`)
	fs.StringVar(&frameName, "frame", "double", "frame style: single|double|mixed-h|mixed-v|block|none")
	fs.BoolVar(&shadow, "shadow", false, "draw classic DOS drop shadow (within --width)")
	fs.StringVar(&themeName, "theme", "classic-bbs", "VGA theme: classic-bbs|amber|green-crt|ice-blue|cyber")
	fs.IntVar(&width, "width", bbs.DefaultMessageWidth, "canvas width in columns (e.g. 44, 60, 80)")
	fs.StringVar(&footer, "footer", "", "status footer embedded in bottom frame border")
	fs.StringVar(&author, "author", "", "SAUCE author metadata (up to 20 chars)")
	fs.StringVar(&group, "group", "", "SAUCE group metadata (up to 20 chars)")
	fs.BoolVar(&blinkMode, "blink", false, "interpret high-BG markup codes (|24-|31, @X8x-@XFx) as VGA blink instead of iCE bright BG")

	fs.StringVar(&format, "format", "ans", "output format: ans|png|gif|text|mosaic|slack|mattermost")
	fs.StringVar(&outPath, "out", "", "output file path (defaults to stdout)")
	registerPNGFlags(fs, &pngFlags)
	registerGIFFlags(fs, &gifFlags)
	registerMosaicFlags(fs, &mosFlags)
	fs.StringVar(&mode, "mode", "auto", "platform output mode: auto|image|gif|card|text (plus katex for mattermost)")
	fs.StringVar(&channel, "channel", "", "target Slack or Mattermost channel ID for JSON payload")
	fs.StringVar(&mediaOut, "media-out", "", "optional path to write rendered PNG/GIF when format=slack|mattermost")

	if err := parseFlagsInterspersed(fs, args); err != nil {
		if isHelpErr(err) {
			return exitOK
		}
		return exitUsage
	}

	if body == "-" {
		rawBody, err := io.ReadAll(stdin)
		if err != nil {
			fmt.Fprintf(stderr, "error: read --body from stdin: %v\n", err)
			return exitErr
		}
		body = string(rawBody)
	}

	fields, err := parseFields(fieldsRaw)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitUsage
	}

	frame, err := bbs.ParseFrameStyle(frameName)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitUsage
	}

	theme, err := bbs.ThemeNamed(themeName)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitUsage
	}

	mosaicOpts, err := buildMosaicOptions(mosFlags)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return exitUsage
	}

	msgOpts := bbs.MessageOptions{
		Title:      title,
		Banner:     banner,
		BannerFont: bannerFont,
		Body:       body,
		Fields:     fields,
		Footer:     footer,
		Frame:      frame,
		Shadow:     shadow,
		Width:      width,
		Theme:      theme,
		Author:     author,
		Group:      group,
	}
	if blinkMode {
		msgOpts.Markup = &bbs.MarkupOptions{
			DefaultFG: theme.BodyFG,
			DefaultBG: theme.PanelBG,
			BlinkMode: true,
		}
	}

	c, err := bbs.ComposeMessage(msgOpts)
	if err != nil {
		fmt.Fprintf(stderr, "error: compose bulletin: %v\n", err)
		return exitErr
	}

	visited := visitedFlags(fs)
	pngOpts := buildPNGOptions(pngFlags, visited)
	gifOpts := buildGIFOptions(pngOpts, gifFlags)

	var rawANSI []byte
	fmtLower := strings.ToLower(strings.TrimSpace(format))
	if fmtLower == "gif" || fmtLower == "slack" || fmtLower == "mattermost" {
		rawANSI = ansi.EncodeANSI(c)
	}

	stem := "bulletin"
	if s := strings.TrimSpace(title); s != "" {
		stem = sanitizeFilenameStem(s)
	} else if s := strings.TrimSpace(banner); s != "" {
		stem = sanitizeFilenameStem(s)
	}

	spec := canvasOutputSpec{
		format:          format,
		outPath:         outPath,
		inputPath:       stem + ".ans",
		rawANSI:         rawANSI,
		parseOpts:       ansi.Options{Format: "ans", Width: c.Width},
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
		allowANS:        true,
	}
	return writeCanvasInFormat(c, spec, stdout, stderr)
}

func parseFields(raw []string) ([]bbs.Field, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]bbs.Field, 0, len(raw))
	for _, entry := range raw {
		idx := strings.IndexByte(entry, '=')
		if idx <= 0 {
			return nil, fmt.Errorf("invalid --field %q: expected \"Key=Value\"", entry)
		}
		key := strings.TrimSpace(entry[:idx])
		val := strings.TrimSpace(entry[idx+1:])
		if key == "" {
			return nil, fmt.Errorf("invalid --field %q: key cannot be empty", entry)
		}
		out = append(out, bbs.Field{Key: key, Value: val})
	}
	return out, nil
}

func sanitizeFilenameStem(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if r == ' ' || r == '-' || r == '_' || r == '/' {
			if b.Len() > 0 && b.String()[b.Len()-1] != '_' {
				b.WriteByte('_')
			}
		}
		if b.Len() >= 32 {
			break
		}
	}
	stem := strings.Trim(b.String(), "_")
	if stem == "" {
		return "bulletin"
	}
	return stem
}
