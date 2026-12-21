// Package render provides zero-dependency Unicode text, crisp palette-indexed
// and TrueColor PNG, and animated blink/baud-rate GIF renderers for ansi.Canvas.
package render

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/cp437"
)

// Practical platform text rendering thresholds documented in
// docs/research/slack.md and docs/research/mattermost.md.
const (
	// SlackMobileMaxCols is the safe monospace column width before wrapping on
	// Slack iOS/Android mobile viewports (~34–46 cols).
	SlackMobileMaxCols = 44
	// SlackThreadMaxCols is the safe monospace column width before wrapping or
	// clipping in Slack thread / narrow desktop panes (~48–68 cols).
	SlackThreadMaxCols = 60
	// MattermostWebCollapseLines is the approximate line count above which
	// Mattermost Web/Desktop collapses a post behind "Show more" (>600px).
	MattermostWebCollapseLines = 30
	// MattermostMaxPostRunes is the standard cross-server Mattermost post
	// message rune cap (PostMessageMaxRunesV2 = 65535 / 4).
	MattermostMaxPostRunes = 16383
)

// TextOptions configures plain Unicode text rendering from an ansi.Canvas.
type TextOptions struct {
	// TrimTrailingSpaces strips trailing ASCII spaces from each output line.
	TrimTrailingSpaces bool
	// TrimTrailingLines strips trailing empty or whitespace-only lines.
	TrimTrailingLines bool
	// MaxWidth truncates each line to at most MaxWidth columns when > 0.
	MaxWidth int
	// StripEmptyLeading strips leading empty or whitespace-only lines.
	StripEmptyLeading bool
}

// DefaultTextOptions returns sensible defaults for chat-ready Unicode export.
func DefaultTextOptions() TextOptions {
	return TextOptions{
		TrimTrailingSpaces: true,
		TrimTrailingLines:  true,
	}
}

// TextResult holds the rendered Unicode text, layout metrics, and platform
// rendering advisories.
type TextResult struct {
	Text      string
	MaxCols   int
	LineCount int
	RuneCount int
	Warnings  []string
}

// RenderText converts an ansi.Canvas into pure UTF-8 Unicode text using each
// cell's Unicode Rune while preserving CP437 box-drawing and block glyphs.
// Raw ANSI escape sequences and C0/C1 control codes are never emitted.
func RenderText(c *ansi.Canvas, opts TextOptions) TextResult {
	if c == nil || c.Width <= 0 || c.Height <= 0 {
		return TextResult{}
	}

	limitCols := c.Width
	if opts.MaxWidth > 0 && opts.MaxWidth < limitCols {
		limitCols = opts.MaxWidth
	}

	lines := make([]string, 0, c.Height)
	clippedVisible := false

	var sb strings.Builder
	sb.Grow(limitCols * 3)

	for y := 0; y < c.Height; y++ {
		row := c.Row(y)
		sb.Reset()

		for x := 0; x < limitCols && x < len(row); x++ {
			sb.WriteRune(safeCellRune(row[x], c.Encoding))
		}

		// Detect whether MaxWidth clipped any non-blank cell content.
		if opts.MaxWidth > 0 && limitCols < len(row) && !clippedVisible {
			for x := limitCols; x < len(row); x++ {
				if r := safeCellRune(row[x], c.Encoding); r != ' ' {
					clippedVisible = true
					break
				}
			}
		}

		line := sb.String()
		if opts.TrimTrailingSpaces {
			line = strings.TrimRight(line, " ")
		}
		lines = append(lines, line)
	}

	if opts.StripEmptyLeading {
		start := 0
		for start < len(lines) && isBlankLine(lines[start]) {
			start++
		}
		lines = lines[start:]
	}

	if opts.TrimTrailingLines {
		end := len(lines)
		for end > 0 && isBlankLine(lines[end-1]) {
			end--
		}
		lines = lines[:end]
	}

	maxCols := 0
	for _, line := range lines {
		if cols := utf8.RuneCountInString(line); cols > maxCols {
			maxCols = cols
		}
	}

	text := strings.Join(lines, "\n")
	res := TextResult{
		Text:      text,
		MaxCols:   maxCols,
		LineCount: len(lines),
		RuneCount: utf8.RuneCountInString(text),
	}

	if clippedVisible {
		res.Warnings = append(res.Warnings,
			fmt.Sprintf("content exceeded MaxWidth (%d cols) and was clipped", opts.MaxWidth))
	}
	if res.MaxCols > SlackMobileMaxCols {
		res.Warnings = append(res.Warnings,
			fmt.Sprintf("width (%d cols) exceeds Slack mobile safe width (~%d cols) and may wrap on phones",
				res.MaxCols, SlackMobileMaxCols))
	}
	if res.MaxCols > SlackThreadMaxCols {
		res.Warnings = append(res.Warnings,
			fmt.Sprintf("width (%d cols) exceeds Slack thread/narrow-pane safe width (~%d cols) and may wrap or clip; consider PNG/GIF rendering",
				res.MaxCols, SlackThreadMaxCols))
	}
	if res.LineCount > MattermostWebCollapseLines {
		res.Warnings = append(res.Warnings,
			fmt.Sprintf("height (%d lines) exceeds Mattermost web auto-collapse threshold (>%d lines / 600px)",
				res.LineCount, MattermostWebCollapseLines))
	}
	if res.RuneCount > MattermostMaxPostRunes {
		res.Warnings = append(res.Warnings,
			fmt.Sprintf("length (%d runes) exceeds Mattermost standard single-post limit (%d runes)",
				res.RuneCount, MattermostMaxPostRunes))
	}

	return res
}

// safeCellRune resolves a Cell to a display-safe printable Unicode rune,
// guaranteeing that raw ESC (0x1B), C0/C1 control sequences, and line breaks
// can never leak into rendered text output.
func safeCellRune(cell ansi.Cell, enc cp437.Encoding) rune {
	r := cell.Rune
	if r == 0 {
		if cell.Glyph != 0 {
			if enc == cp437.Latin1 {
				r = cp437.Latin1ToRune(cell.Glyph)
			} else {
				r = cp437.ToRune(cell.Glyph)
			}
		} else {
			return ' '
		}
	}

	switch {
	case r == '\r' || r == '\n' || r == '\t' || r == 0x1B:
		// Never emit raw line breaks, tabs, or ESC bytes.
		return ' '
	case r >= 0 && r < 0x20:
		return cp437.ToRune(byte(r))
	case r == 0x7F:
		return cp437.ToRune(0x7F)
	case r >= 0x80 && r <= 0x9F:
		// C1 control codes (including 0x9B CSI) are never emitted raw.
		return ' '
	default:
		return r
	}
}

func isBlankLine(s string) bool {
	for _, r := range s {
		if r != ' ' && r != '\t' {
			return false
		}
	}
	return true
}
