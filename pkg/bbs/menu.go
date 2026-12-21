package bbs

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
)

// MenuItem describes a single interactive option in a BBS menu screen.
type MenuItem struct {
	Key         string // Hotkey character or short code shown inside [K]
	Label       string // Primary option label
	Description string // Optional secondary description
	ActionID    string // Interactive callback identifier (for Slack/Mattermost buttons)
	Value       string // Optional action payload value
}

// MenuSpec configures ComposeMenu.
type MenuSpec struct {
	Title         string
	TitleAlign    TitleAlign
	Subtitle      string     // Optional subtitle line below banner (supports BBS color markup)
	Banner        string     // Optional FIGlet banner text
	BannerFont    string     // Optional pkg/figlet font name; empty auto-fits "standard" or "small"
	BannerColor   ansi.Color // Optional solid color override for banner
	Items         []MenuItem
	SelectedIndex int        // -1 for none; 0..len(Items)-1 highlights that item with a VGA lightbar
	Columns       int        // 1 or 2 (defaults to 1)
	Width         int        // Total canvas width in columns (0 defaults to 68)
	Frame         FrameStyle // Defaults to FrameDouble when empty
	Shadow        bool       // Draws classic DOS ▒ right+bottom drop shadow within Width
	Theme         Theme      // Defaults to ThemeClassicBBS; Theme{Name: "..."} resolves built-in preset
	Prompt        string     // Optional bottom command prompt (e.g. "COMMAND [M,F,D,W,?,G]: _")
	Footer        string     // Optional status footer bar embedded in bottom frame border
	FooterAlign   TitleAlign
	Author        string // SAUCE Author metadata
	Group         string // SAUCE Group metadata
	Date          string // Optional SAUCE Date (CCYYMMDD)
}

// DefaultPrompt builds a classic BBS command prompt string from items' hotkeys,
// e.g. "COMMAND [M,F,D,W,?,G]: _".
func DefaultPrompt(items []MenuItem) string {
	keys := make([]string, 0, len(items))
	for _, it := range items {
		k := strings.TrimSpace(it.Key)
		if k != "" {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return "COMMAND: _"
	}
	return fmt.Sprintf("COMMAND [%s]: _", strings.Join(keys, ","))
}

// ComposeMenu renders a compact, razor-sharp CRT BBS interactive menu screen
// onto an *ansi.Canvas with colored [K] hotkeys, optional VGA lightbar
// selection on SelectedIndex, 1- or 2-column layout, framed borders/shadow,
// and populated *sauce.Record metadata.
func ComposeMenu(spec MenuSpec) (*ansi.Canvas, error) {
	if spec.Width < 0 {
		return nil, fmt.Errorf("%w: %d", ErrInvalidWidth, spec.Width)
	}
	width := spec.Width
	if width == 0 {
		width = DefaultMenuWidth
	}
	if width < MinComposerWidth {
		width = MinComposerWidth
	}

	frame, err := ParseFrameStyle(string(spec.Frame))
	if err != nil {
		return nil, err
	}
	theme, err := normalizeTheme(spec.Theme)
	if err != nil {
		return nil, err
	}

	hasBorder := frame.HasBorder()
	hasShadow := spec.Shadow && hasBorder && width >= 6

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

	// Determine active column count (1 or 2).
	cols := 1
	if spec.Columns >= 2 && contentW >= 34 {
		cols = 2
	}

	// 1. Render optional FIGlet banner.
	var bannerLines []string
	if strings.TrimSpace(spec.Banner) != "" {
		bannerAvail := innerW
		if innerW >= 10 {
			bannerAvail = innerW - 2
		}
		bannerLines, err = renderBannerLines(spec.Banner, spec.BannerFont, bannerAvail)
		if err != nil {
			return nil, err
		}
	}

	// 2. Wrap optional subtitle (supports BBS markup).
	var subtitleLines [][]StyledSpan
	if strings.TrimSpace(spec.Subtitle) != "" {
		subSpans := ParseMarkup(spec.Subtitle, MarkupOptions{
			DefaultFG: theme.SubtitleFG,
			DefaultBG: theme.PanelBG,
		})
		subtitleLines = WrapStyled(subSpans, contentW)
	}

	// 3. Plan item rows.
	itemRows := 0
	if len(spec.Items) > 0 {
		if cols == 2 {
			itemRows = (len(spec.Items) + 1) / 2
		} else {
			itemRows = len(spec.Items)
		}
	}

	// 4. Plan vertical layout.
	type rowKind uint8
	const (
		mRowBlank rowKind = iota
		mRowUnframedTitle
		mRowBanner
		mRowSubtitle
		mRowDivider
		mRowItem
		mRowPrompt
		mRowUnframedFooter
	)
	type plannedRow struct {
		kind rowKind
		idx  int
	}

	var plan []plannedRow

	if !hasBorder && spec.Title != "" {
		plan = append(plan, plannedRow{kind: mRowUnframedTitle})
		plan = append(plan, plannedRow{kind: mRowDivider})
	}

	hasHeader := len(bannerLines) > 0 || len(subtitleLines) > 0
	for i := range bannerLines {
		plan = append(plan, plannedRow{kind: mRowBanner, idx: i})
	}
	for i := range subtitleLines {
		plan = append(plan, plannedRow{kind: mRowSubtitle, idx: i})
	}
	if hasHeader {
		plan = append(plan, plannedRow{kind: mRowDivider})
	}

	// Items section with clean top/bottom breathing rows.
	if itemRows > 0 {
		plan = append(plan, plannedRow{kind: mRowBlank})
		for r := 0; r < itemRows; r++ {
			plan = append(plan, plannedRow{kind: mRowItem, idx: r})
		}
		plan = append(plan, plannedRow{kind: mRowBlank})
	} else {
		plan = append(plan, plannedRow{kind: mRowBlank})
	}

	// Optional prompt bar.
	if strings.TrimSpace(spec.Prompt) != "" {
		plan = append(plan, plannedRow{kind: mRowDivider})
		plan = append(plan, plannedRow{kind: mRowPrompt})
	}

	if !hasBorder && spec.Footer != "" {
		plan = append(plan, plannedRow{kind: mRowDivider})
		plan = append(plan, plannedRow{kind: mRowUnframedFooter})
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

	titleAlign := resolveTitleAlign(spec.TitleAlign, AlignLeft)
	footerAlign := resolveTitleAlign(spec.FooterAlign, AlignCenter)

	frameOpts := FrameOptions{
		Style:       frame,
		Shadow:      hasShadow,
		Title:       spec.Title,
		TitleAlign:  titleAlign,
		Footer:      spec.Footer,
		FooterAlign: footerAlign,
		Theme:       theme,
	}

	if hasBorder {
		DrawFrame(c, 0, 0, panelW, panelH, frameOpts)
	} else {
		FillRect(c, 0, 0, panelW, panelH, theme.BodyFG, theme.PanelBG)
	}

	// Compute alignment metrics for menu items.
	maxKeyLen := 0
	maxLabelLen := 0
	hasDesc := false
	for _, it := range spec.Items {
		if n := utf8.RuneCountInString(strings.TrimSpace(it.Key)); n > maxKeyLen {
			maxKeyLen = n
		}
		if n := utf8.RuneCountInString(it.Label); n > maxLabelLen {
			maxLabelLen = n
		}
		if strings.TrimSpace(it.Description) != "" {
			hasDesc = true
		}
	}

	// Cap label alignment column in 1-column mode so descriptions remain legible.
	keyPrefixW := 2 // "► " or "  "
	if maxKeyLen > 0 {
		keyPrefixW += maxKeyLen + 3 // "[" + key + "] "
	}
	descAlignCol := maxLabelLen
	if cols == 1 && hasDesc {
		maxAllowedLabel := contentW - keyPrefixW - 15
		if maxAllowedLabel < 8 {
			maxAllowedLabel = 8
		}
		if descAlignCol > maxAllowedLabel {
			descAlignCol = maxAllowedLabel
		}
	}

	bannerVisualW := measureLinesWidth(bannerLines)

	for rowPos, pr := range plan {
		y := bodyStartY + rowPos
		switch pr.kind {
		case mRowBlank:
			// Already filled with PanelBG.
		case mRowUnframedTitle:
			drawUnframedBadge(c, 0, y, panelW, spec.Title, titleAlign, theme.TitleFG, theme.TitleBG, theme.BorderAccent, theme.PanelBG)
		case mRowUnframedFooter:
			drawUnframedBadge(c, 0, y, panelW, spec.Footer, footerAlign, theme.FooterFG, theme.FooterBG, theme.BorderAccent, theme.PanelBG)
		case mRowDivider:
			DrawDivider(c, 0, y, panelW, "", frameOpts)
		case mRowBanner:
			fg := bannerRowColor(pr.idx, len(bannerLines), spec.BannerColor, theme)
			drawCenteredBannerLine(c, innerX, y, innerW, bannerLines[pr.idx], bannerVisualW, fg, theme.PanelBG)
		case mRowSubtitle:
			line := subtitleLines[pr.idx]
			lineW := spansRuneLen(line)
			sx := contentX
			if lineW < contentW {
				sx += (contentW - lineW) / 2
			}
			DrawSpans(c, sx, y, contentW, line)
		case mRowItem:
			if cols == 1 {
				itemIdx := pr.idx
				selected := spec.SelectedIndex >= 0 && spec.SelectedIndex == itemIdx
				drawMenuSlot(c, contentX, y, contentW, spec.Items[itemIdx], maxKeyLen, descAlignCol, true, selected, theme)
			} else {
				gutter := 2
				colW := (contentW - gutter) / 2
				leftIdx := pr.idx * 2
				if leftIdx < len(spec.Items) {
					selected := spec.SelectedIndex >= 0 && spec.SelectedIndex == leftIdx
					drawMenuSlot(c, contentX, y, colW, spec.Items[leftIdx], maxKeyLen, 0, false, selected, theme)
				}
				rightIdx := leftIdx + 1
				if rightIdx < len(spec.Items) {
					selected := spec.SelectedIndex >= 0 && spec.SelectedIndex == rightIdx
					drawMenuSlot(c, contentX+colW+gutter, y, colW, spec.Items[rightIdx], maxKeyLen, 0, false, selected, theme)
				}
			}
		case mRowPrompt:
			drawMenuPrompt(c, contentX, y, contentW, spec.Prompt, theme)
		}
	}

	sauceTitle := spec.Title
	if sauceTitle == "" {
		sauceTitle = spec.Banner
	}
	finalizeCanvas(c, sauceTitle, spec.Author, spec.Group, spec.Date)
	return c, nil
}

// drawMenuSlot renders a single menu option inside [x, x+slotW) at row y.
// When selected is true, it fills the full slot with resolved lightbar colors
// (Theme.SelectedFG on Theme.SelectedBG) and sets Cell.Reverse = true metadata.
func drawMenuSlot(c *ansi.Canvas, x, y, slotW int, item MenuItem, maxKeyLen, descAlignCol int, alignDesc bool, selected bool, theme Theme) {
	if slotW <= 0 {
		return
	}

	bg := theme.PanelBG
	labelFG := theme.ItemFG
	descFG := theme.ItemDescFG
	bracketFG := theme.KeyBracketFG
	keyFG := theme.KeyFG
	sepFG := theme.MutedFG
	rev := false

	if selected {
		bg = theme.SelectedBG
		labelFG = theme.SelectedFG
		descFG = theme.SelectedFG
		bracketFG = theme.SelectedFG
		keyFG = theme.SelectedKeyFG
		sepFG = theme.SelectedKeyFG
		rev = true

		// Paint the full lightbar highlight across the item slot.
		barCell := makeCell(' ', labelFG, bg, false, true)
		for col := 0; col < slotW; col++ {
			c.Set(x+col, y, barCell)
		}
	}

	pos := 0
	end := slotW

	// Selection pointer: CP437 0x10 ('►') on selected item, blank spaces otherwise.
	if pos < end {
		if selected {
			c.Set(x+pos, y, makeCP437Cell(0x10, keyFG, bg, false, rev))
		}
		pos++
	}
	if pos < end {
		pos++ // space after indicator
	}

	// Colored [K] hotkey badge (padded to maxKeyLen so labels align vertically).
	if maxKeyLen > 0 && pos < end {
		keyStr := strings.TrimSpace(item.Key)
		if keyStr != "" {
			c.Set(x+pos, y, makeCell('[', bracketFG, bg, false, rev))
			pos++
			keyRunes := []rune(keyStr)
			for i := 0; i < maxKeyLen && pos < end; i++ {
				if i < len(keyRunes) {
					c.Set(x+pos, y, makeCell(keyRunes[i], keyFG, bg, false, rev))
				} else {
					c.Set(x+pos, y, makeCell(' ', keyFG, bg, false, rev))
				}
				pos++
			}
			if pos < end {
				c.Set(x+pos, y, makeCell(']', bracketFG, bg, false, rev))
				pos++
			}
			if pos < end {
				pos++ // space after ']'
			}
		} else {
			// Preserve column alignment for keyless items alongside keyed items.
			pos += maxKeyLen + 3
			if pos > end {
				pos = end
			}
		}
	}

	// Item label.
	labelStart := pos
	labelRunes := []rune(item.Label)
	maxLabelRoom := end - pos
	if alignDesc && descAlignCol > 0 && strings.TrimSpace(item.Description) != "" && descAlignCol < maxLabelRoom {
		maxLabelRoom = descAlignCol
	}
	for i := 0; i < len(labelRunes) && i < maxLabelRoom && pos < end; i++ {
		c.Set(x+pos, y, makeCell(labelRunes[i], labelFG, bg, false, rev))
		pos++
	}

	// Optional description separated by CP437 middle dot ('·', 0xFA).
	desc := strings.TrimSpace(item.Description)
	if desc == "" {
		return
	}
	if alignDesc && descAlignCol > 0 {
		target := labelStart + descAlignCol
		if target > pos {
			pos = target
		}
	}

	// Require at least " · " (3) + 1 char of description to render cleanly.
	if pos+4 > end {
		return
	}
	pos++ // leading space
	c.Set(x+pos, y, makeCP437Cell(0xFA, sepFG, bg, false, rev))
	pos++
	pos++ // trailing space

	for _, r := range desc {
		if pos >= end {
			break
		}
		c.Set(x+pos, y, makeCell(r, descFG, bg, false, rev))
		pos++
	}
}

// drawMenuPrompt renders the bottom interactive command prompt row.
// If prompt contains explicit BBS color markup, it is rendered with those
// colors; otherwise, bracketed hotkey lists ([M,F,D,...]) and trailing cursor
// glyphs ('_' or '█') receive classic BBS prompt accent colors.
func drawMenuPrompt(c *ansi.Canvas, x, y, maxW int, prompt string, theme Theme) {
	if maxW <= 0 || prompt == "" {
		return
	}

	mOpts := MarkupOptions{
		DefaultFG: theme.PromptFG,
		DefaultBG: theme.PanelBG,
	}
	if StripMarkup(prompt, mOpts) != prompt {
		spans := ParseMarkup(prompt, mOpts)
		DrawSpans(c, x, y, maxW, spans)
		return
	}

	runes := []rune(prompt)
	inBracket := false
	for i, r := range runes {
		if i >= maxW {
			break
		}
		if r == '\n' || r == '\r' {
			break
		}
		fg := theme.PromptFG
		switch {
		case r == '[':
			fg = theme.KeyBracketFG
			inBracket = true
		case r == ']':
			fg = theme.KeyBracketFG
			inBracket = false
		case inBracket:
			if r == ',' || r == '/' || r == ' ' {
				fg = theme.MutedFG
			} else {
				fg = theme.KeyFG
			}
		case i == len(runes)-1 && (r == '_' || r == '█' || r == '▌'):
			fg = theme.PromptAccent
		}
		c.Set(x+i, y, makeCell(r, fg, theme.PanelBG, false, false))
	}
}
