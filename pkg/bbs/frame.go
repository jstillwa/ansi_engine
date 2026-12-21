package bbs

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
)

// ErrUnknownFrameStyle is returned by ParseFrameStyle for unrecognized names.
var ErrUnknownFrameStyle = errors.New("bbs: unknown frame style")

// FrameStyle selects a CP437 box-drawing border preset.
type FrameStyle string

const (
	// FrameSingle uses CP437 single-line box drawing (┌─┐ │ └─┘).
	FrameSingle FrameStyle = "single"
	// FrameDouble uses classic 90s BBS double-line box drawing (╔═╗ ║ ╚═╝).
	FrameDouble FrameStyle = "double"
	// FrameMixedH uses double horizontal / single vertical (╒═╕ │ ╘═╛), classic DOS modal style.
	FrameMixedH FrameStyle = "mixed-h"
	// FrameMixedV uses single horizontal / double vertical (╓─╖ ║ ╙─╜).
	FrameMixedV FrameStyle = "mixed-v"
	// FrameBlock uses heavy CP437 solid & half-block borders (█▀▄).
	FrameBlock FrameStyle = "block"
	// FrameNone disables outer box borders.
	FrameNone FrameStyle = "none"
)

// DefaultShadowGlyph is the default CP437 drop-shadow glyph ('▒', 0xB1).
// Callers may override FrameOptions.ShadowGlyph with 0xB0 ('░') or 0xB2 ('▓').
const DefaultShadowGlyph byte = 0xB1

// FrameGlyphs holds the exact CP437 byte codes for a box-drawing frame preset.
type FrameGlyphs struct {
	TopLeft     byte
	TopRight    byte
	BottomLeft  byte
	BottomRight byte
	Top         byte
	Bottom      byte
	Left        byte
	Right       byte
	Divider     byte
	TeeLeft     byte
	TeeRight    byte
	TeeTop      byte
	TeeBottom   byte
	Cross       byte
}

// ListFrameStyles returns all supported FrameStyle presets in canonical order.
func ListFrameStyles() []FrameStyle {
	return []FrameStyle{
		FrameSingle,
		FrameDouble,
		FrameMixedH,
		FrameMixedV,
		FrameBlock,
		FrameNone,
	}
}

// ParseFrameStyle parses a frame style name (case-insensitive).
// An empty string returns FrameDouble.
func ParseFrameStyle(s string) (FrameStyle, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "double", "dbl":
		return FrameDouble, nil
	case "single", "sng", "thin":
		return FrameSingle, nil
	case "mixed-h", "mixed_h", "mixedh", "dos", "norton":
		return FrameMixedH, nil
	case "mixed-v", "mixed_v", "mixedv":
		return FrameMixedV, nil
	case "block", "heavy", "solid":
		return FrameBlock, nil
	case "none", "off", "plain":
		return FrameNone, nil
	default:
		return "", fmt.Errorf("%w %q (available: single, double, mixed-h, mixed-v, block, none)", ErrUnknownFrameStyle, s)
	}
}

// HasBorder reports whether the frame style draws an outer border box.
func (fs FrameStyle) HasBorder() bool {
	return fs != FrameNone
}

// Glyphs returns the CP437 byte table for fs. Unknown or empty styles default
// to FrameDouble.
func (fs FrameStyle) Glyphs() FrameGlyphs {
	switch fs {
	case FrameSingle:
		return FrameGlyphs{
			TopLeft: 0xDA, TopRight: 0xBF, // ┌ ┐
			BottomLeft: 0xC0, BottomRight: 0xD9, // └ ┘
			Top: 0xC4, Bottom: 0xC4, // ─ ─
			Left: 0xB3, Right: 0xB3, // │ │
			Divider: 0xC4,                 // ─
			TeeLeft: 0xC3, TeeRight: 0xB4, // ├ ┤
			TeeTop: 0xC2, TeeBottom: 0xC1, // ┬ ┴
			Cross: 0xC5, // ┼
		}
	case FrameMixedH:
		return FrameGlyphs{
			TopLeft: 0xD5, TopRight: 0xB8, // ╒ ╕
			BottomLeft: 0xD4, BottomRight: 0xBE, // ╘ ╛
			Top: 0xCD, Bottom: 0xCD, // ═ ═
			Left: 0xB3, Right: 0xB3, // │ │
			Divider: 0xCD,                 // ═
			TeeLeft: 0xC6, TeeRight: 0xB5, // ╞ ╡
			TeeTop: 0xD1, TeeBottom: 0xCF, // ╤ ╧
			Cross: 0xD8, // ╪
		}
	case FrameMixedV:
		return FrameGlyphs{
			TopLeft: 0xD6, TopRight: 0xB7, // ╓ ╖
			BottomLeft: 0xD3, BottomRight: 0xBD, // ╙ ╜
			Top: 0xC4, Bottom: 0xC4, // ─ ─
			Left: 0xBA, Right: 0xBA, // ║ ║
			Divider: 0xC4,                 // ─
			TeeLeft: 0xC7, TeeRight: 0xB6, // ╟ ╢
			TeeTop: 0xD2, TeeBottom: 0xD0, // ╥ ╨
			Cross: 0xD7, // ╫
		}
	case FrameBlock:
		return FrameGlyphs{
			TopLeft: 0xDB, TopRight: 0xDB, // █ █
			BottomLeft: 0xDB, BottomRight: 0xDB, // █ █
			Top: 0xDF, Bottom: 0xDC, // ▀ ▄
			Left: 0xDB, Right: 0xDB, // █ █
			Divider: 0xC4,                 // ─
			TeeLeft: 0xDB, TeeRight: 0xDB, // █ █
			TeeTop: 0xDF, TeeBottom: 0xDC, // ▀ ▄
			Cross: 0xDB, // █
		}
	case FrameNone:
		return FrameGlyphs{
			Top: ' ', Bottom: ' ',
			Left: ' ', Right: ' ',
			Divider: 0xC4, // ─
		}
	default: // FrameDouble
		return FrameGlyphs{
			TopLeft: 0xC9, TopRight: 0xBB, // ╔ ╗
			BottomLeft: 0xC8, BottomRight: 0xBC, // ╚ ╝
			Top: 0xCD, Bottom: 0xCD, // ═ ═
			Left: 0xBA, Right: 0xBA, // ║ ║
			Divider: 0xCD,                 // ═
			TeeLeft: 0xCC, TeeRight: 0xB9, // ╠ ╣
			TeeTop: 0xCB, TeeBottom: 0xCA, // ╦ ╩
			Cross: 0xCE, // ╬
		}
	}
}

// TitleAlign controls horizontal placement of embedded border titles and footers.
type TitleAlign uint8

const (
	// AlignDefault selects the classic BBS default for the border slot:
	// left-aligned for top titles (╔══[ TITLE ]═════╗) and centered for bottom
	// status footers (╚══[ 28800 BPS | CP437 | ANSI-BBS ]══╝).
	AlignDefault TitleAlign = iota
	// AlignLeft embeds the badge near the left corner (e.g. ╔══[ TITLE ]═════╗).
	AlignLeft
	// AlignCenter centers the badge along the border (e.g. ╔════[ TITLE ]════╗).
	AlignCenter
	// AlignRight embeds the badge near the right corner (e.g. ╔═════[ TITLE ]══╗).
	AlignRight
)

func resolveTitleAlign(align TitleAlign, fallback TitleAlign) TitleAlign {
	if align == AlignDefault {
		return fallback
	}
	return align
}

// FrameOptions configures framed panel drawing onto an *ansi.Canvas.
type FrameOptions struct {
	Style       FrameStyle
	Shadow      bool
	ShadowGlyph byte // defaults to DefaultShadowGlyph (0xB1 '▒'); 0xB0 ('░') also classic
	Title       string
	TitleAlign  TitleAlign
	Footer      string
	FooterAlign TitleAlign
	Theme       Theme
}

func resolveFrameOptions(opts FrameOptions) FrameOptions {
	if opts.Style == "" {
		opts.Style = FrameDouble
	}
	if opts.ShadowGlyph == 0 {
		opts.ShadowGlyph = DefaultShadowGlyph
	}
	if opts.Theme.colorsAreZero() {
		if strings.TrimSpace(opts.Theme.Name) != "" {
			opts.Theme = ResolveTheme(opts.Theme.Name)
		} else {
			opts.Theme = DefaultTheme()
		}
	}
	return opts
}

// FillRect fills the rectangle [x, x+w) x [y, y+h) on c with spaces using fg/bg.
func FillRect(c *ansi.Canvas, x, y, w, h int, fg, bg ansi.Color) {
	if c == nil || w <= 0 || h <= 0 {
		return
	}
	blank := makeCell(' ', fg, bg, false, false)
	for row := y; row < y+h; row++ {
		if row < 0 {
			continue
		}
		for col := x; col < x+w; col++ {
			if col < 0 || col >= c.Width {
				continue
			}
			c.Set(col, row, blank)
		}
	}
}

// DrawFrame draws a framed panel of size w x h at top-left (x, y) on c,
// filling the panel interior with Theme.PanelBG, drawing the top/bottom/side
// borders with optional embedded Title and Footer badges, and drawing an
// optional DOS drop shadow (2 columns right, 1 row bottom) outside [x, x+w) x [y, y+h).
func DrawFrame(c *ansi.Canvas, x, y, w, h int, opts FrameOptions) {
	if c == nil || w <= 0 || h <= 0 {
		return
	}
	opts = resolveFrameOptions(opts)
	theme := opts.Theme

	// Fill panel background first so interior cells inherit PanelBG.
	FillRect(c, x, y, w, h, theme.BodyFG, theme.PanelBG)

	if !opts.Style.HasBorder() {
		if opts.Title != "" && h >= 1 {
			drawUnframedBadge(c, x, y, w, opts.Title, resolveTitleAlign(opts.TitleAlign, AlignLeft), theme.TitleFG, theme.TitleBG, theme.BorderAccent, theme.PanelBG)
		}
		if opts.Footer != "" && h >= 2 {
			drawUnframedBadge(c, x, y+h-1, w, opts.Footer, resolveTitleAlign(opts.FooterAlign, AlignCenter), theme.FooterFG, theme.FooterBG, theme.BorderAccent, theme.PanelBG)
		}
		return
	}

	if w < 2 || h < 2 {
		return
	}

	glyphs := opts.Style.Glyphs()

	DrawBorderTop(c, x, y, w, opts.Title, opts)
	DrawBorderBottom(c, x, y+h-1, w, opts.Footer, opts)

	leftCell := makeCP437Cell(glyphs.Left, theme.BorderFG, theme.PanelBG, false, false)
	rightCell := makeCP437Cell(glyphs.Right, theme.BorderFG, theme.PanelBG, false, false)
	for row := y + 1; row < y+h-1; row++ {
		c.Set(x, row, leftCell)
		c.Set(x+w-1, row, rightCell)
	}

	if opts.Shadow {
		DrawShadow(c, x, y, w, h, theme.ShadowFG, theme.ShadowBG, opts.ShadowGlyph)
	}
}

// DrawBorderTop draws a top box-drawing border across [x, x+w) at row y with
// an optional embedded badge: ╔══[ TITLE ]══════╗.
func DrawBorderTop(c *ansi.Canvas, x, y, w int, title string, opts FrameOptions) {
	if c == nil || w < 2 {
		return
	}
	opts = resolveFrameOptions(opts)
	theme := opts.Theme
	if !opts.Style.HasBorder() {
		if title != "" {
			drawUnframedBadge(c, x, y, w, title, resolveTitleAlign(opts.TitleAlign, AlignLeft), theme.TitleFG, theme.TitleBG, theme.BorderAccent, theme.PanelBG)
		}
		return
	}

	g := opts.Style.Glyphs()
	c.Set(x, y, makeCP437Cell(g.TopLeft, theme.BorderFG, theme.PanelBG, false, false))
	c.Set(x+w-1, y, makeCP437Cell(g.TopRight, theme.BorderFG, theme.PanelBG, false, false))
	horiz := makeCP437Cell(g.Top, theme.BorderFG, theme.PanelBG, false, false)
	for col := x + 1; col < x+w-1; col++ {
		c.Set(col, y, horiz)
	}

	if title != "" {
		drawEmbeddedBadge(c, x, y, w, title, resolveTitleAlign(opts.TitleAlign, AlignLeft), theme.TitleFG, theme.TitleBG, theme.BorderAccent, theme.PanelBG)
	}
}

// DrawBorderBottom draws a bottom box-drawing border across [x, x+w) at row y
// with an optional embedded status footer: ╚══[ 28800 BPS | CP437 | ANSI-BBS ]══╝.
func DrawBorderBottom(c *ansi.Canvas, x, y, w int, footer string, opts FrameOptions) {
	if c == nil || w < 2 {
		return
	}
	opts = resolveFrameOptions(opts)
	theme := opts.Theme
	if !opts.Style.HasBorder() {
		if footer != "" {
			drawUnframedBadge(c, x, y, w, footer, resolveTitleAlign(opts.FooterAlign, AlignCenter), theme.FooterFG, theme.FooterBG, theme.BorderAccent, theme.PanelBG)
		}
		return
	}

	g := opts.Style.Glyphs()
	c.Set(x, y, makeCP437Cell(g.BottomLeft, theme.BorderFG, theme.PanelBG, false, false))
	c.Set(x+w-1, y, makeCP437Cell(g.BottomRight, theme.BorderFG, theme.PanelBG, false, false))
	horiz := makeCP437Cell(g.Bottom, theme.BorderFG, theme.PanelBG, false, false)
	for col := x + 1; col < x+w-1; col++ {
		c.Set(col, y, horiz)
	}

	if footer != "" {
		drawEmbeddedBadge(c, x, y, w, footer, resolveTitleAlign(opts.FooterAlign, AlignCenter), theme.FooterFG, theme.FooterBG, theme.BorderAccent, theme.PanelBG)
	}
}

// DrawDivider draws an internal horizontal divider across [x, x+w) at row y
// using the frame style's tee connectors (e.g. ╠══════╣) and optional embedded
// section label (e.g. ╠══[ DETAILS ]══════╣).
func DrawDivider(c *ansi.Canvas, x, y, w int, label string, opts FrameOptions) {
	if c == nil || w <= 0 {
		return
	}
	opts = resolveFrameOptions(opts)
	theme := opts.Theme
	g := opts.Style.Glyphs()

	if !opts.Style.HasBorder() {
		div := makeCP437Cell(g.Divider, theme.DividerFG, theme.PanelBG, false, false)
		for col := x; col < x+w; col++ {
			c.Set(col, y, div)
		}
		if label != "" && w >= 6 {
			drawEmbeddedBadge(c, x, y, w, label, AlignLeft, theme.TitleFG, theme.TitleBG, theme.BorderAccent, theme.PanelBG)
		}
		return
	}

	if w < 2 {
		return
	}

	c.Set(x, y, makeCP437Cell(g.TeeLeft, theme.BorderFG, theme.PanelBG, false, false))
	c.Set(x+w-1, y, makeCP437Cell(g.TeeRight, theme.BorderFG, theme.PanelBG, false, false))
	div := makeCP437Cell(g.Divider, theme.DividerFG, theme.PanelBG, false, false)
	for col := x + 1; col < x+w-1; col++ {
		c.Set(col, y, div)
	}

	if label != "" {
		drawEmbeddedBadge(c, x, y, w, label, AlignLeft, theme.TitleFG, theme.TitleBG, theme.BorderAccent, theme.PanelBG)
	}
}

// DrawShadow draws an authentic DOS right + bottom drop shadow outside the box
// [x, x+w) x [y, y+h): 2 columns wide on the right (rows y+1..y+h) and 1 row
// tall across the bottom (cols x+2..x+w+2), using CP437 shading glyph ░ or ▒.
func DrawShadow(c *ansi.Canvas, x, y, w, h int, fg, bg ansi.Color, glyph byte) {
	if c == nil || w <= 0 || h <= 0 {
		return
	}
	if glyph == 0 {
		glyph = DefaultShadowGlyph
	}
	shadowCell := makeCP437Cell(glyph, fg, bg, false, false)

	// Right drop shadow: 2 columns wide starting 1 row down from top-right corner.
	for row := y + 1; row <= y+h; row++ {
		c.Set(x+w, row, shadowCell)
		c.Set(x+w+1, row, shadowCell)
	}
	// Bottom drop shadow: 1 row tall, indented 2 columns from bottom-left corner.
	for col := x + 2; col < x+w; col++ {
		c.Set(col, y+h, shadowCell)
	}
}

// FieldRowOptions configures DrawFieldRow for key-value metadata rows.
type FieldRowOptions struct {
	KeyWidth int // Aligned column width for the key label; defaults to rune length of key
	Theme    Theme
	Markup   *MarkupOptions // Optional markup settings for value; defaults to Theme.FieldValFG on PanelBG
}

// DrawFieldRow writes a key-value metadata row starting at (x, y) within maxW
// columns, wrapping colorized value text cleanly onto subsequent rows aligned
// under the value column. Returns the number of rows consumed (at least 1).
func DrawFieldRow(c *ansi.Canvas, x, y, maxW int, key, value string, opts FieldRowOptions) int {
	if c == nil || maxW <= 0 {
		return 0
	}
	theme := opts.Theme
	if theme.colorsAreZero() {
		if strings.TrimSpace(theme.Name) != "" {
			theme = ResolveTheme(theme.Name)
		} else {
			theme = DefaultTheme()
		}
	}

	keyRunes := []rune(key)
	keyW := opts.KeyWidth
	if keyW <= 0 {
		keyW = len(keyRunes)
	}
	// Ensure value always has meaningful room even on narrow widths.
	if maxW > 8 && keyW > maxW-6 {
		keyW = maxW - 6
	}
	if keyW < 1 {
		keyW = 1
	}

	// Render key label (truncated to keyW if necessary).
	for i := 0; i < len(keyRunes) && i < keyW; i++ {
		c.Set(x+i, y, makeCell(keyRunes[i], theme.FieldKeyFG, theme.PanelBG, false, false))
	}

	sepX := x + keyW
	if sepX+2 < x+maxW {
		c.Set(sepX, y, makeCell(' ', theme.MutedFG, theme.PanelBG, false, false))
		c.Set(sepX+1, y, makeCell(':', theme.MutedFG, theme.PanelBG, false, false))
		c.Set(sepX+2, y, makeCell(' ', theme.MutedFG, theme.PanelBG, false, false))
	} else if sepX < x+maxW {
		c.Set(sepX, y, makeCell(':', theme.MutedFG, theme.PanelBG, false, false))
	}

	valX := sepX + 3
	valW := maxW - (valX - x)
	if valW <= 0 {
		return 1
	}

	mOpts := MarkupOptions{
		DefaultFG: theme.FieldValFG,
		DefaultBG: theme.PanelBG,
	}
	if opts.Markup != nil {
		mOpts = *opts.Markup
	}

	spans := ParseMarkup(value, mOpts)
	wrapped := WrapStyled(spans, valW)
	if len(wrapped) == 0 {
		return 1
	}
	for rowIdx, line := range wrapped {
		DrawSpans(c, valX, y+rowIdx, valW, line)
	}
	return len(wrapped)
}

// DrawText writes plain text at (x, y) clipped to maxW columns using resolved
// fg/bg colors.
func DrawText(c *ansi.Canvas, x, y, maxW int, text string, fg, bg ansi.Color, blink bool) int {
	if c == nil || maxW <= 0 {
		return 0
	}
	col := 0
	for _, r := range text {
		if col >= maxW {
			break
		}
		if r == '\n' || r == '\r' {
			break
		}
		c.Set(x+col, y, makeCell(r, fg, bg, blink, false))
		col++
	}
	return col
}

// DrawSpans writes styled spans sequentially at (x, y), clipped to maxW columns.
// Returns the number of cells written.
func DrawSpans(c *ansi.Canvas, x, y, maxW int, spans []StyledSpan) int {
	if c == nil || maxW <= 0 {
		return 0
	}
	col := 0
	for _, sp := range spans {
		for _, r := range sp.Text {
			if col >= maxW {
				return col
			}
			if r == '\n' || r == '\r' {
				continue
			}
			c.Set(x+col, y, makeCell(r, sp.FG, sp.BG, sp.Blink, false))
			col++
		}
	}
	return col
}

// drawEmbeddedBadge draws `[ TITLE ]` embedded into a horizontal border row
// spanning [x, x+w), leaving at least the corner cells intact.
func drawEmbeddedBadge(c *ansi.Canvas, x, y, w int, label string, align TitleAlign, fg, bg, bracketFG, panelBG ansi.Color) {
	if w < 6 {
		return
	}
	// Strip any newlines and trim outer spaces so badges stay single-line.
	clean := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(label, "\r", " "), "\n", " "))
	if clean == "" {
		return
	}

	// Reserve corners (2) + minimum 1 horizontal border cell on each side (2) + "[ " + " ]" (4) = 8.
	// On very tight boxes (6..8 cols), drop inner spaces and use "[X]".
	padSpaces := true
	overhead := 8 // corners(2) + minBorder(2) + "[ "(2) + " ]"(2)
	if w < 10 {
		padSpaces = false
		overhead = 4 // corners(2) + "[" + "]"
	}

	maxLabelRunes := w - overhead
	if maxLabelRunes <= 0 {
		return
	}
	runes := []rune(clean)
	if len(runes) > maxLabelRunes {
		runes = runes[:maxLabelRunes]
	}

	badgeLen := len(runes) + 2
	if padSpaces {
		badgeLen += 2
	}

	innerStart := x + 1
	innerEnd := x + w - 1
	innerW := innerEnd - innerStart

	var startCol int
	switch align {
	case AlignCenter:
		startCol = innerStart + (innerW-badgeLen)/2
	case AlignRight:
		margin := 2
		if innerW-badgeLen < margin {
			margin = 0
		}
		startCol = innerEnd - margin - badgeLen
	default: // AlignLeft
		margin := 2
		if innerW-badgeLen < margin {
			margin = 0
		}
		startCol = innerStart + margin
	}

	if startCol < innerStart {
		startCol = innerStart
	}
	if startCol+badgeLen > innerEnd {
		startCol = innerEnd - badgeLen
	}

	pos := startCol
	c.Set(pos, y, makeCell('[', bracketFG, panelBG, false, false))
	pos++
	if padSpaces {
		c.Set(pos, y, makeCell(' ', fg, bg, false, false))
		pos++
	}
	for _, r := range runes {
		c.Set(pos, y, makeCell(r, fg, bg, false, false))
		pos++
	}
	if padSpaces {
		c.Set(pos, y, makeCell(' ', fg, bg, false, false))
		pos++
	}
	c.Set(pos, y, makeCell(']', bracketFG, panelBG, false, false))
}

func drawUnframedBadge(c *ansi.Canvas, x, y, w int, label string, align TitleAlign, fg, bg, bracketFG, panelBG ansi.Color) {
	clean := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(label, "\r", " "), "\n", " "))
	if clean == "" || w <= 0 {
		return
	}
	runes := []rune(clean)
	if len(runes) > w {
		runes = runes[:w]
	}
	textLen := len(runes)
	useBrackets := textLen+4 <= w
	badgeLen := textLen
	if useBrackets {
		badgeLen += 4
	}

	var startCol int
	switch align {
	case AlignCenter:
		startCol = x + (w-badgeLen)/2
	case AlignRight:
		startCol = x + w - badgeLen
	default:
		startCol = x
	}

	pos := startCol
	if useBrackets {
		c.Set(pos, y, makeCell('[', bracketFG, panelBG, false, false))
		pos++
		c.Set(pos, y, makeCell(' ', fg, bg, false, false))
		pos++
	}
	for _, r := range runes {
		c.Set(pos, y, makeCell(r, fg, bg, false, false))
		pos++
	}
	if useBrackets {
		c.Set(pos, y, makeCell(' ', fg, bg, false, false))
		pos++
		c.Set(pos, y, makeCell(']', bracketFG, panelBG, false, false))
	}
}

func truncateRunes(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= maxLen {
		return s
	}
	r := []rune(s)
	return string(r[:maxLen])
}
