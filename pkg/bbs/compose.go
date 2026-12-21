package bbs

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/cp437"
	"github.com/jstillwa/ansi_engine/pkg/figlet"
	"github.com/jstillwa/ansi_engine/pkg/sauce"
)

const (
	// DefaultMessageWidth is the default column width for ComposeMessage (ideal
	// for Slack threads, Mattermost code blocks, and Retina PNG cards).
	DefaultMessageWidth = 60
	// DefaultMenuWidth is the default column width for ComposeMenu.
	DefaultMenuWidth = 68
	// MinComposerWidth is the minimum allowed explicit width for messages/menus.
	MinComposerWidth = 12
)

// ErrEmptyBanner is returned by ComposeBanner when text is blank.
var ErrEmptyBanner = errors.New("bbs: banner text is empty")

// ErrInvalidWidth is returned when a caller specifies a negative width.
var ErrInvalidWidth = errors.New("bbs: invalid width")

// Field represents a key-value metadata row inside a composed BBS bulletin.
type Field struct {
	Key   string
	Value string
}

// MessageOptions configures ComposeMessage.
type MessageOptions struct {
	Title       string
	TitleAlign  TitleAlign
	Banner      string
	BannerFont  string     // Bundled pkg/figlet font name; empty auto-selects "standard" or "small" fitting width
	BannerColor ansi.Color // Optional solid color override; zero uses Theme.BannerFG / Theme.BannerAccent gradient
	Body        string     // Supports Mystic/Renegade pipe (|xx), PCBoard (@X), and Synchronet Ctrl-A markup
	Fields      []Field
	Footer      string
	FooterAlign TitleAlign
	Frame       FrameStyle // Defaults to FrameDouble when empty
	Shadow      bool       // Draws classic DOS ▒ right+bottom drop shadow within Width
	Width       int        // Total canvas width in columns (e.g. 44, 60, 80); 0 defaults to 60
	Theme       Theme      // Defaults to ThemeClassicBBS; Theme{Name: "amber"} resolves preset by name
	Author      string     // SAUCE Author metadata (up to 20 chars)
	Group       string     // SAUCE Group metadata (up to 20 chars)
	Date        string     // Optional SAUCE Date (CCYYMMDD); defaults to current UTC date
	Markup      *MarkupOptions
}

// ComposeMessage builds a styled BBS message / bulletin card as an *ansi.Canvas
// with populated *sauce.Record metadata.
func ComposeMessage(opts MessageOptions) (*ansi.Canvas, error) {
	if opts.Width < 0 {
		return nil, fmt.Errorf("%w: %d", ErrInvalidWidth, opts.Width)
	}
	width := opts.Width
	if width == 0 {
		width = DefaultMessageWidth
	}
	if width < MinComposerWidth {
		width = MinComposerWidth
	}

	frame, err := ParseFrameStyle(string(opts.Frame))
	if err != nil {
		return nil, err
	}
	theme, err := normalizeTheme(opts.Theme)
	if err != nil {
		return nil, err
	}

	hasBorder := frame.HasBorder()
	hasShadow := opts.Shadow && hasBorder && width >= 6

	panelW := width
	if hasShadow {
		panelW = width - 2
	}

	innerX := 0
	innerW := panelW
	if hasBorder {
		innerX = 1
		innerW = panelW - 2
	}

	pad := innerPad(innerW)
	contentX := innerX + pad
	contentW := innerW - 2*pad
	if contentW < 1 {
		contentX = innerX
		contentW = max(1, innerW)
	}

	// 1. Prepare optional FIGlet banner lines.
	var bannerLines []string
	if strings.TrimSpace(opts.Banner) != "" {
		bannerAvail := innerW
		if innerW >= 10 {
			bannerAvail = innerW - 2
		}
		bannerLines, err = renderBannerLines(opts.Banner, opts.BannerFont, bannerAvail)
		if err != nil {
			return nil, err
		}
	}

	// 2. Prepare optional body wrapped lines.
	bodyMarkup := MarkupOptions{
		DefaultFG: theme.BodyFG,
		DefaultBG: theme.PanelBG,
	}
	if opts.Markup != nil {
		bodyMarkup = *opts.Markup
		var zero ansi.Color
		if bodyMarkup.DefaultFG == zero && bodyMarkup.DefaultBG == zero {
			bodyMarkup.DefaultFG = theme.BodyFG
			bodyMarkup.DefaultBG = theme.PanelBG
		}
	}

	var bodyLines [][]StyledSpan
	if opts.Body != "" {
		normalized := strings.ReplaceAll(opts.Body, "\r\n", "\n")
		normalized = strings.ReplaceAll(normalized, "\r", "\n")
		normalized = strings.TrimSuffix(normalized, "\n")
		spans := ParseMarkup(normalized, bodyMarkup)
		bodyLines = WrapStyled(spans, contentW)
	}

	// 3. Prepare optional metadata fields & pre-compute wrapped row heights.
	type wrappedField struct {
		key   string
		lines [][]StyledSpan
	}
	var fields []wrappedField
	keyW := 0
	if len(opts.Fields) > 0 {
		for _, f := range opts.Fields {
			if n := utf8.RuneCountInString(f.Key); n > keyW {
				keyW = n
			}
		}
		maxKeyW := contentW / 3
		if maxKeyW < 4 {
			maxKeyW = 4
		}
		if keyW > maxKeyW {
			keyW = maxKeyW
		}
		if contentW > 8 && keyW > contentW-6 {
			keyW = contentW - 6
		}
		if keyW < 1 {
			keyW = 1
		}

		valW := contentW - (keyW + 3)
		if valW < 1 {
			valW = 1
		}
		fieldMarkup := MarkupOptions{
			DefaultFG: theme.FieldValFG,
			DefaultBG: theme.PanelBG,
		}
		if opts.Markup != nil {
			fieldMarkup = *opts.Markup
			fieldMarkup.DefaultFG = theme.FieldValFG
			fieldMarkup.DefaultBG = theme.PanelBG
		}

		fields = make([]wrappedField, len(opts.Fields))
		for i, f := range opts.Fields {
			sp := ParseMarkup(f.Value, fieldMarkup)
			wl := WrapStyled(sp, valW)
			if len(wl) == 0 {
				wl = [][]StyledSpan{nil}
			}
			fields[i] = wrappedField{key: f.Key, lines: wl}
		}
	}

	// 4. Plan vertical layout row-by-row.
	type rowKind uint8
	const (
		rowBlank rowKind = iota
		rowDivider
		rowBanner
		rowBody
		rowField
		rowUnframedTitle
		rowUnframedFooter
	)
	type plannedRow struct {
		kind      rowKind
		bannerIdx int
		bodyIdx   int
		fieldIdx  int
		fieldLine int
	}

	var plan []plannedRow

	if !hasBorder && opts.Title != "" {
		plan = append(plan, plannedRow{kind: rowUnframedTitle})
		plan = append(plan, plannedRow{kind: rowDivider})
	}

	if len(bannerLines) > 0 {
		for i := range bannerLines {
			plan = append(plan, plannedRow{kind: rowBanner, bannerIdx: i})
		}
		if len(bodyLines) > 0 || len(fields) > 0 {
			plan = append(plan, plannedRow{kind: rowDivider})
		}
	}

	if len(bodyLines) > 0 {
		if hasBorder && len(bannerLines) == 0 {
			plan = append(plan, plannedRow{kind: rowBlank})
		}
		for i := range bodyLines {
			plan = append(plan, plannedRow{kind: rowBody, bodyIdx: i})
		}
		if hasBorder && len(fields) == 0 {
			plan = append(plan, plannedRow{kind: rowBlank})
		}
	}

	if len(fields) > 0 {
		if len(bodyLines) > 0 {
			if hasBorder {
				plan = append(plan, plannedRow{kind: rowBlank})
			}
			plan = append(plan, plannedRow{kind: rowDivider})
		}
		for fi, f := range fields {
			for li := range f.lines {
				plan = append(plan, plannedRow{kind: rowField, fieldIdx: fi, fieldLine: li})
			}
		}
	}

	if !hasBorder && opts.Footer != "" {
		plan = append(plan, plannedRow{kind: rowDivider})
		plan = append(plan, plannedRow{kind: rowUnframedFooter})
	}

	// Ensure at least one interior row when all optional sections are empty.
	if len(plan) == 0 {
		plan = append(plan, plannedRow{kind: rowBlank})
	}

	panelH := len(plan)
	bodyStartY := 0
	if hasBorder {
		panelH += 2
		bodyStartY = 1
	}

	canvasH := panelH
	if hasShadow {
		canvasH++
	}

	c := ansi.NewCanvas(width, canvasH)

	titleAlign := resolveTitleAlign(opts.TitleAlign, AlignLeft)
	footerAlign := resolveTitleAlign(opts.FooterAlign, AlignCenter)

	frameOpts := FrameOptions{
		Style:       frame,
		Shadow:      hasShadow,
		Title:       opts.Title,
		TitleAlign:  titleAlign,
		Footer:      opts.Footer,
		FooterAlign: footerAlign,
		Theme:       theme,
	}

	if hasBorder {
		DrawFrame(c, 0, 0, panelW, panelH, frameOpts)
	} else {
		FillRect(c, 0, 0, panelW, panelH, theme.BodyFG, theme.PanelBG)
	}

	bannerVisualW := measureLinesWidth(bannerLines)

	for idx, pr := range plan {
		y := bodyStartY + idx
		switch pr.kind {
		case rowBlank:
			// Already filled with PanelBG.
		case rowUnframedTitle:
			drawUnframedBadge(c, 0, y, panelW, opts.Title, titleAlign, theme.TitleFG, theme.TitleBG, theme.BorderAccent, theme.PanelBG)
		case rowUnframedFooter:
			drawUnframedBadge(c, 0, y, panelW, opts.Footer, footerAlign, theme.FooterFG, theme.FooterBG, theme.BorderAccent, theme.PanelBG)
		case rowDivider:
			DrawDivider(c, 0, y, panelW, "", frameOpts)
		case rowBanner:
			fg := bannerRowColor(pr.bannerIdx, len(bannerLines), opts.BannerColor, theme)
			drawCenteredBannerLine(c, innerX, y, innerW, bannerLines[pr.bannerIdx], bannerVisualW, fg, theme.PanelBG)
		case rowBody:
			DrawSpans(c, contentX, y, contentW, bodyLines[pr.bodyIdx])
		case rowField:
			f := fields[pr.fieldIdx]
			if pr.fieldLine == 0 {
				keyRunes := []rune(f.key)
				for k := 0; k < len(keyRunes) && k < keyW; k++ {
					c.Set(contentX+k, y, makeCell(keyRunes[k], theme.FieldKeyFG, theme.PanelBG, false, false))
				}
				sepX := contentX + keyW
				if sepX+2 < contentX+contentW {
					c.Set(sepX, y, makeCell(' ', theme.MutedFG, theme.PanelBG, false, false))
					c.Set(sepX+1, y, makeCell(':', theme.MutedFG, theme.PanelBG, false, false))
					c.Set(sepX+2, y, makeCell(' ', theme.MutedFG, theme.PanelBG, false, false))
				} else if sepX < contentX+contentW {
					c.Set(sepX, y, makeCell(':', theme.MutedFG, theme.PanelBG, false, false))
				}
			}
			valX := contentX + keyW + 3
			valW := contentW - (keyW + 3)
			if valW > 0 {
				DrawSpans(c, valX, y, valW, f.lines[pr.fieldLine])
			}
		}
	}

	sauceTitle := opts.Title
	if sauceTitle == "" {
		sauceTitle = opts.Banner
	}
	finalizeCanvas(c, sauceTitle, opts.Author, opts.Group, opts.Date)
	return c, nil
}

// ComposeBanner renders a compact, framed ANSI header banner using pkg/figlet
// (ideal for Slack and Mattermost hybrid-mode messages).
//
// If fontName is empty, "standard" is selected when it fits within width,
// automatically falling back to "small". If width is 0, the canvas width
// shrinks snugly around the rendered FIGlet text (minimum 20 columns).
func ComposeBanner(text, fontName string, width int, theme Theme) (*ansi.Canvas, error) {
	if strings.TrimSpace(text) == "" {
		return nil, ErrEmptyBanner
	}
	if width < 0 {
		return nil, fmt.Errorf("%w: %d", ErrInvalidWidth, width)
	}
	resolvedTheme, err := normalizeTheme(theme)
	if err != nil {
		return nil, err
	}

	availForFont := 76
	if width > 0 {
		availForFont = max(1, width-4)
	}
	lines, err := renderBannerLines(text, fontName, availForFont)
	if err != nil {
		return nil, err
	}

	visualW := measureLinesWidth(lines)
	if width == 0 {
		width = visualW + 4
		if width < 20 {
			width = 20
		}
	} else if width < 6 {
		width = 6
	}

	height := len(lines) + 2
	c := ansi.NewCanvas(width, height)

	frameOpts := FrameOptions{
		Style: FrameDouble,
		Theme: resolvedTheme,
	}
	DrawFrame(c, 0, 0, width, height, frameOpts)

	innerX := 1
	innerW := width - 2
	for i, line := range lines {
		fg := bannerRowColor(i, len(lines), ansi.Color{}, resolvedTheme)
		drawCenteredBannerLine(c, innerX, 1+i, innerW, line, visualW, fg, resolvedTheme.PanelBG)
	}

	finalizeCanvas(c, strings.TrimSpace(text), "", "", "")
	return c, nil
}

// renderBannerLines renders text via pkg/figlet, auto-selecting "standard" or
// "small" when fontName is empty so it fits within availWidth whenever possible.
func renderBannerLines(text, fontName string, availWidth int) ([]string, error) {
	var raw []string
	if strings.TrimSpace(fontName) != "" {
		lines, err := figlet.Render(text, fontName)
		if err != nil {
			return nil, err
		}
		raw = lines
	} else {
		stdLines, err := figlet.Render(text, "standard")
		if err != nil {
			return nil, err
		}
		if availWidth <= 0 || measureLinesWidth(trimBannerLines(stdLines)) <= availWidth {
			raw = stdLines
		} else {
			smallLines, sErr := figlet.Render(text, "small")
			if sErr == nil {
				raw = smallLines
			} else {
				raw = stdLines
			}
		}
	}
	return trimBannerLines(raw), nil
}

// trimBannerLines strips completely blank leading and trailing rows from FIGlet
// output and trims trailing whitespace on every row while preserving relative
// horizontal alignment.
func trimBannerLines(lines []string) []string {
	if len(lines) == 0 {
		return nil
	}
	cleaned := make([]string, len(lines))
	for i, l := range lines {
		cleaned[i] = strings.TrimRight(l, " \t")
	}
	start := 0
	for start < len(cleaned) && cleaned[start] == "" {
		start++
	}
	end := len(cleaned)
	for end > start && cleaned[end-1] == "" {
		end--
	}
	if start >= end {
		return []string{""}
	}
	return cleaned[start:end]
}

func measureLinesWidth(lines []string) int {
	maxW := 0
	for _, l := range lines {
		if n := utf8.RuneCountInString(l); n > maxW {
			maxW = n
		}
	}
	return maxW
}

func bannerRowColor(rowIdx, totalRows int, override ansi.Color, theme Theme) ansi.Color {
	var zero ansi.Color
	if override != zero {
		return override
	}
	if totalRows >= 2 && theme.BannerAccent != zero && rowIdx >= totalRows/2 {
		return theme.BannerAccent
	}
	return theme.BannerFG
}

func drawCenteredBannerLine(c *ansi.Canvas, innerX, y, innerW int, line string, blockW int, fg, bg ansi.Color) {
	if innerW <= 0 || line == "" {
		return
	}
	runes := []rune(line)
	startOff := 0
	srcStart := 0
	if blockW <= innerW {
		startOff = (innerW - blockW) / 2
	} else {
		// Center-crop overly wide banners cleanly so they never breach frame borders.
		srcStart = (blockW - innerW) / 2
	}

	for col := 0; col < innerW; col++ {
		srcIdx := srcStart + (col - startOff)
		if srcIdx < 0 || srcIdx >= len(runes) {
			continue
		}
		r := runes[srcIdx]
		if r == ' ' {
			continue
		}
		c.Set(innerX+col, y, makeCell(r, fg, bg, false, false))
	}
}

func innerPad(innerW int) int {
	switch {
	case innerW >= 50:
		return 2
	case innerW >= 12:
		return 1
	default:
		return 0
	}
}

// finalizeCanvas sets canonical Canvas metadata and populates a SAUCE 00.5 record
// reflecting exact dimensions, font, iCE color usage, and author/group fields.
func finalizeCanvas(c *ansi.Canvas, title, author, group, date string) {
	if c == nil {
		return
	}
	usesBrightBG := false
	for i := range c.Cells {
		bg := c.Cells[i].BG
		if bg.Kind == ansi.ColorIndexed16 && bg.Index >= 8 {
			usesBrightBG = true
			break
		}
	}

	c.Encoding = cp437.CP437
	c.Format = "ans"
	c.FontName = "IBM VGA"
	c.ICEColors = usesBrightBG
	c.NinePixel = false
	c.Aspect = "square"

	if strings.TrimSpace(date) == "" {
		date = time.Now().UTC().Format("20060102")
	}

	c.Sauce = &sauce.Record{
		Version:  sauce.Version00,
		Title:    truncateRunes(strings.TrimSpace(title), 35),
		Author:   truncateRunes(strings.TrimSpace(author), 20),
		Group:    truncateRunes(strings.TrimSpace(group), 20),
		Date:     truncateRunes(strings.TrimSpace(date), 8),
		DataType: sauce.DataTypeCharacter,
		FileType: sauce.FileTypeANSi,
		TInfo1:   uint16(c.Width),
		TInfo2:   uint16(c.Height),
		TFlags:   sauce.NewANSiFlags(usesBrightBG, sauce.LetterSpacing8px, sauce.AspectRatioSquare),
		TInfoS:   "IBM VGA",
	}
}
