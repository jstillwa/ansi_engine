package slack

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
)

// StripANSI removes raw ANSI/VT100 escape sequences (CSI, OSC, DCS/PM/APC/SOS,
// and 2-byte ESC codes), normalizes CRLF to LF, and strips unsafe C0 control
// bytes while preserving newlines, tabs, and all printable Unicode/CP437 runes.
func StripANSI(s string) string {
	cleaned, _ := stripANSIWithFlag(s)
	return cleaned
}

func stripANSIWithFlag(s string) (string, bool) {
	if s == "" {
		return "", false
	}
	var b strings.Builder
	b.Grow(len(s))

	strippedESC := false
	n := len(s)
	i := 0
	for i < n {
		ch := s[i]
		if ch == 0x1B { // ESC
			strippedESC = true
			i++
			if i >= n {
				break
			}
			next := s[i]
			switch next {
			case '[': // CSI: ESC [ params intermediates final(0x40..0x7E)
				i++
				for i < n {
					c := s[i]
					i++
					if c >= 0x40 && c <= 0x7E {
						break
					}
				}
			case ']': // OSC: terminated by BEL (0x07) or ST (ESC \)
				i++
				for i < n {
					if s[i] == 0x07 {
						i++
						break
					}
					if s[i] == 0x1B && i+1 < n && s[i+1] == '\\' {
						i += 2
						break
					}
					i++
				}
			case 'P', 'X', '^', '_': // DCS, SOS, PM, APC: terminated by ST (ESC \)
				i++
				for i < n {
					if s[i] == 0x1B && i+1 < n && s[i+1] == '\\' {
						i += 2
						break
					}
					i++
				}
			case '(', ')', '*', '+': // 3-byte charset designation sequences
				i += 2
				if i > n {
					i = n
				}
			default: // 2-byte ESC sequence (e.g., ESC 7, ESC 8, ESC c)
				i++
			}
			continue
		}

		// Handle CRLF / standalone CR.
		if ch == '\r' {
			if i+1 < n && s[i+1] == '\n' {
				i++
				continue
			}
			i++
			continue
		}

		// Strip unsafe C0/DEL control bytes except LF and TAB.
		if ch < 0x20 || ch == 0x7F {
			if ch == '\n' || ch == '\t' {
				b.WriteByte(ch)
			}
			i++
			continue
		}

		if ch < utf8.RuneSelf {
			b.WriteByte(ch)
			i++
			continue
		}

		r, size := utf8.DecodeRuneInString(s[i:])
		b.WriteRune(r)
		i += size
	}
	return b.String(), strippedESC
}

// EscapeMrkdwn escapes &, <, and > for Slack mrkdwn text objects (used only in
// mrkdwn section/context blocks — NEVER inside rich_text_preformatted).
func EscapeMrkdwn(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
	)
	return r.Replace(s)
}

// CanvasToText extracts a pure Unicode CP437 text string from an ansi.Canvas
// with trailing spaces per row and trailing empty rows trimmed. No ANSI escape
// sequences are emitted.
func CanvasToText(c *ansi.Canvas) string {
	if c == nil || c.Width <= 0 || c.Height <= 0 {
		return ""
	}
	lines := make([]string, c.Height)
	lastNonEmpty := -1
	var rowBuf strings.Builder
	for y := 0; y < c.Height; y++ {
		rowBuf.Reset()
		row := c.Row(y)
		for _, cell := range row {
			r := cell.Rune
			if r == 0 {
				r = ' '
			}
			rowBuf.WriteRune(r)
		}
		trimmed := strings.TrimRight(rowBuf.String(), " \t")
		lines[y] = trimmed
		if trimmed != "" {
			lastNonEmpty = y
		}
	}
	if lastNonEmpty < 0 {
		return ""
	}
	return strings.Join(lines[:lastNonEmpty+1], "\n")
}

// ChunkPreformattedText splits text into sequential chunks whose Slack character
// length does not exceed maxChars (default MaxPreformattedChars = 3000),
// preferring newline boundaries so art rows are never broken mid-line unless a
// single line alone exceeds maxChars.
func ChunkPreformattedText(text string, maxChars int) []string {
	if maxChars <= 0 {
		maxChars = MaxPreformattedChars
	}
	if text == "" {
		return nil
	}
	if slackCharLen(text) <= maxChars {
		return []string{text}
	}

	lines := strings.Split(text, "\n")
	var chunks []string
	var cur strings.Builder
	curLen := 0

	flush := func() {
		if cur.Len() > 0 {
			chunks = append(chunks, cur.String())
			cur.Reset()
			curLen = 0
		}
	}

	for _, line := range lines {
		lineLen := slackCharLen(line)
		// Single line longer than maxChars: flush current and split on rune boundaries.
		if lineLen > maxChars {
			flush()
			for _, piece := range splitLongLine(line, maxChars) {
				chunks = append(chunks, piece)
			}
			continue
		}

		addLen := lineLen
		if curLen > 0 {
			addLen++ // joining '\n'
		}
		if curLen > 0 && curLen+addLen > maxChars {
			flush()
		}
		if curLen > 0 {
			cur.WriteByte('\n')
			curLen++
		}
		cur.WriteString(line)
		curLen += lineLen
	}
	flush()
	return chunks
}

func splitLongLine(line string, maxChars int) []string {
	var parts []string
	var b strings.Builder
	used := 0
	for _, r := range line {
		rl := utf16RuneLen(r)
		if used > 0 && used+rl > maxChars {
			parts = append(parts, b.String())
			b.Reset()
			used = 0
		}
		b.WriteRune(r)
		used += rl
	}
	if b.Len() > 0 {
		parts = append(parts, b.String())
	}
	return parts
}

type textStats struct {
	maxCols       int
	lineCount     int
	totalChars    int
	hasBlockOrBox bool
}

func analyzeText(text string) textStats {
	if text == "" {
		return textStats{}
	}
	lines := strings.Split(text, "\n")
	st := textStats{
		lineCount:  len(lines),
		totalChars: slackCharLen(text),
	}
	for _, line := range lines {
		cols := utf8.RuneCountInString(line)
		if cols > st.maxCols {
			st.maxCols = cols
		}
		if !st.hasBlockOrBox {
			for _, r := range line {
				if isCP437BoxOrBlock(r) {
					st.hasBlockOrBox = true
					break
				}
			}
		}
	}
	return st
}

func isCP437BoxOrBlock(r rune) bool {
	// Unicode Box Drawing (U+2500..U+257F) and Block Elements (U+2580..U+259F).
	return (r >= 0x2500 && r <= 0x259F)
}

func textWarnings(st textStats, strippedANSI bool) []string {
	var warnings []string
	if strippedANSI {
		warnings = append(warnings, "raw ANSI escape sequences were stripped because Slack does not render terminal SGR/CSI codes")
	}
	if st.maxCols > SafeMobileCols {
		warnings = append(warnings, fmt.Sprintf("width (%d cols) exceeds Slack mobile safe width (%d cols) and will wrap/clip on iOS/Android", st.maxCols, SafeMobileCols))
	}
	if st.maxCols > SafeThreadCols {
		warnings = append(warnings, fmt.Sprintf("width (%d cols) exceeds Slack desktop thread-pane safe width (%d cols); consider PNG/GIF media mode", st.maxCols, SafeThreadCols))
	}
	if st.hasBlockOrBox {
		warnings = append(warnings, "CP437 box-drawing/block glyphs display ~1.47x vertical line-height seams in Slack monospace blocks; use PNG/GIF for seamless rendering")
	}
	if st.totalChars > MaxMessageTextChars {
		warnings = append(warnings, fmt.Sprintf("text length (%d chars) exceeds Slack's %d-char message ceiling; consider uploading a Slack Code Snippet (snippet_type=text)", st.totalChars, MaxMessageTextChars))
	}
	return warnings
}

type resolvedMeta struct {
	Title       string
	Author      string
	Group       string
	Font        string
	Date        string
	Format      string
	Dimensions  string
	AccentColor string
	ICEColors   bool
	HasBlink    bool
	Comments    []string
}

func resolveMetadata(c *ansi.Canvas, opts MessageOptions) resolvedMeta {
	var m resolvedMeta
	if c != nil {
		if c.Sauce != nil {
			m.Title = strings.TrimSpace(c.Sauce.Title)
			m.Author = strings.TrimSpace(c.Sauce.Author)
			m.Group = strings.TrimSpace(c.Sauce.Group)
			m.Font = strings.TrimSpace(c.Sauce.FontName())
			m.Date = strings.TrimSpace(c.Sauce.FormattedDate())
			m.Format = strings.TrimSpace(c.Sauce.FileTypeName())
			m.ICEColors = c.Sauce.ICEColors()
			for _, cm := range c.Sauce.Comments {
				if t := strings.TrimSpace(cm); t != "" {
					m.Comments = append(m.Comments, t)
				}
			}
		}
		if m.Font == "" {
			m.Font = strings.TrimSpace(c.FontName)
		}
		if m.Format == "" && c.Format != "" {
			m.Format = strings.ToUpper(strings.TrimSpace(c.Format))
		}
		if c.ICEColors {
			m.ICEColors = true
		}
		m.HasBlink = c.HasBlinkingCells() && !m.ICEColors
		w, h := c.Width, c.Height
		if (w == 0 || h == 0) && c.Sauce != nil {
			if w == 0 {
				w = c.Sauce.Width()
			}
			if h == 0 {
				h = c.Sauce.Height()
			}
		}
		if w > 0 && h > 0 {
			m.Dimensions = fmt.Sprintf("%dx%d", w, h)
		}
		m.AccentColor = c.DominantColorHex()
	}

	if t := strings.TrimSpace(opts.Title); t != "" {
		m.Title = t
	}
	if a := strings.TrimSpace(opts.Author); a != "" {
		m.Author = a
	}
	if g := strings.TrimSpace(opts.Group); g != "" {
		m.Group = g
	}
	if f := strings.TrimSpace(opts.Font); f != "" {
		m.Font = f
	}
	if d := strings.TrimSpace(opts.Date); d != "" {
		m.Date = d
	}
	if ac := strings.TrimSpace(opts.AccentColor); isValidHexColor(ac) {
		m.AccentColor = strings.ToUpper(ac)
	} else if m.AccentColor == "" {
		m.AccentColor = "#00AAAA" // Classic DOS VGA cyan fallback when no canvas is provided
	}
	return m
}

func resolveFallbackText(meta resolvedMeta, cleanText string, opts MessageOptions) string {
	if fb := strings.TrimSpace(opts.FallbackText); fb != "" {
		out, _ := truncateSlackChars(fb, MaxMessageTextChars, true)
		return out
	}
	var parts []string
	if meta.Title != "" {
		parts = append(parts, meta.Title)
	}
	if meta.Author != "" {
		if meta.Group != "" {
			parts = append(parts, fmt.Sprintf("by %s (%s)", meta.Author, meta.Group))
		} else {
			parts = append(parts, fmt.Sprintf("by %s", meta.Author))
		}
	} else if meta.Group != "" {
		parts = append(parts, meta.Group)
	}
	if meta.Dimensions != "" {
		parts = append(parts, meta.Dimensions)
	}
	if len(parts) > 0 {
		out, _ := truncateSlackChars(strings.Join(parts, " — "), MaxMessageTextChars, true)
		return out
	}
	for _, line := range strings.Split(cleanText, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			out, _ := truncateSlackChars(t, 200, true)
			return out
		}
	}
	return "ANSI/BBS Message"
}

func buildTagSection(meta resolvedMeta, opts MessageOptions, includeIdentityTags bool) (RichTextSection, bool) {
	primaryTagColor := TagColorFromHex(meta.AccentColor)

	var inlines []RichTextInline
	addTag := func(label, color string) {
		label = strings.TrimSpace(label)
		if label == "" {
			return
		}
		if len(inlines) > 0 {
			inlines = append(inlines, RichTextInline{Type: InlineTypeText, Text: " "})
		}
		inlines = append(inlines, RichTextInline{
			Type:  InlineTypeTag,
			Text:  label,
			Color: NormalizeTagColor(color),
		})
	}

	if opts.MediaFormat != "" {
		addTag(opts.MediaFormat, primaryTagColor)
	}
	if meta.Format != "" {
		addTag(meta.Format, primaryTagColor)
	}
	if includeIdentityTags {
		if meta.Title != "" {
			titleTag, _ := truncateSlackChars(meta.Title, 48, true)
			addTag(titleTag, primaryTagColor)
		}
		if meta.Author != "" {
			addTag("Author: "+meta.Author, TagColorFromVGA(ansi.VGAGreen))
		}
		if meta.Group != "" {
			addTag("Group: "+meta.Group, TagColorFromVGA(ansi.VGAYellow))
		}
	}
	if meta.Dimensions != "" {
		addTag(meta.Dimensions, TagColorFromVGA(ansi.VGAMagenta))
	}
	if meta.Font != "" {
		addTag(meta.Font, TagColorFromVGA(ansi.VGABlue))
	}
	if meta.ICEColors {
		addTag("iCE COLORS", TagColorFromVGA(ansi.VGACyan))
	} else if meta.HasBlink {
		addTag("BLINK", TagColorFromVGA(ansi.VGABrown))
	}
	for _, et := range opts.ExtraTags {
		col := et.Color
		if col == "" {
			col = primaryTagColor
		}
		addTag(et.Text, col)
	}

	if !opts.OmitColorSwatch && isValidHexColor(meta.AccentColor) && meta.AccentColor != "#000000" {
		if len(inlines) > 0 {
			inlines = append(inlines, RichTextInline{Type: InlineTypeText, Text: "  "})
		}
		inlines = append(inlines, RichTextInline{
			Type:  InlineTypeColor,
			Value: meta.AccentColor,
		})
	}

	if len(inlines) == 0 {
		return RichTextSection{}, false
	}
	return RichTextSection{
		Type:     RichTextTypeSection,
		Elements: inlines,
	}, true
}

func buildContextBlock(meta resolvedMeta, opts MessageOptions) (*ContextBlock, []string) {
	var elems []ContextElement
	var warnings []string

	var summaryParts []string
	if meta.Author != "" {
		summaryParts = append(summaryParts, fmt.Sprintf("*Author:* %s", EscapeMrkdwn(meta.Author)))
	}
	if meta.Group != "" {
		summaryParts = append(summaryParts, fmt.Sprintf("*Group:* %s", EscapeMrkdwn(meta.Group)))
	}
	if meta.Font != "" {
		summaryParts = append(summaryParts, fmt.Sprintf("*Font:* %s", EscapeMrkdwn(meta.Font)))
	}
	if meta.Date != "" {
		summaryParts = append(summaryParts, fmt.Sprintf("*Date:* %s", EscapeMrkdwn(meta.Date)))
	}
	if len(summaryParts) > 0 {
		elems = append(elems, ContextElement{
			Type: TextTypeMrkdwn,
			Text: strings.Join(summaryParts, " · "),
		})
	}
	if footer := strings.TrimSpace(opts.Footer); footer != "" {
		elems = append(elems, ContextElement{
			Type: TextTypeMrkdwn,
			Text: EscapeMrkdwn(footer),
		})
	}
	for _, cm := range meta.Comments {
		elems = append(elems, ContextElement{
			Type: TextTypeMrkdwn,
			Text: EscapeMrkdwn(cm),
		})
	}

	if len(elems) == 0 {
		return nil, nil
	}
	if len(elems) > MaxContextElements {
		warnings = append(warnings, fmt.Sprintf("context items truncated from %d to Slack's %d-item limit", len(elems), MaxContextElements))
		elems = elems[:MaxContextElements]
	}
	return &ContextBlock{
		Type:     BlockTypeContext,
		Elements: elems,
	}, warnings
}

func isGIFMediaFormat(format string) bool {
	return strings.Contains(strings.ToUpper(strings.TrimSpace(format)), "GIF")
}

func intPtr(v int) *int {
	return &v
}

func effectiveMaxBlocks(custom int) int {
	if custom > 0 && custom < MaxBlocksPerMessage {
		return custom
	}
	return MaxBlocksPerMessage
}

func buildPreformattedElement(chunk string, border *int) RichTextPreformatted {
	b := border
	if b == nil {
		b = intPtr(1)
	}
	return RichTextPreformatted{
		Type:   RichTextTypePreformatted,
		Border: b,
		Elements: []RichTextInline{
			{
				Type: InlineTypeText,
				Text: chunk,
			},
		},
	}
}

// BuildTextMessage constructs a pure Unicode CP437 Slack message wrapped in
// rich_text_preformatted blocks (safely chunked <= 3,000 chars per block across
// <= 50 blocks, raw ANSI stripped, literal UTF-8 without mrkdwn escaping or
// backtick fence breakouts). Returns actionable viewport/truncation warnings.
func BuildTextMessage(c *ansi.Canvas, text string, opts MessageOptions) (*MessagePayload, []string, error) {
	if text == "" && c != nil {
		text = CanvasToText(c)
	}
	cleanText, strippedANSI := stripANSIWithFlag(text)
	if strings.TrimSpace(cleanText) == "" {
		return nil, nil, ErrEmptyContent
	}

	st := analyzeText(cleanText)
	warnings := textWarnings(st, strippedANSI)
	meta := resolveMetadata(c, opts)

	chunks := ChunkPreformattedText(cleanText, MaxPreformattedChars)
	maxBlocks := effectiveMaxBlocks(opts.MaxBlocks)
	if len(chunks) > maxBlocks {
		warnings = append(warnings, fmt.Sprintf("output truncated from %d to %d blocks (Slack limit %d blocks/message); use Slack Code Snippet or PNG/GIF mode for full art", len(chunks), maxBlocks, MaxBlocksPerMessage))
		chunks = chunks[:maxBlocks]
	}

	blocks := make([]Block, 0, len(chunks))
	for _, chunk := range chunks {
		blocks = append(blocks, RichTextBlock{
			Type: BlockTypeRichText,
			Elements: []RichTextElement{
				buildPreformattedElement(chunk, opts.Border),
			},
		})
	}

	payload := &MessagePayload{
		Channel:   opts.Channel,
		ThreadTS:  opts.ThreadTS,
		Text:      resolveFallbackText(meta, cleanText, opts),
		Blocks:    blocks,
		Username:  opts.Username,
		IconEmoji: opts.IconEmoji,
		IconURL:   opts.IconURL,
	}
	if err := ValidateMessagePayload(payload); err != nil {
		return nil, warnings, err
	}
	return payload, warnings, nil
}

// BuildCardMessage constructs a BBS Styled Card Slack message wrapping rich_text
// SAUCE metadata tag pills (Title/Author/Group/Font/Dimensions using Slack's
// valid tag palette mapped from VGA color) and rich_text_preformatted body
// inside a legacy attachment whose color sidebar is set to c.DominantColorHex().
func BuildCardMessage(c *ansi.Canvas, text string, opts MessageOptions) (*MessagePayload, []string, error) {
	if text == "" && c != nil {
		text = CanvasToText(c)
	}
	cleanText, strippedANSI := stripANSIWithFlag(text)
	if strings.TrimSpace(cleanText) == "" {
		return nil, nil, ErrEmptyContent
	}

	st := analyzeText(cleanText)
	warnings := textWarnings(st, strippedANSI)
	meta := resolveMetadata(c, opts)

	maxBlocks := effectiveMaxBlocks(opts.MaxBlocks)
	var cardBlocks []Block

	// Optional Header block for Title (clamped <= 150 chars), reserving at least
	// one block slot for the preformatted card body.
	if meta.Title != "" && maxBlocks >= 2 {
		headerText, truncated := truncateSlackChars(meta.Title, MaxHeaderChars, true)
		if truncated {
			warnings = append(warnings, fmt.Sprintf("header title truncated to Slack's %d-char limit", MaxHeaderChars))
		}
		cardBlocks = append(cardBlocks, HeaderBlock{
			Type: BlockTypeHeader,
			Text: NewPlainText(headerText, true),
		})
	}

	// Build optional context footer upfront so we reserve exact block slots.
	ctxBlock, ctxWarnings := buildContextBlock(meta, opts)
	warnings = append(warnings, ctxWarnings...)
	reservedTail := 0
	if ctxBlock != nil {
		reservedTail = 1
	}

	// Build SAUCE metadata tag section (includes Title/Author/Group/Font/Dimensions).
	tagSection, hasTags := buildTagSection(meta, opts, true)

	// Default card preformatted border to 0 (matching slack.md Mode 2 inside colored attachment).
	cardBorder := opts.Border
	if cardBorder == nil {
		cardBorder = intPtr(0)
	}

	chunks := ChunkPreformattedText(cleanText, MaxPreformattedChars)
	availForBody := maxBlocks - len(cardBlocks) - reservedTail
	if availForBody < 1 {
		availForBody = 1
	}
	if len(chunks) > availForBody {
		warnings = append(warnings, fmt.Sprintf("card body truncated from %d to %d blocks to stay within Slack's %d-block limit", len(chunks), availForBody, maxBlocks))
		chunks = chunks[:availForBody]
	}

	// First RichTextBlock combines the metadata tag pill row + first preformatted body chunk.
	firstElems := make([]RichTextElement, 0, 2)
	if hasTags {
		firstElems = append(firstElems, tagSection)
	}
	firstElems = append(firstElems, buildPreformattedElement(chunks[0], cardBorder))
	cardBlocks = append(cardBlocks, RichTextBlock{
		Type:     BlockTypeRichText,
		Elements: firstElems,
	})

	// Additional chunks become subsequent RichTextBlocks inside the attachment.
	for _, chunk := range chunks[1:] {
		cardBlocks = append(cardBlocks, RichTextBlock{
			Type: BlockTypeRichText,
			Elements: []RichTextElement{
				buildPreformattedElement(chunk, cardBorder),
			},
		})
	}

	if ctxBlock != nil && len(cardBlocks) < maxBlocks {
		cardBlocks = append(cardBlocks, *ctxBlock)
	}

	fallback := resolveFallbackText(meta, cleanText, opts)
	payload := &MessagePayload{
		Channel:   opts.Channel,
		ThreadTS:  opts.ThreadTS,
		Text:      fallback,
		Username:  opts.Username,
		IconEmoji: opts.IconEmoji,
		IconURL:   opts.IconURL,
		Attachments: []Attachment{
			{
				Color:    meta.AccentColor,
				Fallback: fallback,
				Blocks:   cardBlocks,
			},
		},
	}
	if err := ValidateMessagePayload(payload); err != nil {
		return nil, warnings, err
	}
	return payload, warnings, nil
}

// BuildMediaBlocks builds Block Kit SAUCE metadata header, tag pills, and
// context blocks intended for atomic attachment to files.completeUploadExternal.
// Callers must pass the returned blocks to UploadRequest.Blocks without setting
// initial_comment (Slack silently ignores blocks whenever initial_comment is set).
func BuildMediaBlocks(c *ansi.Canvas, opts MessageOptions) ([]Block, []string) {
	meta := resolveMetadata(c, opts)
	var blocks []Block
	var warnings []string

	// Media advisories derived from canvas geometry and VGA attributes.
	if c != nil && c.Width > 0 && c.Height > 0 {
		// In 8x16 VGA fonts each cell is 2x taller than wide: pixelRatio = (2*H)/W.
		// Ratio > 2.5 corresponds to 4*H > 5*W (e.g., 80x101+).
		if c.Height*4 > c.Width*5 {
			warnings = append(warnings, fmt.Sprintf("tall artwork (%dx%d, >2.5:1 aspect) may shrink in Slack's inline preview; viewers can click to zoom, or slice/scroll-GIF the art", c.Width, c.Height))
		}
		if c.HasBlinkingCells() && !meta.ICEColors && !isGIFMediaFormat(opts.MediaFormat) {
			warnings = append(warnings, "canvas contains VGA blinking cells without iCE colors; render as 2-frame animated GIF to preserve blink")
		}
	}

	if meta.Title != "" {
		headerText, truncated := truncateSlackChars(meta.Title, MaxHeaderChars, true)
		if truncated {
			warnings = append(warnings, fmt.Sprintf("header title truncated to Slack's %d-char limit", MaxHeaderChars))
		}
		blocks = append(blocks, HeaderBlock{
			Type: BlockTypeHeader,
			Text: NewPlainText(headerText, true),
		})
	}

	if tagSection, ok := buildTagSection(meta, opts, false); ok {
		blocks = append(blocks, RichTextBlock{
			Type: BlockTypeRichText,
			Elements: []RichTextElement{
				tagSection,
			},
		})
	}

	ctxBlock, ctxWarnings := buildContextBlock(meta, opts)
	warnings = append(warnings, ctxWarnings...)
	if ctxBlock != nil {
		blocks = append(blocks, *ctxBlock)
	}

	// Ensure at least one valid metadata block when canvas metadata is sparse.
	if len(blocks) == 0 && c != nil {
		blocks = append(blocks, RichTextBlock{
			Type: BlockTypeRichText,
			Elements: []RichTextElement{
				RichTextSection{
					Type: RichTextTypeSection,
					Elements: []RichTextInline{
						{Type: InlineTypeTag, Text: "ANSI", Color: TagColorFromHex(meta.AccentColor)},
					},
				},
			},
		})
	}

	maxBlocks := effectiveMaxBlocks(opts.MaxBlocks)
	if len(blocks) > maxBlocks {
		warnings = append(warnings, fmt.Sprintf("media blocks truncated from %d to %d", len(blocks), maxBlocks))
		blocks = blocks[:maxBlocks]
	}

	return blocks, warnings
}

// BuildMenuMessage builds an interactive BBS menu MessagePayload supporting both:
//   - Full-Screen Mode (MenuModeFullScreen): full-screen menu PNG/GIF image block
//     (image_url or slack_file) + native hotkey actions button rows (<= 25/block).
//   - Hybrid Mode (MenuModeHybrid): optional banner image block +
//     rich_text_preformatted and/or section text body + native actions buttons.
func BuildMenuMessage(opts MenuOptions) (*MessagePayload, error) {
	blocks, err := buildMenuBlocks(opts, MaxBlocksPerMessage, false)
	if err != nil {
		return nil, err
	}

	fallback := strings.TrimSpace(opts.FallbackText)
	if fallback == "" {
		if t := strings.TrimSpace(opts.Title); t != "" {
			fallback = t
		} else {
			fallback = "Interactive BBS Menu"
		}
	}
	fallback, _ = truncateSlackChars(fallback, MaxMessageTextChars, true)

	payload := &MessagePayload{
		Channel:   opts.Channel,
		ThreadTS:  opts.ThreadTS,
		Text:      fallback,
		Username:  opts.Username,
		IconEmoji: opts.IconEmoji,
		IconURL:   opts.IconURL,
	}

	if ac := strings.TrimSpace(opts.AccentColor); ac != "" {
		if !isValidHexColor(ac) {
			return nil, fmt.Errorf("%w: accent color %q must be #RRGGBB", ErrInvalidPayload, ac)
		}
		payload.Attachments = []Attachment{
			{
				Color:    strings.ToUpper(ac),
				Fallback: fallback,
				Blocks:   blocks,
			},
		}
	} else {
		payload.Blocks = blocks
	}

	if err := ValidateMessagePayload(payload); err != nil {
		return nil, err
	}
	return payload, nil
}

// BuildModalView constructs a Slack ModalView payload for views.open and
// views.update using the same Full-Screen or Hybrid BBS menu options, enforcing
// Slack's 24-character modal title/close/submit limits and 100-block ceiling.
func BuildModalView(opts MenuOptions) (*ModalView, error) {
	rawTitle := strings.TrimSpace(opts.Title)
	if rawTitle == "" {
		rawTitle = "BBS Menu"
	}
	modalTitle, titleWasTruncated := truncateSlackChars(rawTitle, MaxModalTitleChars, true)

	closeLabel := strings.TrimSpace(opts.CloseText)
	if closeLabel == "" {
		closeLabel = "Close"
	}
	closeLabel, _ = truncateSlackChars(closeLabel, MaxModalTitleChars, true)

	var submitObj *TextObject
	if sub := strings.TrimSpace(opts.SubmitText); sub != "" {
		subTrunc, _ := truncateSlackChars(sub, MaxModalTitleChars, true)
		submitObj = NewPlainText(subTrunc, true)
	}

	callbackID := strings.TrimSpace(opts.CallbackID)
	if callbackID == "" {
		callbackID = "bbs_menu_modal"
	}
	callbackID, _ = truncateSlackChars(callbackID, MaxCallbackIDChars, false)

	privMeta, _ := truncateSlackChars(opts.PrivateMetadata, MaxModalPrivateMetadata, false)

	// Inside the modal body, include a HeaderBlock only if the modal title bar
	// had to truncate a longer title so users still see the full BBS banner title.
	menuOpts := opts
	if !titleWasTruncated {
		menuOpts.Title = ""
	}
	blocks, err := buildMenuBlocks(menuOpts, MaxBlocksPerModal, true)
	if err != nil {
		return nil, err
	}

	view := &ModalView{
		Type:            "modal",
		CallbackID:      callbackID,
		ExternalID:      opts.ExternalID,
		Title:           NewPlainText(modalTitle, true),
		Submit:          submitObj,
		Close:           NewPlainText(closeLabel, true),
		PrivateMetadata: privMeta,
		Blocks:          blocks,
		ClearOnClose:    opts.ClearOnClose,
		NotifyOnClose:   opts.NotifyOnClose,
	}
	if err := ValidateModalView(view); err != nil {
		return nil, err
	}
	return view, nil
}

func buildMenuBlocks(opts MenuOptions, maxBlocks int, isModal bool) ([]Block, error) {
	mode := opts.Mode
	if mode == "" {
		if opts.BodyText != "" || opts.SectionText != "" || len(opts.BodyFields) > 0 || opts.UseSection {
			mode = MenuModeHybrid
		} else {
			mode = MenuModeFullScreen
		}
	}
	if mode != MenuModeFullScreen && mode != MenuModeHybrid {
		return nil, fmt.Errorf("%w: unknown menu mode %q", ErrInvalidPayload, mode)
	}

	imgBlock, hasImg, err := buildMenuImageBlock(opts)
	if err != nil {
		return nil, err
	}
	if mode == MenuModeFullScreen && !hasImg {
		return nil, fmt.Errorf("%w: fullscreen menu mode requires ImageURL, SlackFileID, or SlackFileURL", ErrInvalidPayload)
	}

	var prefixBlocks []Block
	if title := strings.TrimSpace(opts.Title); title != "" {
		ht, _ := truncateSlackChars(title, MaxHeaderChars, true)
		prefixBlocks = append(prefixBlocks, HeaderBlock{
			Type: BlockTypeHeader,
			Text: NewPlainText(ht, true),
		})
	}
	if sub := strings.TrimSpace(opts.Subtitle); sub != "" {
		st, _ := truncateSlackChars(EscapeMrkdwn(sub), MaxSectionTextChars, true)
		prefixBlocks = append(prefixBlocks, ContextBlock{
			Type: BlockTypeContext,
			Elements: []ContextElement{
				{Type: TextTypeMrkdwn, Text: st},
			},
		})
	}
	if hasImg {
		prefixBlocks = append(prefixBlocks, imgBlock)
	}

	// Build actions blocks (hotkey button rows, strictly <= 25 per actions block).
	actionBlocks, err := buildMenuActionsBlocks(opts)
	if err != nil {
		return nil, err
	}

	var suffixBlocks []Block
	if footer := strings.TrimSpace(opts.Footer); footer != "" {
		suffixBlocks = append(suffixBlocks, ContextBlock{
			Type: BlockTypeContext,
			Elements: []ContextElement{
				{Type: TextTypeMrkdwn, Text: EscapeMrkdwn(footer)},
			},
		})
	}

	// Build hybrid body blocks (preformatted and/or section).
	var bodyBlocks []Block
	if mode == MenuModeHybrid {
		if opts.BodyText != "" {
			cleanBody := StripANSI(opts.BodyText)
			if strings.TrimSpace(cleanBody) != "" {
				chunks := ChunkPreformattedText(cleanBody, MaxPreformattedChars)
				for _, chunk := range chunks {
					bodyBlocks = append(bodyBlocks, RichTextBlock{
						Type: BlockTypeRichText,
						Elements: []RichTextElement{
							buildPreformattedElement(chunk, intPtr(0)),
						},
					})
				}
			}
		}

		sectionBlock := buildMenuSectionBlock(opts)
		if sectionBlock != nil {
			bodyBlocks = append(bodyBlocks, *sectionBlock)
		}
	}

	fixedCount := len(prefixBlocks) + len(actionBlocks) + len(suffixBlocks)
	if fixedCount > maxBlocks {
		surface := "message"
		if isModal {
			surface = "modal"
		}
		return nil, fmt.Errorf("%w: menu requires %d blocks which exceeds Slack %s limit of %d", ErrInvalidPayload, fixedCount, surface, maxBlocks)
	}

	// If hybrid body blocks would exceed maxBlocks, trim body blocks cleanly to fit.
	availBody := maxBlocks - fixedCount
	if len(bodyBlocks) > availBody {
		bodyBlocks = bodyBlocks[:availBody]
	}

	blocks := make([]Block, 0, fixedCount+len(bodyBlocks))
	blocks = append(blocks, prefixBlocks...)
	blocks = append(blocks, bodyBlocks...)
	blocks = append(blocks, actionBlocks...)
	blocks = append(blocks, suffixBlocks...)

	if len(blocks) == 0 {
		return nil, fmt.Errorf("%w: menu has no image, body, or items", ErrEmptyContent)
	}
	return blocks, nil
}

func buildMenuImageBlock(opts MenuOptions) (ImageBlock, bool, error) {
	hasURL := strings.TrimSpace(opts.ImageURL) != ""
	hasFileID := strings.TrimSpace(opts.SlackFileID) != ""
	hasFileURL := strings.TrimSpace(opts.SlackFileURL) != ""

	if !hasURL && !hasFileID && !hasFileURL {
		return ImageBlock{}, false, nil
	}
	if hasURL && (hasFileID || hasFileURL) {
		return ImageBlock{}, false, fmt.Errorf("%w: ImageURL and SlackFileID/SlackFileURL are mutually exclusive", ErrInvalidPayload)
	}
	if hasFileID && hasFileURL {
		return ImageBlock{}, false, fmt.Errorf("%w: SlackFileID and SlackFileURL are mutually exclusive", ErrInvalidPayload)
	}

	alt := strings.TrimSpace(opts.ImageAltText)
	if alt == "" {
		alt = strings.TrimSpace(opts.Title)
	}
	if alt == "" {
		alt = "BBS Menu"
	}
	alt, _ = truncateSlackChars(alt, MaxImageAltTextChars, true)

	blk := ImageBlock{
		Type:    BlockTypeImage,
		AltText: alt,
	}
	if hasURL {
		u := strings.TrimSpace(opts.ImageURL)
		if slackCharLen(u) > MaxImageURLChars {
			return ImageBlock{}, false, fmt.Errorf("%w: image_url exceeds %d chars", ErrInvalidPayload, MaxImageURLChars)
		}
		blk.ImageURL = u
	} else if hasFileID {
		blk.SlackFile = &SlackFile{ID: strings.TrimSpace(opts.SlackFileID)}
	} else {
		blk.SlackFile = &SlackFile{URL: strings.TrimSpace(opts.SlackFileURL)}
	}

	if imgTitle := strings.TrimSpace(opts.ImageTitle); imgTitle != "" {
		t, _ := truncateSlackChars(imgTitle, MaxImageTitleChars, true)
		blk.Title = NewPlainText(t, true)
	}
	return blk, true, nil
}

func buildMenuSectionBlock(opts MenuOptions) *SectionBlock {
	secText := strings.TrimSpace(opts.SectionText)
	if secText == "" && opts.UseSection && len(opts.Items) > 0 {
		var lines []string
		for _, item := range opts.Items {
			label := formatMenuButtonLabel(item.Key, item.Label)
			if label == "" {
				continue
			}
			line := fmt.Sprintf("*%s*", EscapeMrkdwn(label))
			if desc := strings.TrimSpace(item.Description); desc != "" {
				line += " — " + EscapeMrkdwn(desc)
			}
			lines = append(lines, line)
		}
		secText = strings.Join(lines, "\n")
	}

	var fields []*TextObject
	for _, f := range opts.BodyFields {
		if len(fields) >= MaxSectionFields {
			break
		}
		ft := strings.TrimSpace(f)
		if ft == "" {
			continue
		}
		ft, _ = truncateSlackChars(ft, MaxSectionFieldChars, true)
		fields = append(fields, NewMrkdwn(ft))
	}

	if secText == "" && len(fields) == 0 {
		return nil
	}
	sec := &SectionBlock{
		Type:   BlockTypeSection,
		Fields: fields,
	}
	if secText != "" {
		st, _ := truncateSlackChars(secText, MaxSectionTextChars, true)
		sec.Text = NewMrkdwn(st)
	}
	return sec
}

func buildMenuActionsBlocks(opts MenuOptions) ([]Block, error) {
	if len(opts.Items) == 0 {
		return nil, nil
	}
	perBlock := opts.ButtonsPerBlock
	if perBlock <= 0 || perBlock > MaxActionsElements {
		perBlock = MaxActionsElements
	}
	prefix := strings.TrimSpace(opts.ActionIDPrefix)
	if prefix == "" {
		prefix = "bbs_menu"
	}

	seenIDs := make(map[string]struct{}, len(opts.Items))
	buttons := make([]ButtonElement, 0, len(opts.Items))

	for i, item := range opts.Items {
		label := formatMenuButtonLabel(item.Key, item.Label)
		if label == "" {
			label = fmt.Sprintf("[%d]", i+1)
		}
		label, _ = truncateSlackChars(label, MaxButtonTextChars, true)

		actionID := strings.TrimSpace(item.ActionID)
		if actionID == "" {
			slug := sanitizeActionToken(item.Key)
			if slug == "" {
				slug = sanitizeActionToken(item.Label)
			}
			if slug == "" {
				slug = fmt.Sprintf("item_%d", i+1)
			}
			actionID = fmt.Sprintf("%s_%d_%s", prefix, i, slug)
		}
		actionID = ensureUniqueActionID(actionID, seenIDs)

		val := item.Value
		if val == "" {
			if item.Key != "" {
				val = item.Key
			} else {
				val = item.Label
			}
		}
		val, _ = truncateSlackChars(val, MaxButtonValueChars, false)

		style := strings.TrimSpace(item.Style)
		if style == "" && (item.Selected || (opts.SelectedIndex != nil && *opts.SelectedIndex == i)) {
			style = ButtonStylePrimary
		}
		if style != "" && style != ButtonStylePrimary && style != ButtonStyleDanger {
			return nil, fmt.Errorf("%w: menu item[%d] invalid button style %q", ErrInvalidPayload, i, style)
		}

		buttons = append(buttons, ButtonElement{
			Type:     ElementTypeButton,
			Text:     NewPlainText(label, true),
			ActionID: actionID,
			Value:    val,
			URL:      strings.TrimSpace(item.URL),
			Style:    style,
		})
	}

	var blocks []Block
	for start := 0; start < len(buttons); start += perBlock {
		end := start + perBlock
		if end > len(buttons) {
			end = len(buttons)
		}
		blocks = append(blocks, ActionsBlock{
			Type:     BlockTypeActions,
			Elements: buttons[start:end],
		})
	}
	return blocks, nil
}

func formatMenuButtonLabel(key, label string) string {
	k := strings.TrimSpace(key)
	l := strings.TrimSpace(label)
	switch {
	case k != "" && l != "":
		return fmt.Sprintf("[%s] %s", k, l)
	case k != "":
		return fmt.Sprintf("[%s]", k)
	default:
		return l
	}
}

func sanitizeActionToken(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else if unicode.IsSpace(r) {
			b.WriteByte('_')
		}
	}
	return strings.Trim(b.String(), "_")
}

func ensureUniqueActionID(base string, seen map[string]struct{}) string {
	base, _ = truncateSlackChars(base, MaxActionIDChars, false)
	if _, exists := seen[base]; !exists {
		seen[base] = struct{}{}
		return base
	}
	for suffix := 2; ; suffix++ {
		tail := fmt.Sprintf("_%d", suffix)
		trimmed, _ := truncateSlackChars(base, MaxActionIDChars-len(tail), false)
		candidate := trimmed + tail
		if _, exists := seen[candidate]; !exists {
			seen[candidate] = struct{}{}
			return candidate
		}
	}
}
