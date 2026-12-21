package mattermost

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/sauce"
)

const (
	asciiFenceOpen  = "```" + CodeFenceTag + "\n"
	asciiFenceClose = "\n```"
	latexFenceOpen  = "```" + LatexFenceTag + "\n"
	latexFenceClose = "\n```"
)

// StripANSI removes raw ANSI/VT100 escape sequences (CSI, OSC, 2-byte ESC, and
// stray 0x1B bytes) from s. Mattermost does not parse ANSI escape sequences in
// Markdown or code blocks.
func StripANSI(s string) string {
	cleaned, _ := stripANSI(s)
	return cleaned
}

func stripANSI(s string) (string, bool) {
	if !strings.ContainsRune(s, '\x1b') {
		return s, false
	}
	var b strings.Builder
	b.Grow(len(s))
	n := len(s)
	for i := 0; i < n; {
		if s[i] != '\x1b' {
			b.WriteByte(s[i])
			i++
			continue
		}
		i++ // consume ESC
		if i >= n {
			break
		}
		switch s[i] {
		case '[': // CSI: ESC [ params intermediates final(0x40..0x7E)
			i++
			for i < n && (s[i] < 0x40 || s[i] > 0x7E) {
				i++
			}
			if i < n {
				i++ // consume final byte
			}
		case ']': // OSC: ESC ] ... (BEL or ESC \)
			i++
			for i < n {
				if s[i] == '\x07' {
					i++
					break
				}
				if s[i] == '\x1b' && i+1 < n && s[i+1] == '\\' {
					i += 2
					break
				}
				i++
			}
		default:
			// 2-byte ESC sequence (e.g., ESC 7, ESC 8, ESC c)
			if s[i] >= 0x20 && s[i] <= 0x7E {
				i++
			}
		}
	}
	return b.String(), true
}

func normalizeNewlines(s string) string {
	if !strings.ContainsRune(s, '\r') {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// escapeCodeFenceBody neutralizes any run of 3 or more consecutive backticks
// by inserting a zero-width space (U+200B) every two backticks, guaranteeing
// embedded triple backticks can never prematurely close a ```ascii fence while
// keeping visual monospace alignment unchanged.
func escapeCodeFenceBody(s string) (string, bool) {
	if !strings.Contains(s, "```") {
		return s, false
	}
	var b strings.Builder
	b.Grow(len(s) + 16)
	run := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '`' {
			run++
			continue
		}
		if run > 0 {
			writeEscapedBacktickRun(&b, run)
			run = 0
		}
		b.WriteByte(s[i])
	}
	if run > 0 {
		writeEscapedBacktickRun(&b, run)
	}
	return b.String(), true
}

func writeEscapedBacktickRun(b *strings.Builder, count int) {
	if count < 3 {
		for i := 0; i < count; i++ {
			b.WriteByte('`')
		}
		return
	}
	for i := 0; i < count; i++ {
		if i > 0 && i%2 == 0 {
			b.WriteString("\u200B")
		}
		b.WriteByte('`')
	}
}

func wrapASCIIBlock(escapedBody string) string {
	return asciiFenceOpen + escapedBody + asciiFenceClose
}

// canvasToUnicodeText extracts trimmed plain Unicode lines from an ansi.Canvas
// without depending on pkg/render.
func canvasToUnicodeText(c *ansi.Canvas) string {
	if c == nil || c.Height == 0 || c.Width == 0 {
		return ""
	}
	lines := make([]string, c.Height)
	lastNonEmpty := -1
	for y := 0; y < c.Height; y++ {
		row := c.Row(y)
		var b strings.Builder
		b.Grow(len(row))
		for _, cell := range row {
			r := cell.Rune
			if r == 0 {
				r = ' '
			}
			b.WriteRune(r)
		}
		line := strings.TrimRight(b.String(), " ")
		lines[y] = line
		if line != "" {
			lastNonEmpty = y
		}
	}
	if lastNonEmpty < 0 {
		return ""
	}
	return strings.Join(lines[:lastNonEmpty+1], "\n")
}

func hasCP437BlockOrBoxRunes(s string) bool {
	for _, r := range s {
		// Box Drawing (U+2500..U+257F) and Block Elements (U+2580..U+259F)
		if (r >= 0x2500 && r <= 0x259F) || r == '■' {
			return true
		}
	}
	return false
}

func analyzeTextAdvisories(cleanText string) []string {
	var warnings []string
	lines := strings.Split(cleanText, "\n")
	lineCount := len(lines)
	maxCols := 0
	for _, line := range lines {
		if cols := utf8.RuneCountInString(line); cols > maxCols {
			maxCols = cols
		}
	}
	if lineCount > WebCollapseLines {
		warnings = append(warnings, fmt.Sprintf(
			"post has %d lines (>%d); Mattermost Web/Desktop collapses posts taller than 600px behind 'Show more'",
			lineCount, WebCollapseLines,
		))
	}
	if lineCount > MobileCodePreviewLines {
		warnings = append(warnings, fmt.Sprintf(
			"Mattermost Mobile clips fenced code blocks to %d lines inline (tap to open full %d-line viewer)",
			MobileCodePreviewLines, lineCount,
		))
	}
	if hasCP437BlockOrBoxRunes(cleanText) {
		warnings = append(warnings,
			"CP437 block/box glyphs show ~6.5px vertical gaps in Mattermost code blocks (line-height: 1.5); use PNG media mode for seamless pixel fidelity",
		)
	}
	if maxCols > 80 {
		warnings = append(warnings, fmt.Sprintf(
			"line width is %d columns (>80); Mattermost code blocks will horizontally scroll",
			maxCols,
		))
	}
	return warnings
}

func makeOverrideProps(username, iconURL, iconEmoji string) *PostProps {
	if username == "" && iconURL == "" && iconEmoji == "" {
		return nil
	}
	return &PostProps{
		OverrideUsername:  username,
		OverrideIconURL:   iconURL,
		OverrideIconEmoji: iconEmoji,
	}
}

func validatePropsSize(props *PostProps) error {
	if props == nil {
		return nil
	}
	raw, err := json.Marshal(props)
	if err != nil {
		return fmt.Errorf("mattermost: marshal post props: %w", err)
	}
	if n := utf8.RuneCount(raw); n > MaxPostPropsRunes {
		return fmt.Errorf("%w: %d runes (max %d)", ErrPropsTooLong, n, MaxPostPropsRunes)
	}
	return nil
}

func resolveAccentColor(c *ansi.Canvas, explicit string) string {
	if color := strings.TrimSpace(explicit); color != "" {
		return color
	}
	if c != nil {
		return c.DominantColorHex()
	}
	return DefaultAccentColor
}

// extractSAUCEFields builds structured Mattermost AttachmentFields (Author,
// Group, Font, Date, Dimensions) from a Canvas and its optional SAUCE record.
func extractSAUCEFields(c *ansi.Canvas) []AttachmentField {
	if c == nil {
		return nil
	}
	var fields []AttachmentField
	rec := c.Sauce

	if rec != nil {
		if v := strings.TrimSpace(rec.Author); v != "" {
			fields = append(fields, AttachmentField{Title: "Author", Value: v, Short: true})
		}
		if v := strings.TrimSpace(rec.Group); v != "" {
			fields = append(fields, AttachmentField{Title: "Group", Value: v, Short: true})
		}
	}

	fontName := ""
	if rec != nil && strings.TrimSpace(rec.FontName()) != "" {
		fontName = strings.TrimSpace(rec.FontName())
	} else if strings.TrimSpace(c.FontName) != "" {
		fontName = strings.TrimSpace(c.FontName)
	}
	if fontName != "" {
		fields = append(fields, AttachmentField{Title: "Font", Value: fontName, Short: true})
	}

	if rec != nil {
		if d := strings.TrimSpace(rec.FormattedDate()); d != "" {
			fields = append(fields, AttachmentField{Title: "Date", Value: d, Short: true})
		}
	}

	w, h := c.Width, c.Height
	if w == 0 && rec != nil {
		w = rec.Width()
	}
	if h == 0 && rec != nil {
		h = rec.Height()
	}
	if w > 0 || h > 0 {
		dim := fmt.Sprintf("%dx%d", w, h)
		var tags []string
		if c.ICEColors || (rec != nil && rec.ICEColors()) {
			tags = append(tags, "iCE")
		}
		if c.NinePixel || (rec != nil && rec.LetterSpacing() == sauce.LetterSpacing9px) {
			tags = append(tags, "9px")
		}
		if len(tags) > 0 {
			dim += " (" + strings.Join(tags, ", ") + ")"
		}
		fields = append(fields, AttachmentField{Title: "Dimensions", Value: dim, Short: true})
	}
	return fields
}

// BuildTextPosts wraps Unicode CP437 text in Mattermost-safe ```ascii fenced
// code blocks (NEVER bare ``` or ```text), safely escapes any embedded triple
// backticks, splits cleanly across multiple posts on line boundaries if the
// rune count exceeds MaxPostRunes (16,383), and returns client rendering
// advisories.
func BuildTextPosts(c *ansi.Canvas, text string, opts PostOptions) ([]*PostPayload, []string, error) {
	if text == "" {
		if c == nil {
			return nil, nil, ErrEmptyContent
		}
		text = canvasToUnicodeText(c)
	}

	var warnings []string
	text = normalizeNewlines(text)
	cleaned, stripped := stripANSI(text)
	if stripped {
		warnings = append(warnings, "stripped raw ANSI escape sequences (unsupported by Mattermost)")
	}
	cleaned = strings.TrimSuffix(cleaned, "\n")

	warnings = append(warnings, analyzeTextAdvisories(cleaned)...)

	escaped, hadTripleBackticks := escapeCodeFenceBody(cleaned)
	if hadTripleBackticks {
		warnings = append(warnings, "escaped embedded triple backticks inside ```ascii code fence")
	}

	prefix := ""
	if opts.Message != "" {
		msgClean, msgStripped := stripANSI(normalizeNewlines(opts.Message))
		if msgStripped {
			warnings = append(warnings, "stripped raw ANSI escape sequences from companion message")
		}
		prefix = msgClean + "\n\n"
	}

	fenceOverhead := utf8.RuneCountInString(asciiFenceOpen) + utf8.RuneCountInString(asciiFenceClose)
	firstBudget := MaxPostRunes - utf8.RuneCountInString(prefix) - fenceOverhead
	nextBudget := MaxPostRunes - fenceOverhead
	if firstBudget <= 0 {
		return nil, warnings, fmt.Errorf("%w: companion message leaves no room for fenced code block", ErrPostTooLong)
	}

	chunks := splitFencedChunks(escaped, firstBudget, nextBudget)
	posts := make([]*PostPayload, 0, len(chunks))
	for i, chunk := range chunks {
		msg := wrapASCIIBlock(chunk)
		if i == 0 && prefix != "" {
			msg = prefix + msg
		}
		posts = append(posts, &PostPayload{
			ChannelID: opts.ChannelID,
			RootID:    opts.RootID,
			Message:   msg,
			Props:     makeOverrideProps(opts.OverrideUsername, opts.OverrideIconURL, opts.OverrideIconEmoji),
		})
	}

	if len(posts) > 1 {
		warnings = append(warnings, fmt.Sprintf(
			"content (%d runes) exceeded Mattermost's %d-rune post ceiling and was cleanly split across %d ```%s posts",
			utf8.RuneCountInString(escaped)+fenceOverhead+utf8.RuneCountInString(prefix),
			MaxPostRunes,
			len(posts),
			CodeFenceTag,
		))
	}

	return posts, warnings, nil
}

// splitFencedChunks splits body into chunks whose rune counts fit within
// firstBudget (for chunk 0) and nextBudget (for subsequent chunks), preferring
// line boundaries and falling back to rune boundaries only if a single line
// exceeds the chunk budget.
func splitFencedChunks(body string, firstBudget, nextBudget int) []string {
	if utf8.RuneCountInString(body) <= firstBudget {
		return []string{body}
	}

	lines := strings.Split(body, "\n")
	var chunks []string
	var cur strings.Builder
	curRunes := 0
	budget := firstBudget

	flush := func() {
		chunks = append(chunks, cur.String())
		cur.Reset()
		curRunes = 0
		budget = nextBudget
	}

	for _, line := range lines {
		lineRunes := utf8.RuneCountInString(line)

		// If the line fits in the current chunk (including leading '\n' if non-empty):
		sep := 0
		if curRunes > 0 {
			sep = 1
		}
		if curRunes+sep+lineRunes <= budget {
			if sep == 1 {
				cur.WriteByte('\n')
			}
			cur.WriteString(line)
			curRunes += sep + lineRunes
			continue
		}

		// Flush current chunk if it already has content.
		if curRunes > 0 {
			flush()
		}

		// If the line fits inside a fresh chunk, place it there.
		if lineRunes <= budget {
			cur.WriteString(line)
			curRunes = lineRunes
			continue
		}

		// Pathological single line exceeding budget: split cleanly on rune boundaries.
		remaining := line
		for len(remaining) > 0 {
			takeRunes := budget
			byteIdx := runeByteOffset(remaining, takeRunes)
			part := remaining[:byteIdx]
			remaining = remaining[byteIdx:]
			cur.WriteString(part)
			curRunes = utf8.RuneCountInString(part)
			if len(remaining) > 0 {
				flush()
			}
		}
	}

	if curRunes > 0 || len(chunks) == 0 {
		chunks = append(chunks, cur.String())
	}
	return chunks
}

func runeByteOffset(s string, maxRunes int) int {
	if maxRunes <= 0 {
		return 0
	}
	count := 0
	for idx := range s {
		if count == maxRunes {
			return idx
		}
		count++
	}
	return len(s)
}

// BuildCardPost constructs a BBS-styled Mattermost Message Attachment card
// (props.attachments) with a hex left-border color derived from
// c.DominantColorHex(), a ```ascii code-fenced body, structured SAUCE fields
// (Author, Group, Font, Date, Dimensions), and optional title/footer.
func BuildCardPost(c *ansi.Canvas, text string, opts PostOptions) (*PostPayload, []string, error) {
	if text == "" {
		if c == nil {
			return nil, nil, ErrEmptyContent
		}
		text = canvasToUnicodeText(c)
	}

	var warnings []string
	text = normalizeNewlines(text)
	cleaned, stripped := stripANSI(text)
	if stripped {
		warnings = append(warnings, "stripped raw ANSI escape sequences (unsupported by Mattermost)")
	}
	cleaned = strings.TrimSuffix(cleaned, "\n")

	warnings = append(warnings, analyzeTextAdvisories(cleaned)...)

	escaped, hadTripleBackticks := escapeCodeFenceBody(cleaned)
	if hadTripleBackticks {
		warnings = append(warnings, "escaped embedded triple backticks inside ```ascii code fence")
	}

	msgClean, msgStripped := stripANSI(normalizeNewlines(opts.Message))
	if msgStripped {
		warnings = append(warnings, "stripped raw ANSI escape sequences from companion message")
	}
	if n := utf8.RuneCountInString(msgClean); n > MaxPostRunes {
		return nil, warnings, fmt.Errorf("%w: companion message is %d runes (max %d)", ErrPostTooLong, n, MaxPostRunes)
	}

	fenced := wrapASCIIBlock(escaped)
	if n := utf8.RuneCountInString(fenced); n > MaxPostRunes {
		warnings = append(warnings, fmt.Sprintf(
			"attachment text is %d runes (>%d post.message cap); stored in props.attachments (limit %d) but may collapse/scroll heavily on clients",
			n, MaxPostRunes, MaxPostPropsRunes,
		))
	}

	title := opts.Title
	if title == "" && c != nil && c.Sauce != nil {
		title = strings.TrimSpace(c.Sauce.Title)
	}

	fallback := title
	if fallback == "" {
		fallback = "ANSI BBS Card"
	}

	var fields []AttachmentField
	if opts.IncludeSAUCE == nil || *opts.IncludeSAUCE {
		fields = extractSAUCEFields(c)
	}

	att := Attachment{
		Fallback:   fallback,
		Color:      resolveAccentColor(c, opts.Color),
		Pretext:    opts.Pretext,
		AuthorName: opts.AuthorName,
		Title:      title,
		TitleLink:  opts.TitleLink,
		Text:       fenced,
		Fields:     fields,
		Footer:     opts.Footer,
	}

	props := &PostProps{
		Attachments:       []Attachment{att},
		OverrideUsername:  opts.OverrideUsername,
		OverrideIconURL:   opts.OverrideIconURL,
		OverrideIconEmoji: opts.OverrideIconEmoji,
	}
	if err := validatePropsSize(props); err != nil {
		return nil, warnings, err
	}

	return &PostPayload{
		ChannelID: opts.ChannelID,
		RootID:    opts.RootID,
		Message:   msgClean,
		Props:     props,
	}, warnings, nil
}

// MaxGIFFrames returns the maximum animation frame count permitted by
// Mattermost's default MaxImageResolution (33,177,600) for a given width and
// height, or 0 if width or height is non-positive.
func MaxGIFFrames(width, height int) int {
	if width <= 0 || height <= 0 {
		return 0
	}
	return int(MaxImageResolution / (int64(width) * int64(height)))
}

// CheckGIFBudget checks Mattermost's hard server GIF limit:
// width * height * frames <= MaxImageResolution (33,177,600).
// It returns the computed pixel-frame product and ErrResolutionExceeded if
// the limit is exceeded.
func CheckGIFBudget(width, height, frames int) (int64, error) {
	if width <= 0 || height <= 0 {
		return 0, nil
	}
	if frames <= 1 {
		frames = 1
	}
	pixelFrames := int64(width) * int64(height) * int64(frames)
	if pixelFrames > MaxImageResolution {
		return pixelFrames, fmt.Errorf(
			"%w: %dx%d x %d frames = %d pixel-frames > %d (max %d frames at %dx%d)",
			ErrResolutionExceeded, width, height, frames, pixelFrames,
			MaxImageResolution, MaxGIFFrames(width, height), width, height,
		)
	}
	return pixelFrames, nil
}

func normalizeMediaFormat(format, filename string) string {
	f := strings.ToLower(strings.TrimSpace(format))
	f = strings.TrimPrefix(f, "image/")
	f = strings.TrimPrefix(f, ".")
	if f == "" && filename != "" {
		f = strings.ToLower(strings.TrimPrefix(filepath.Ext(filename), "."))
	}
	if f == "jpg" {
		return "jpeg"
	}
	if f == "svg+xml" {
		return "svg"
	}
	return f
}

// ValidateMedia validates rendered media against verified Mattermost server
// and client constraints:
//   - Hard error on WebP (static previews re-encode to lossy JPEG; animated WebP
//     degrades to a download pill) unless allowWebP is true (then emits a warning).
//   - Hard error when w * h * frames > MaxImageResolution (33,177,600).
//   - Advisory when Width > MaxUntouchedWidth (1920px).
//   - Advisories for SVG (disabled by default), SingleImageView 700x350 scaling,
//     disproportionate height (>20:1), near-budget GIFs, and >100 MiB files.
func ValidateMedia(info MediaInfo, allowWebP bool) ([]string, error) {
	var warnings []string
	format := normalizeMediaFormat(info.Format, info.Filename)

	switch format {
	case "webp":
		msg := "WebP must be avoided on Mattermost: static WebP previews convert to lossy JPEG (blurring 1px VGA glyphs) and animated WebP degrades to a non-previewable download pill; use lossless PNG or frame-capped GIF"
		if !allowWebP {
			return warnings, fmt.Errorf("%w: %s", ErrUnsupportedFormat, msg)
		}
		warnings = append(warnings, msg)
	case "svg":
		warnings = append(warnings,
			"SVG previews are disabled by default on fresh Mattermost servers (ServiceSettings.EnableSVGs=false); use lossless PNG for reliable inline display",
		)
	}

	if info.Width > 0 && info.Height > 0 {
		frames := info.EffectiveFrames()
		pixelFrames, err := CheckGIFBudget(info.Width, info.Height, frames)
		if err != nil {
			return warnings, err
		}
		if (format == "gif" || frames > 1) && pixelFrames > 30_000_000 {
			warnings = append(warnings, fmt.Sprintf(
				"GIF pixel-frame budget (%d / %d, >90%%) is close to Mattermost's MaxImageResolution cap",
				pixelFrames, MaxImageResolution,
			))
		}
		if info.Width > MaxUntouchedWidth {
			warnings = append(warnings, fmt.Sprintf(
				"image width %dpx exceeds Mattermost's %dpx untouched preview threshold; inline preview will be server-resized",
				info.Width, MaxUntouchedWidth,
			))
		}
		if info.Width > SingleImageMaxWidth || info.Height > SingleImageMaxHeight {
			warnings = append(warnings, fmt.Sprintf(
				"image (%dx%d) exceeds SingleImageView inline bounds (%dx%d); Mattermost scales inline preview proportionally (click for 1:1 lightbox)",
				info.Width, info.Height, SingleImageMaxWidth, SingleImageMaxHeight,
			))
		}
		if info.Height > info.Width*DisproportionateHeightRatio {
			warnings = append(warnings, fmt.Sprintf(
				"image height/width ratio (%d:%d) exceeds Mattermost's %d:1 disproportionate-height threshold; consider slicing tall art across sequential posts",
				info.Height, info.Width, DisproportionateHeightRatio,
			))
		}
	}

	if info.ByteSize > DefaultMaxUploadBytes {
		warnings = append(warnings, fmt.Sprintf(
			"file size (%d bytes) exceeds Mattermost's default 100 MiB upload limit",
			info.ByteSize,
		))
	}

	return warnings, nil
}

// BuildMediaPost constructs a single-image Mattermost post (file_ids: [fileID]
// to activate Mattermost's large SingleImageView) with an optional SAUCE BBS
// metadata card in props.attachments. It validates mediaInfo against Mattermost
// width, GIF pixel-frame resolution, and WebP avoidance constraints.
func BuildMediaPost(c *ansi.Canvas, fileID string, mediaInfo MediaInfo, opts PostOptions) (*PostPayload, []string, error) {
	fileID = strings.TrimSpace(fileID)
	if fileID == "" {
		return nil, nil, ErrEmptyFileID
	}

	warnings, err := ValidateMedia(mediaInfo, opts.AllowWebP)
	if err != nil {
		return nil, warnings, err
	}

	msgClean, msgStripped := stripANSI(normalizeNewlines(opts.Message))
	if msgStripped {
		warnings = append(warnings, "stripped raw ANSI escape sequences from companion message")
	}
	if n := utf8.RuneCountInString(msgClean); n > MaxPostRunes {
		return nil, warnings, fmt.Errorf("%w: companion message is %d runes (max %d)", ErrPostTooLong, n, MaxPostRunes)
	}

	wantCard := opts.IncludeCard ||
		(opts.IncludeSAUCE != nil && *opts.IncludeSAUCE) ||
		opts.Title != "" ||
		opts.Footer != "" ||
		opts.AuthorName != "" ||
		opts.Pretext != ""

	props := makeOverrideProps(opts.OverrideUsername, opts.OverrideIconURL, opts.OverrideIconEmoji)
	if wantCard {
		title := opts.Title
		if title == "" && c != nil && c.Sauce != nil {
			title = strings.TrimSpace(c.Sauce.Title)
		}
		fallback := title
		if fallback == "" {
			fallback = "ANSI Artwork"
		}
		var fields []AttachmentField
		if opts.IncludeSAUCE == nil || *opts.IncludeSAUCE {
			fields = extractSAUCEFields(c)
		}
		att := Attachment{
			Fallback:   fallback,
			Color:      resolveAccentColor(c, opts.Color),
			Pretext:    opts.Pretext,
			AuthorName: opts.AuthorName,
			Title:      title,
			TitleLink:  opts.TitleLink,
			Fields:     fields,
			Footer:     opts.Footer,
		}
		if props == nil {
			props = &PostProps{}
		}
		props.Attachments = []Attachment{att}
		if err := validatePropsSize(props); err != nil {
			return nil, warnings, err
		}
	}

	return &PostPayload{
		ChannelID: opts.ChannelID,
		RootID:    opts.RootID,
		Message:   msgClean,
		FileIDs:   []string{fileID},
		Props:     props,
	}, warnings, nil
}

// BuildKaTeXPost builds an opt-in colored ASCII BBS banner/header post using
// Mattermost's ```latex fenced code block (NEVER $$...$$, which Mattermost
// does not support), emitting literal \textcolor{#HEX}{\texttt{...}} spans and
// \\ line breaks inside \begin{array}{l}...\end{array}.
//
// It strictly checks <= MaxPostRunes (16,383), always warns that server-side
// ServiceSettings.EnableLatex=true is required (off by default on fresh
// Mattermost installs), and warns/replaces CP437 box/block/non-ASCII glyphs
// absent from KaTeX_Typewriter.
func BuildKaTeXPost(c *ansi.Canvas, opts PostOptions) (*PostPayload, []string, error) {
	if c == nil {
		return nil, nil, ErrNilCanvas
	}

	warnings := []string{
		"KaTeX mode requires ServiceSettings.EnableLatex=true on the Mattermost server (disabled by default on fresh installs); otherwise raw LaTeX source is displayed",
	}

	replaceGlyphs := true
	if opts.KaTeXReplaceGlyphs != nil {
		replaceGlyphs = *opts.KaTeXReplaceGlyphs
	}

	// Find last non-blank row (ignore trailing completely blank black rows).
	lastRow := -1
	black := [3]uint8{0, 0, 0}
	hasCellBG := false
	for y := 0; y < c.Height; y++ {
		row := c.Row(y)
		for _, cell := range row {
			if !cell.IsBlank() {
				lastRow = y
			}
			if cell.BG.RGBArray() != black {
				hasCellBG = true
				lastRow = y
			}
		}
	}

	if hasCellBG && opts.KaTeXBackground == "" {
		warnings = append(warnings,
			"per-cell background colors are omitted in KaTeX mode because \\colorbox adds unremovable 3pt padding; set KaTeXBackground for a uniform banner box or use PNG mode",
		)
	}
	if opts.KaTeXBackground != "" {
		warnings = append(warnings,
			"KaTeX \\colorbox applies hardcoded 3pt padding on all sides (\\setlength{\\fboxsep}{0pt} is unsupported in KaTeX)",
		)
	}

	if lastRow < 0 {
		lastRow = 0
	}
	rowCount := lastRow + 1
	if rowCount > MobileLatexPreviewLines {
		warnings = append(warnings, fmt.Sprintf(
			"KaTeX banner has %d lines; Mattermost Mobile uses RaTeX and clips ```latex blocks to %d lines inline",
			rowCount, MobileLatexPreviewLines,
		))
	}

	replacedCount := 0
	unreplacedCount := 0
	latexRows := make([]string, 0, rowCount)

	for y := 0; y < rowCount; y++ {
		row := c.Row(y)
		// Find last visible column on this row.
		lastCol := -1
		for x := len(row) - 1; x >= 0; x-- {
			if !row[x].IsBlank() {
				lastCol = x
				break
			}
		}
		if lastCol < 0 {
			line := `\texttt{\ }`
			if opts.KaTeXBackground != "" {
				line = fmt.Sprintf(`\colorbox{%s}{%s}`, strings.TrimSpace(opts.KaTeXBackground), line)
			}
			latexRows = append(latexRows, line)
			continue
		}

		// Determine first visible cell color so leading spaces merge into the first span.
		firstColor := "#AAAAAA"
		for x := 0; x <= lastCol; x++ {
			if !row[x].IsBlank() {
				firstColor = row[x].FG.Hex()
				break
			}
		}

		type colorRun struct {
			hex  string
			text strings.Builder
		}
		var runs []*colorRun
		cur := &colorRun{hex: firstColor}
		runs = append(runs, cur)

		for x := 0; x <= lastCol; x++ {
			cell := row[x]
			r := cell.Rune
			if r == 0 || r == '\u00A0' {
				r = ' '
			}
			if r < 0x20 || r > 0x7E {
				mapped, changed := cp437ToKaTeXASCII(r)
				if changed {
					if replaceGlyphs {
						r = mapped
						replacedCount++
					} else {
						unreplacedCount++
					}
				}
			}

			if !cell.IsBlank() && r != ' ' {
				fgHex := cell.FG.Hex()
				if fgHex != cur.hex {
					if cur.text.Len() == 0 {
						cur.hex = fgHex
					} else {
						cur = &colorRun{hex: fgHex}
						runs = append(runs, cur)
					}
				}
			}
			writeKaTeXEscapedRune(&cur.text, r)
		}

		var rowBuf strings.Builder
		for _, run := range runs {
			if run.text.Len() == 0 {
				continue
			}
			rowBuf.WriteString(`\textcolor{`)
			rowBuf.WriteString(run.hex)
			rowBuf.WriteString(`}{\texttt{`)
			rowBuf.WriteString(run.text.String())
			rowBuf.WriteString(`}}`)
		}
		line := rowBuf.String()
		if opts.KaTeXBackground != "" {
			line = fmt.Sprintf(`\colorbox{%s}{%s}`, strings.TrimSpace(opts.KaTeXBackground), line)
		}
		latexRows = append(latexRows, line)
	}

	if replacedCount > 0 {
		warnings = append(warnings, fmt.Sprintf(
			"replaced %d CP437/non-ASCII glyph(s) not present in KaTeX_Typewriter with ASCII equivalents to preserve monospace alignment",
			replacedCount,
		))
	} else if unreplacedCount > 0 {
		warnings = append(warnings, fmt.Sprintf(
			"canvas contains %d CP437/non-ASCII glyph(s) absent from KaTeX_Typewriter; OS fallback fonts will misalign columns",
			unreplacedCount,
		))
	}

	lineBreak := ` \\`
	if spacing := strings.TrimSpace(opts.KaTeXRowSpacing); spacing != "" {
		lineBreak = fmt.Sprintf(` \\[%s]`, spacing)
	}

	var body strings.Builder
	body.WriteString(`\begin{array}{l}`)
	body.WriteByte('\n')
	for i, row := range latexRows {
		body.WriteString(row)
		if i < len(latexRows)-1 {
			body.WriteString(lineBreak)
		}
		body.WriteByte('\n')
	}
	body.WriteString(`\end{array}`)

	fenced := latexFenceOpen + body.String() + latexFenceClose
	fullMessage := fenced
	if opts.Message != "" {
		msgClean, msgStripped := stripANSI(normalizeNewlines(opts.Message))
		if msgStripped {
			warnings = append(warnings, "stripped raw ANSI escape sequences from companion message")
		}
		fullMessage = msgClean + "\n\n" + fenced
	}

	if n := utf8.RuneCountInString(fullMessage); n > MaxPostRunes {
		return nil, warnings, fmt.Errorf(
			"%w: KaTeX post is %d runes (max %d); KaTeX is suitable only for short ASCII banners, use PNG media mode for dense ANSI art",
			ErrPostTooLong, n, MaxPostRunes,
		)
	}

	return &PostPayload{
		ChannelID: opts.ChannelID,
		RootID:    opts.RootID,
		Message:   fullMessage,
		Props:     makeOverrideProps(opts.OverrideUsername, opts.OverrideIconURL, opts.OverrideIconEmoji),
	}, warnings, nil
}

// cp437ToKaTeXASCII maps CP437 box-drawing, block, shade, and symbol runes not
// present in KaTeX_Typewriter to clean monospace ASCII approximations.
func cp437ToKaTeXASCII(r rune) (rune, bool) {
	if r >= 0x20 && r <= 0x7E {
		return r, false
	}
	switch r {
	// Horizontal box drawing
	case '─', '━', '┄', '┅', '┈', '┉', '╴', '╶':
		return '-', true
	case '═':
		return '=', true
	// Vertical box drawing
	case '│', '┃', '║', '┆', '┇', '┊', '┋', '╵', '╷':
		return '|', true
	// Block & shade elements
	case '█', '■':
		return '#', true
	case '▓':
		return '@', true
	case '▒':
		return '%', true
	case '░':
		return '.', true
	case '▀':
		return '^', true
	case '▄':
		return '_', true
	case '▌', '▐':
		return '|', true
	// Common CP437 symbols
	case '•', '∙', '·':
		return '*', true
	case '«':
		return '<', true
	case '»':
		return '>', true
	case '→', '►', '▸':
		return '>', true
	case '←', '◄', '◂':
		return '<', true
	case '↑', '▲', '▴':
		return '^', true
	case '↓', '▼', '▾':
		return 'v', true
	case '±':
		return '+', true
	case '×':
		return 'x', true
	case '÷':
		return '/', true
	case '°':
		return 'o', true
	case '☺', '☻':
		return 'O', true
	case '♥', '♦', '♣', '♠':
		return '*', true
	}
	// Remaining Box Drawing corners/junctions (U+2500..U+257F)
	if r >= 0x2500 && r <= 0x257F {
		return '+', true
	}
	// Remaining Block Elements (U+2580..U+259F)
	if r >= 0x2580 && r <= 0x259F {
		return '#', true
	}
	return '?', true
}

// writeKaTeXEscapedRune writes a single rune safely escaped for KaTeX \texttt{...}.
func writeKaTeXEscapedRune(b *strings.Builder, r rune) {
	switch r {
	case ' ':
		b.WriteString(`\ `)
	case '\\':
		b.WriteString(`\textbackslash{}`)
	case '{':
		b.WriteString(`\{`)
	case '}':
		b.WriteString(`\}`)
	case '#':
		b.WriteString(`\#`)
	case '$':
		b.WriteString(`\$`)
	case '%':
		b.WriteString(`\%`)
	case '&':
		b.WriteString(`\&`)
	case '_':
		b.WriteString(`\_`)
	case '~':
		b.WriteString(`\textasciitilde{}`)
	case '^':
		b.WriteString(`\textasciicircum{}`)
	case '`':
		// Avoid TeX `` ligatures AND prevent triple-backtick ``` fence breakout.
		b.WriteString("`{}")
	default:
		b.WriteRune(r)
	}
}

// BuildMenuPost constructs an interactive Mattermost BBS menu post supporting
// both Full-Screen Menu PNG mode (props.attachments[0].image_url + interactive
// action buttons) and Hybrid mode (optional banner image_url + ```ascii or
// Markdown body + interactive action buttons).
func BuildMenuPost(opts MenuOptions) (*PostPayload, error) {
	msgClean := StripANSI(normalizeNewlines(opts.Message))
	if n := utf8.RuneCountInString(msgClean); n > MaxPostRunes {
		return nil, fmt.Errorf("%w: menu message is %d runes (max %d)", ErrPostTooLong, n, MaxPostRunes)
	}

	att, err := buildMenuAttachment(opts)
	if err != nil {
		return nil, err
	}

	props := &PostProps{
		Attachments:       []Attachment{att},
		OverrideUsername:  opts.OverrideUsername,
		OverrideIconURL:   opts.OverrideIconURL,
		OverrideIconEmoji: opts.OverrideIconEmoji,
	}
	if err := validatePropsSize(props); err != nil {
		return nil, err
	}

	return &PostPayload{
		ChannelID: opts.ChannelID,
		RootID:    opts.RootID,
		Message:   msgClean,
		Props:     props,
	}, nil
}

// BuildActionUpdateResponse constructs Mattermost's single-round-trip in-place
// redraw response payload: {"update": {"props": {"attachments": [...]}}}
// (plus optional message and ephemeral_text) for interactive menu button
// callbacks.
func BuildActionUpdateResponse(opts MenuOptions) (*ActionUpdateResponse, error) {
	msgClean := StripANSI(normalizeNewlines(opts.Message))
	if n := utf8.RuneCountInString(msgClean); n > MaxPostRunes {
		return nil, fmt.Errorf("%w: update message is %d runes (max %d)", ErrPostTooLong, n, MaxPostRunes)
	}

	att, err := buildMenuAttachment(opts)
	if err != nil {
		return nil, err
	}

	props := &PostProps{
		Attachments: []Attachment{att},
	}
	if err := validatePropsSize(props); err != nil {
		return nil, err
	}

	return &ActionUpdateResponse{
		Update: &PostUpdate{
			Message: msgClean,
			Props:   props,
		},
		EphemeralText:    opts.EphemeralText,
		SkipSlackParsing: opts.SkipSlackParsing,
	}, nil
}

func buildMenuAttachment(opts MenuOptions) (Attachment, error) {
	mode := opts.Mode
	imgURL := strings.TrimSpace(opts.ImageURL)
	body := normalizeNewlines(opts.Body)

	switch mode {
	case MenuModeAuto:
		if body != "" {
			mode = MenuModeHybrid
		} else if imgURL != "" {
			mode = MenuModeFullImage
		} else if len(opts.Items) > 0 {
			mode = MenuModeHybrid
		} else {
			return Attachment{}, ErrEmptyMenu
		}
	case MenuModeFullImage:
		if imgURL == "" {
			return Attachment{}, fmt.Errorf("%w: full-image menu mode requires ImageURL", ErrEmptyMenu)
		}
	case MenuModeHybrid:
		if body == "" && len(opts.Items) == 0 && imgURL == "" {
			return Attachment{}, ErrEmptyMenu
		}
	default:
		return Attachment{}, fmt.Errorf("%w: %q", ErrInvalidMenuMode, mode)
	}

	actions, err := buildMenuActions(opts)
	if err != nil {
		return Attachment{}, err
	}

	attText := ""
	if mode == MenuModeHybrid {
		if body != "" {
			cleaned := StripANSI(body)
			if opts.BodyIsMarkdown {
				attText = cleaned
			} else {
				escaped, _ := escapeCodeFenceBody(strings.TrimSuffix(cleaned, "\n"))
				attText = wrapASCIIBlock(escaped)
			}
		} else if len(opts.Items) > 0 {
			synthesized := synthesizeMenuBody(opts.Items, opts.SelectedKey)
			escaped, _ := escapeCodeFenceBody(synthesized)
			attText = wrapASCIIBlock(escaped)
		}
	}

	fallback := opts.Fallback
	if fallback == "" {
		if opts.Title != "" {
			fallback = opts.Title
		} else {
			fallback = "BBS Interactive Menu"
		}
	}

	color := strings.TrimSpace(opts.Color)
	if color == "" {
		color = DefaultAccentColor
	}

	var fields []AttachmentField
	if len(opts.Fields) > 0 {
		fields = make([]AttachmentField, len(opts.Fields))
		copy(fields, opts.Fields)
	}

	return Attachment{
		Fallback:   fallback,
		Color:      color,
		AuthorName: opts.AuthorName,
		Title:      opts.Title,
		Text:       attText,
		Fields:     fields,
		ImageURL:   imgURL,
		ThumbURL:   strings.TrimSpace(opts.ThumbURL),
		Footer:     opts.Footer,
		Actions:    actions,
	}, nil
}

func buildMenuActions(opts MenuOptions) ([]AttachmentAction, error) {
	if len(opts.Items) == 0 {
		return nil, nil
	}
	actions := make([]AttachmentAction, 0, len(opts.Items))
	usedIDs := make(map[string]struct{}, len(opts.Items))

	for i, item := range opts.Items {
		key := strings.TrimSpace(item.Key)
		label := strings.TrimSpace(item.Label)
		if key == "" && label == "" {
			return nil, fmt.Errorf("%w: item %d", ErrInvalidMenuItem, i)
		}

		cbURL := strings.TrimSpace(item.CallbackURL)
		if cbURL == "" {
			cbURL = strings.TrimSpace(opts.CallbackURL)
		}
		if cbURL == "" {
			return nil, fmt.Errorf("%w: item %d (%s)", ErrMissingCallbackURL, i, label)
		}

		name := formatMenuButtonName(key, label)
		actionID := sanitizeActionID(item.ActionID, key, i, usedIDs)

		style := strings.TrimSpace(item.Style)
		if style == "" && isMenuItemSelected(item, opts.SelectedKey) {
			style = ActionStylePrimary
		}

		ctxMap := make(map[string]any, len(opts.BaseContext)+len(item.Context)+5)
		for k, v := range opts.BaseContext {
			ctxMap[k] = v
		}
		ctxMap["index"] = i
		if key != "" {
			ctxMap["key"] = key
		}
		if label != "" {
			ctxMap["label"] = label
		}
		val := item.Value
		if val == "" {
			if key != "" {
				val = key
			} else {
				val = label
			}
		}
		ctxMap["value"] = val
		if item.ActionID != "" {
			ctxMap["action_id"] = item.ActionID
		}
		for k, v := range item.Context {
			ctxMap[k] = v
		}

		actions = append(actions, AttachmentAction{
			ID:       actionID,
			Type:     "button",
			Name:     name,
			Disabled: item.Disabled,
			Style:    style,
			Integration: &ActionIntegration{
				URL:     cbURL,
				Context: ctxMap,
			},
		})
	}
	return actions, nil
}

func formatMenuButtonName(key, label string) string {
	switch {
	case key != "" && label != "":
		prefix := "[" + key + "]"
		if strings.HasPrefix(label, prefix) {
			return label
		}
		return prefix + " " + label
	case key != "":
		return "[" + key + "]"
	default:
		return label
	}
}

func isMenuItemSelected(item MenuItem, selectedKey string) bool {
	if item.Selected {
		return true
	}
	selectedKey = strings.TrimSpace(selectedKey)
	if selectedKey == "" {
		return false
	}
	return (item.Key != "" && strings.EqualFold(item.Key, selectedKey)) ||
		(item.Value != "" && strings.EqualFold(item.Value, selectedKey))
}

// sanitizeActionID produces a unique Mattermost-safe alphanumeric action ID
// ([A-Za-z0-9]+) compatible with all Mattermost /posts/{id}/actions/{action_id}
// route versions.
func sanitizeActionID(rawID, key string, index int, used map[string]struct{}) string {
	var b strings.Builder
	src := rawID
	if src == "" && key != "" {
		src = "menu" + key
	}
	for i := 0; i < len(src); i++ {
		ch := src[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') {
			b.WriteByte(ch)
		}
	}
	base := b.String()
	if base == "" {
		base = fmt.Sprintf("menu%d", index)
	}
	if len(base) > 56 {
		base = base[:56]
	}
	candidate := base
	for suffix := 1; ; suffix++ {
		if _, exists := used[candidate]; !exists {
			used[candidate] = struct{}{}
			return candidate
		}
		candidate = fmt.Sprintf("%s%d", base, suffix)
	}
}

func synthesizeMenuBody(items []MenuItem, selectedKey string) string {
	var lines []string
	for _, item := range items {
		marker := "  "
		if isMenuItemSelected(item, selectedKey) {
			marker = "> "
		}
		entry := formatMenuButtonName(strings.TrimSpace(item.Key), strings.TrimSpace(item.Label))
		if desc := strings.TrimSpace(item.Description); desc != "" {
			entry += " - " + desc
		}
		lines = append(lines, marker+entry)
	}
	return strings.Join(lines, "\n")
}

// BuildWebhookPayload converts a PostPayload into a Mattermost Incoming
// Webhook payload, validating the 16,383-rune ceiling (since webhooks naively
// auto-split overflow across code fences) and warning if file_ids are present.
func BuildWebhookPayload(post *PostPayload, channel string) (*WebhookPayload, []string, error) {
	if post == nil {
		return nil, nil, ErrNilPayload
	}
	if n := utf8.RuneCountInString(post.Message); n > MaxPostRunes {
		return nil, nil, fmt.Errorf("%w: webhook text is %d runes (max %d; Mattermost webhooks split overflow naively and corrupt code fences)", ErrPostTooLong, n, MaxPostRunes)
	}

	var warnings []string
	if len(post.FileIDs) > 0 {
		warnings = append(warnings, "Incoming Webhooks cannot attach uploaded file_ids; use the Bot/PAT REST API (UploadAndPost) for local PNG/GIF uploads")
	}

	wp := &WebhookPayload{
		Channel: channel,
		Text:    post.Message,
		Type:    post.Type,
	}
	if post.Props != nil {
		wp.Username = post.Props.OverrideUsername
		wp.IconURL = post.Props.OverrideIconURL
		wp.IconEmoji = post.Props.OverrideIconEmoji
		if len(post.Props.Attachments) > 0 {
			wp.Attachments = make([]Attachment, len(post.Props.Attachments))
			copy(wp.Attachments, post.Props.Attachments)
		}
	}
	return wp, warnings, nil
}
