package bbs

import (
	"bytes"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/cp437"
)

// StyledSpan represents a contiguous run of text sharing resolved foreground,
// background, bold, and blink attributes.
type StyledSpan struct {
	Text  string
	FG    ansi.Color
	BG    ansi.Color
	Bold  bool
	Blink bool
}

func (s StyledSpan) sameStyle(other StyledSpan) bool {
	return s.FG == other.FG &&
		s.BG == other.BG &&
		s.Bold == other.Bold &&
		s.Blink == other.Blink
}

// MarkupOptions configures classic BBS inline color markup parsing for
// ParseMarkup, MarkupToANSI, and StripMarkup.
//
// The zero value enables all three classic BBS dialects (Mystic/Renegade pipe
// codes, PCBoard @X codes, Synchronet Ctrl-A codes), uses VGA Light Gray on
// Black as the default colors, and renders high backgrounds (pipe |24-|31,
// PCBoard @X8x-@XFx, Ctrl-A I) as bright iCE backgrounds.
type MarkupOptions struct {
	// DefaultFG is the initial and Ctrl-A 'N' reset foreground color.
	// When both DefaultFG and DefaultBG are zero, DefaultFG defaults to
	// VGA Light Gray (#AAAAAA).
	DefaultFG ansi.Color
	// DefaultBG is the initial and Ctrl-A 'N' reset background color
	// (defaults to VGA Black #000000).
	DefaultBG ansi.Color
	// BlinkMode renders high backgrounds (|24-|31, @X8x-@XFx, Ctrl-A I) as
	// blinking foregrounds on dark backgrounds instead of bright iCE backgrounds.
	BlinkMode bool
	// DisablePipe disables Mystic/Renegade |00-|31 and || escape parsing.
	DisablePipe bool
	// DisablePCBoard disables PCBoard @X<bg><fg> hex color code parsing.
	DisablePCBoard bool
	// DisableCtrlA disables Synchronet Ctrl-A (0x01) code parsing.
	DisableCtrlA bool
}

// DefaultMarkupOptions returns MarkupOptions with standard VGA Light Gray on
// Black defaults, iCE bright backgrounds enabled, and all three BBS dialects active.
func DefaultMarkupOptions() MarkupOptions {
	return MarkupOptions{
		DefaultFG: ansi.VGA(ansi.VGALightGray),
		DefaultBG: ansi.VGA(ansi.VGABlack),
	}
}

func resolveMarkupDefaults(opts MarkupOptions) (fg, bg ansi.Color) {
	fg, bg = opts.DefaultFG, opts.DefaultBG
	var zero ansi.Color
	if fg == zero && bg == zero {
		fg = ansi.VGA(ansi.VGALightGray)
		bg = ansi.VGA(ansi.VGABlack)
	}
	return fg, bg
}

type markupState struct {
	defFG ansi.Color
	defBG ansi.Color

	fgBase     uint8 // 0..7 DOS VGA index
	bgBase     uint8 // 0..7 DOS VGA index
	high       bool  // bright FG bit (VGA +8)
	blinkOrICE bool  // high BG (iCE) or blink bit
	fgCustom   bool
	fgColor    ansi.Color
	bgCustom   bool
	bgColor    ansi.Color
}

func newMarkupState(opts MarkupOptions) markupState {
	defFG, defBG := resolveMarkupDefaults(opts)
	s := markupState{
		defFG: defFG,
		defBG: defBG,
	}
	s.reset()
	return s
}

func (s *markupState) reset() {
	if s.defFG.Kind == ansi.ColorIndexed16 {
		s.fgCustom = false
		s.fgBase = s.defFG.Index & 0x07
		s.high = s.defFG.Index >= 8
	} else {
		s.fgCustom = true
		s.fgColor = s.defFG
		s.fgBase = ansi.VGALightGray
		s.high = false
	}

	if s.defBG.Kind == ansi.ColorIndexed16 {
		s.bgCustom = false
		s.bgBase = s.defBG.Index & 0x07
		s.blinkOrICE = s.defBG.Index >= 8
	} else {
		s.bgCustom = true
		s.bgColor = s.defBG
		s.bgBase = ansi.VGABlack
		s.blinkOrICE = false
	}
}

func (s *markupState) setVGACG(idx uint8) {
	s.fgCustom = false
	s.fgBase = idx & 0x07
	s.high = idx >= 8
}

func (s *markupState) setVGABG(idx uint8) {
	s.bgCustom = false
	s.bgBase = idx & 0x07
	s.blinkOrICE = idx >= 8
}

func (s *markupState) setFGBase(base uint8) {
	s.fgCustom = false
	s.fgBase = base & 0x07
}

func (s *markupState) setBGBase(base uint8) {
	s.bgCustom = false
	s.bgBase = base & 0x07
}

func (s *markupState) resolve(blinkMode bool) (fg, bg ansi.Color, bold, blink bool) {
	if s.fgCustom {
		fg = s.fgColor
	} else {
		idx := s.fgBase & 0x07
		if s.high {
			idx += 8
			bold = true
		}
		fg = ansi.VGA(idx)
	}

	if s.bgCustom {
		bg = s.bgColor
		if s.blinkOrICE && blinkMode {
			blink = true
		}
	} else {
		idx := s.bgBase & 0x07
		if s.blinkOrICE {
			if blinkMode {
				blink = true
			} else {
				idx += 8
			}
		}
		bg = ansi.VGA(idx)
	}

	return fg, bg, bold, blink
}

// ParseMarkup parses classic BBS inline color markup from input into a slice
// of StyledSpans with resolved visual colors:
//   - Mystic/Renegade pipe codes: |00-|07 (std FG), |08-|15 (bright FG),
//     |16-|23 (std BG), |24-|31 (bright iCE BG or blink), || (literal '|');
//     unrecognized |xx sequences pass through literally.
//   - PCBoard codes: @X<bg><fg> (two hex digits in DOS VGA BGR order; BG 8-F
//     selects bright iCE BG or blink).
//   - Synchronet Ctrl-A codes: 0x01 followed by k/r/g/y/b/m/c/w (FG),
//     0-7 (BG in ANSI order), H (high intensity FG), I (iCE BG or blink),
//     or N (reset to normal defaults).
func ParseMarkup(input string, opts MarkupOptions) []StyledSpan {
	if input == "" {
		return nil
	}

	state := newMarkupState(opts)
	var spans []StyledSpan
	var buf strings.Builder

	flush := func() {
		if buf.Len() == 0 {
			return
		}
		fg, bg, bold, blink := state.resolve(opts.BlinkMode)
		span := StyledSpan{
			Text:  buf.String(),
			FG:    fg,
			BG:    bg,
			Bold:  bold,
			Blink: blink,
		}
		buf.Reset()
		if n := len(spans); n > 0 && spans[n-1].sameStyle(span) {
			spans[n-1].Text += span.Text
		} else {
			spans = append(spans, span)
		}
	}

	for i := 0; i < len(input); {
		b := input[i]

		// 1. Mystic / Renegade pipe codes.
		if !opts.DisablePipe && b == '|' {
			if i+1 < len(input) && input[i+1] == '|' {
				buf.WriteByte('|')
				i += 2
				continue
			}
			if i+2 < len(input) && isASCIIDigit(input[i+1]) && isASCIIDigit(input[i+2]) {
				code := int(input[i+1]-'0')*10 + int(input[i+2]-'0')
				if code >= 0 && code <= 31 {
					flush()
					if code <= 15 {
						state.setVGACG(uint8(code))
					} else {
						state.setVGABG(uint8(code - 16))
					}
					i += 3
					continue
				}
			}
			// Unrecognized pipe sequence passes through literally.
			buf.WriteByte('|')
			i++
			continue
		}

		// 2. PCBoard @X<bg><fg> codes (uppercase @X + 2 hex digits).
		if !opts.DisablePCBoard && b == '@' && i+3 < len(input) && input[i+1] == 'X' {
			bgNib, okBG := hexNibble(input[i+2])
			fgNib, okFG := hexNibble(input[i+3])
			if okBG && okFG {
				flush()
				state.setVGABG(bgNib)
				state.setVGACG(fgNib)
				i += 4
				continue
			}
		}

		// 3. Synchronet Ctrl-A (0x01) codes.
		if !opts.DisableCtrlA && b == 0x01 && i+1 < len(input) && isCtrlACode(input[i+1]) {
			flush()
			applyCtrlACode(&state, input[i+1])
			i += 2
			continue
		}

		// Copy full UTF-8 rune so multi-byte glyphs stay intact.
		if b < utf8.RuneSelf {
			buf.WriteByte(b)
			i++
		} else {
			r, sz := utf8.DecodeRuneInString(input[i:])
			buf.WriteRune(r)
			i += sz
		}
	}

	flush()
	return spans
}

// StripMarkup removes all recognized BBS markup codes from input and returns
// the plain visible text (converting escaped '||' to '|').
func StripMarkup(input string, opts MarkupOptions) string {
	spans := ParseMarkup(input, opts)
	if len(spans) == 0 {
		return ""
	}
	var sb strings.Builder
	for _, sp := range spans {
		sb.WriteString(sp.Text)
	}
	return sb.String()
}

// MarkupToANSI compiles BBS inline color markup into an ANSI X3.64 / SGR byte
// stream compatible with pkg/ansi.Parse. If bright iCE backgrounds are used
// (and BlinkMode is false), it prefixes the stream with the SyncTERM iCE toggle
// (ESC[?33h) so parsers automatically preserve bright backgrounds.
func MarkupToANSI(input string, opts MarkupOptions) []byte {
	spans := ParseMarkup(input, opts)
	if len(spans) == 0 {
		return nil
	}

	useICE := false
	if !opts.BlinkMode {
		for _, sp := range spans {
			if sp.BG.Kind == ansi.ColorIndexed16 && sp.BG.Index >= 8 {
				useICE = true
				break
			}
		}
	}

	var buf bytes.Buffer
	buf.Grow(len(input) + 32)

	if useICE {
		buf.WriteString("\x1b[?33h")
	}

	defaultFG := ansi.VGA(ansi.VGALightGray)
	defaultBG := ansi.VGA(ansi.VGABlack)
	curFG := defaultFG
	curBG := defaultBG
	curBold := false
	curBlinkAttr := false

	var codes []int
	emitSGR := func(targetFG, targetBG ansi.Color, targetBlink bool) {
		codes = codes[:0]

		wantBold := curBold
		if targetFG.Kind == ansi.ColorIndexed16 {
			wantBold = targetFG.Index >= 8
		} else {
			wantBold = false
		}

		wantBlinkAttr := false
		if useICE {
			if targetBG.Kind == ansi.ColorIndexed16 && targetBG.Index >= 8 {
				wantBlinkAttr = true
			}
		} else {
			wantBlinkAttr = targetBlink
		}

		fgChanged := targetFG != curFG || wantBold != curBold
		bgChanged := targetBG != curBG || (useICE && wantBlinkAttr != curBlinkAttr)
		blinkChanged := !useICE && wantBlinkAttr != curBlinkAttr

		if !fgChanged && !bgChanged && !blinkChanged {
			return
		}

		if curBold && !wantBold {
			codes = append(codes, 22)
			curBold = false
		}
		if curBlinkAttr && !wantBlinkAttr {
			codes = append(codes, 25)
			curBlinkAttr = false
		}
		if wantBold && !curBold {
			codes = append(codes, 1)
			curBold = true
		}
		if wantBlinkAttr && !curBlinkAttr {
			codes = append(codes, 5)
			curBlinkAttr = true
		}

		if fgChanged {
			switch targetFG.Kind {
			case ansi.ColorIndexed16:
				codes = append(codes, 30+int(ansi.VGAToANSI[targetFG.Index&0x07]))
			case ansi.ColorIndexed256:
				codes = append(codes, 38, 5, int(targetFG.Index))
			case ansi.ColorRGB:
				codes = append(codes, 38, 2, int(targetFG.R), int(targetFG.G), int(targetFG.B))
			}
			curFG = targetFG
		}

		if bgChanged {
			switch targetBG.Kind {
			case ansi.ColorIndexed16:
				if targetBG.Index >= 8 && !useICE {
					codes = append(codes, 100+int(ansi.VGAToANSI[targetBG.Index&0x07]))
				} else {
					codes = append(codes, 40+int(ansi.VGAToANSI[targetBG.Index&0x07]))
				}
			case ansi.ColorIndexed256:
				codes = append(codes, 48, 5, int(targetBG.Index))
			case ansi.ColorRGB:
				codes = append(codes, 48, 2, int(targetBG.R), int(targetBG.G), int(targetBG.B))
			}
			curBG = targetBG
		}

		if len(codes) == 0 {
			return
		}
		buf.WriteString("\x1b[")
		for i, c := range codes {
			if i > 0 {
				buf.WriteByte(';')
			}
			buf.WriteString(strconv.Itoa(c))
		}
		buf.WriteByte('m')
	}

	resetSGR := func() {
		if curFG != defaultFG || curBG != defaultBG || curBold || curBlinkAttr {
			buf.WriteString("\x1b[0m")
			curFG = defaultFG
			curBG = defaultBG
			curBold = false
			curBlinkAttr = false
		}
	}

	for _, sp := range spans {
		text := strings.ReplaceAll(sp.Text, "\r\n", "\n")
		text = strings.ReplaceAll(text, "\r", "\n")
		parts := strings.Split(text, "\n")
		for idx, part := range parts {
			if part != "" {
				emitSGR(sp.FG, sp.BG, sp.Blink)
				buf.WriteString(part)
			}
			if idx < len(parts)-1 {
				// Reset background before CRLF so terminals do not smear BG
				// across the remainder of the line.
				if curBG != defaultBG || curBlinkAttr {
					resetSGR()
				}
				buf.WriteString("\r\n")
			}
		}
	}

	resetSGR()
	return buf.Bytes()
}

// WrapStyled performs color-preserving word wrapping on spans so that every
// returned line contains at most width runes (when width > 0).
//
// Explicit newlines (\r\n, \r, \n) are preserved (including blank lines).
// Mid-word color transitions stay attached to the same word during wrapping,
// and single words longer than width are hard-broken across lines while
// preserving each rune's exact style.
func WrapStyled(spans []StyledSpan, width int) [][]StyledSpan {
	if len(spans) == 0 {
		return nil
	}

	// Flatten into paragraph lines split on explicit newlines first.
	type styledRune struct {
		r     rune
		fg    ansi.Color
		bg    ansi.Color
		bold  bool
		blink bool
	}

	var paragraphs [][]styledRune
	curPara := make([]styledRune, 0, 64)

	for _, sp := range spans {
		runes := []rune(sp.Text)
		for i := 0; i < len(runes); i++ {
			r := runes[i]
			if r == '\r' {
				if i+1 < len(runes) && runes[i+1] == '\n' {
					i++
				}
				paragraphs = append(paragraphs, curPara)
				curPara = make([]styledRune, 0, 64)
				continue
			}
			if r == '\n' {
				paragraphs = append(paragraphs, curPara)
				curPara = make([]styledRune, 0, 64)
				continue
			}
			if r == '\t' {
				for k := 0; k < 4; k++ {
					curPara = append(curPara, styledRune{
						r: ' ', fg: sp.FG, bg: sp.BG, bold: sp.Bold, blink: sp.Blink,
					})
				}
				continue
			}
			curPara = append(curPara, styledRune{
				r: r, fg: sp.FG, bg: sp.BG, bold: sp.Bold, blink: sp.Blink,
			})
		}
	}
	paragraphs = append(paragraphs, curPara)

	buildLine := func(runes []styledRune) []StyledSpan {
		if len(runes) == 0 {
			return nil
		}
		var out []StyledSpan
		var sb strings.Builder
		cur := runes[0]
		sb.WriteRune(cur.r)
		for i := 1; i < len(runes); i++ {
			rn := runes[i]
			if rn.fg == cur.fg && rn.bg == cur.bg && rn.bold == cur.bold && rn.blink == cur.blink {
				sb.WriteRune(rn.r)
			} else {
				out = append(out, StyledSpan{
					Text:  sb.String(),
					FG:    cur.fg,
					BG:    cur.bg,
					Bold:  cur.bold,
					Blink: cur.blink,
				})
				sb.Reset()
				cur = rn
				sb.WriteRune(cur.r)
			}
		}
		out = append(out, StyledSpan{
			Text:  sb.String(),
			FG:    cur.fg,
			BG:    cur.bg,
			Bold:  cur.bold,
			Blink: cur.blink,
		})
		return out
	}

	var result [][]StyledSpan

	for _, para := range paragraphs {
		if len(para) == 0 {
			result = append(result, nil)
			continue
		}
		if width <= 0 {
			result = append(result, buildLine(para))
			continue
		}

		// Tokenize paragraph into alternating whitespace and non-whitespace runs.
		type token struct {
			isSpace bool
			runes   []styledRune
		}
		var tokens []token
		for i := 0; i < len(para); {
			sp := unicode.IsSpace(para[i].r)
			j := i + 1
			for j < len(para) && unicode.IsSpace(para[j].r) == sp {
				j++
			}
			tokens = append(tokens, token{isSpace: sp, runes: para[i:j]})
			i = j
		}

		var curLine []styledRune
		var pendingSpaces []styledRune

		flushLine := func() {
			result = append(result, buildLine(curLine))
			curLine = nil
			pendingSpaces = nil
		}

		for idx, tok := range tokens {
			if tok.isSpace {
				if len(curLine) == 0 && idx == 0 {
					// Preserve intentional leading indentation on the first line
					// of a paragraph (clamped to width if needed).
					if len(tok.runes) < width {
						curLine = append(curLine, tok.runes...)
					} else {
						// Paragraph is purely/mostly leading spaces: wrap cleanly.
						rem := tok.runes
						for len(rem) > width {
							result = append(result, buildLine(rem[:width]))
							rem = rem[width:]
						}
						curLine = append(curLine, rem...)
					}
				} else {
					pendingSpaces = append(pendingSpaces, tok.runes...)
				}
				continue
			}

			// Non-whitespace word token.
			word := tok.runes
			if len(curLine) == 0 {
				// Empty line: place word directly, hard-breaking only if > width.
				for len(word) > width {
					result = append(result, buildLine(word[:width]))
					word = word[width:]
				}
				curLine = append(curLine, word...)
				pendingSpaces = nil
				continue
			}

			if len(curLine)+len(pendingSpaces)+len(word) <= width {
				curLine = append(curLine, pendingSpaces...)
				curLine = append(curLine, word...)
				pendingSpaces = nil
				continue
			}

			// Does not fit on current line: if curLine only held leading indent
			// spaces and the word alone overflows, drop the indent rather than
			// emitting a spurious blank line.
			onlySpaces := true
			for _, sr := range curLine {
				if !unicode.IsSpace(sr.r) {
					onlySpaces = false
					break
				}
			}
			if onlySpaces {
				curLine = nil
				pendingSpaces = nil
			} else {
				flushLine()
			}
			for len(word) > width {
				result = append(result, buildLine(word[:width]))
				word = word[width:]
			}
			curLine = append(curLine, word...)
		}

		if len(curLine) > 0 || len(result) == 0 {
			result = append(result, buildLine(curLine))
		}
	}

	return result
}

// spansRuneLen returns the total number of Unicode runes across spans.
func spansRuneLen(spans []StyledSpan) int {
	n := 0
	for _, sp := range spans {
		n += utf8.RuneCountInString(sp.Text)
	}
	return n
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func hexNibble(b byte) (uint8, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'A' && b <= 'F':
		return 10 + (b - 'A'), true
	case b >= 'a' && b <= 'f':
		return 10 + (b - 'a'), true
	default:
		return 0, false
	}
}

func isCtrlACode(code byte) bool {
	switch code {
	case 'k', 'K', 'b', 'B', 'g', 'G', 'c', 'C', 'r', 'R', 'm', 'M', 'y', 'Y', 'w', 'W',
		'0', '1', '2', '3', '4', '5', '6', '7',
		'H', 'h', 'I', 'i', 'N', 'n':
		return true
	default:
		return false
	}
}

func applyCtrlACode(s *markupState, code byte) bool {
	switch code {
	case 'k', 'K':
		s.setFGBase(ansi.VGABlack)
	case 'b', 'B':
		s.setFGBase(ansi.VGABlue)
	case 'g', 'G':
		s.setFGBase(ansi.VGAGreen)
	case 'c', 'C':
		s.setFGBase(ansi.VGACyan)
	case 'r', 'R':
		s.setFGBase(ansi.VGARed)
	case 'm', 'M':
		s.setFGBase(ansi.VGAMagenta)
	case 'y', 'Y':
		s.setFGBase(ansi.VGABrown)
	case 'w', 'W':
		s.setFGBase(ansi.VGALightGray)
	case '0', '1', '2', '3', '4', '5', '6', '7':
		// Synchronet Ctrl-A 0-7 backgrounds follow ANSI SGR 40-47 order.
		s.setBGBase(ansi.ANSIToVGA[code-'0'])
	case 'H', 'h':
		s.high = true
	case 'I', 'i':
		s.blinkOrICE = true
	case 'N', 'n':
		s.reset()
	default:
		return false
	}
	return true
}

// makeCell builds an ansi.Cell for a Unicode rune with CP437 glyph fallback
// and resolved visual FG/BG colors.
func makeCell(r rune, fg, bg ansi.Color, blink, reverse bool) ansi.Cell {
	if r == 0 {
		r = ' '
	}
	bold := fg.Kind == ansi.ColorIndexed16 && fg.Index >= 8
	return ansi.Cell{
		Glyph:   cp437.FallbackCP437(r),
		Rune:    r,
		FG:      fg,
		BG:      bg,
		Bold:    bold,
		Blink:   blink,
		Reverse: reverse,
	}
}

// makeCP437Cell builds an ansi.Cell from an explicit CP437 byte glyph and
// resolved visual FG/BG colors.
func makeCP437Cell(glyph byte, fg, bg ansi.Color, blink, reverse bool) ansi.Cell {
	bold := fg.Kind == ansi.ColorIndexed16 && fg.Index >= 8
	return ansi.Cell{
		Glyph:   glyph,
		Rune:    cp437.ToRune(glyph),
		FG:      fg,
		BG:      bg,
		Bold:    bold,
		Blink:   blink,
		Reverse: reverse,
	}
}
