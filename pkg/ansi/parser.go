package ansi

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"github.com/jstillwa/ansi_engine/pkg/cp437"
	"github.com/jstillwa/ansi_engine/pkg/sauce"
)

// Default canvas widths for BBS formats.
const (
	DefaultWidth    = 80
	DefaultDIZWidth = 45
)

// Options configures ANSI/ASCII parsing for Parse and NewParser.
type Options struct {
	// Width overrides canvas column width. When 0, width is inferred from
	// SAUCE TInfo1, format defaults (45 for .diz, dynamic/80 for .asc/.nfo),
	// or 80 columns.
	Width int
	// Format hints the input file extension/type (e.g. "ans", "ice", "ascii",
	// "asc", "nfo", "diz", "txt"; leading "." is ignored).
	Format string
	// Encoding overrides character decoding (Auto uses cp437.DetectEncoding).
	Encoding cp437.Encoding
	// ICEColors forces iCE (bright background / non-blink) mode on when true.
	ICEColors bool
	// DisableICE forces iCE mode off even if format is "ice" or SAUCE sets NonBlink.
	DisableICE bool
	// NinePixel forces 9-pixel VGA letter spacing metadata on when true.
	NinePixel bool
	// Aspect overrides pixel aspect ratio metadata ("none", "legacy", "square").
	Aspect string
	// FontName overrides font name metadata (defaults to SAUCE TInfoS).
	FontName string
	// Sauce supplies pre-parsed SAUCE metadata (useful for streaming NewParser
	// callers after calling sauce.Parse on the raw file).
	Sauce *sauce.Record
	// StrictLF prevents bare LF (0x0A) from resetting col to 0.
	StrictLF bool
	// PreserveHeight ensures the parsed Canvas has at least SAUCE TInfo2 rows.
	PreserveHeight bool
	// PlainText disables ANSI escape sequence interpretation (treating 0x1B as
	// a visual CP437 glyph).
	PlainText bool
}

type parseState uint8

const (
	stateGround parseState = iota
	stateEscape
	stateCSIEntry
	stateCSIParam
	stateCSIIntermediate
	stateOSC
	stateOSCEsc
)

const maxCSIParams = 64

type csiSubParam struct {
	val     int
	present bool
}

type csiParam struct {
	val     int
	present bool
	sub     []csiSubParam
}

type sgrState struct {
	fgBase     uint8 // 0..7 VGA index
	bgBase     uint8 // 0..7 VGA index
	fgBright   bool  // explicit 90..97 (independent of bold)
	bgBright   bool  // explicit 100..107 (always bright, never blinks)
	fgExt      bool
	bgExt      bool
	fgExtColor Color
	bgExtColor Color
	bold       bool
	blink      bool
	reverse    bool
	underline  bool
	conceal    bool
}

func defaultSGR() sgrState {
	return sgrState{
		fgBase: VGALightGray,
		bgBase: VGABlack,
	}
}

func (s *sgrState) resolve(iceColors bool) (fg, bg Color, blinking bool) {
	if s.fgExt {
		fg = s.fgExtColor
	} else {
		idx := s.fgBase & 0x07
		if s.bold || s.fgBright {
			idx += 8
		}
		fg = VGA(idx)
	}

	if s.bgExt {
		bg = s.bgExtColor
		if s.blink && !iceColors {
			blinking = true
		}
	} else {
		idx := s.bgBase & 0x07
		if s.bgBright {
			idx += 8
			if s.blink && !iceColors {
				blinking = true
			}
		} else if s.blink {
			if iceColors {
				idx += 8
			} else {
				blinking = true
			}
		}
		bg = VGA(idx)
	}

	if s.reverse {
		fg, bg = bg, fg
	}
	if s.conceal {
		fg = bg
	}
	return fg, bg, blinking
}

// Parser is a streaming ANSI/ASCII state machine that incrementally updates a
// Canvas as byte chunks arrive via Feed. It handles CSI sequences and UTF-8
// code points split arbitrarily across chunk boundaries.
type Parser struct {
	opts      Options
	canvas    *Canvas
	encoding  cp437.Encoding
	iceColors bool
	autowrap  bool
	plainText bool
	isAmiga   bool

	col         int
	row         int
	pendingWrap bool
	lastWasCR   bool
	eof         bool

	// SCP / RCP saved cursor
	savedCol int
	savedRow int
	hasSaved bool

	// DEC ESC 7 / ESC 8 saved state
	decSavedCol         int
	decSavedRow         int
	decSavedSGR         sgrState
	decSavedPendingWrap bool
	hasDECSaved         bool

	sgr sgrState

	// Escape / CSI framing state
	state        parseState
	csiPrefix    byte
	csiParams    []csiParam
	csiCurVal    int
	csiHasDigit  bool
	csiHasSlot   bool
	csiInSub     bool
	csiCurSubVal int
	csiSubDigit  bool

	// Streaming UTF-8 decoder buffer
	utf8Buf       [4]byte
	utf8Len       int
	utf8Expected  int
	atStreamStart bool

	// Per-Feed dirty tracking
	dirty   Rect
	changed bool
}

// NewParser constructs a streaming ANSI/ASCII parser configured by opts.
func NewParser(opts Options) *Parser {
	format := normalizeFormat(opts.Format)
	rec := opts.Sauce

	if format == "" {
		if rec != nil && rec.DataType == sauce.DataTypeCharacter && rec.FileType == sauce.FileTypeASCII {
			format = "ascii"
		} else {
			format = "ans"
		}
	}

	fontName := opts.FontName
	if fontName == "" && rec != nil {
		fontName = rec.FontName()
	}

	ice := false
	switch {
	case opts.DisableICE:
		ice = false
	case opts.ICEColors:
		ice = true
	case format == "ice":
		ice = true
	case rec != nil && rec.NonBlink():
		ice = true
	}

	ninePx := opts.NinePixel
	if !ninePx && rec != nil && rec.LetterSpacing() == sauce.LetterSpacing9px {
		ninePx = true
	}

	aspect := opts.Aspect
	if aspect == "" {
		if rec != nil {
			aspect = rec.AspectRatio().String()
		} else {
			aspect = "none"
		}
	}

	enc := opts.Encoding
	if enc == cp437.Auto {
		if cp437.IsAmigaFont(fontName) {
			enc = cp437.Latin1
		} else {
			enc = cp437.CP437
		}
	}

	width := opts.Width
	if width <= 0 && rec != nil && rec.Width() > 0 {
		width = rec.Width()
	}
	if width <= 0 {
		if format == "diz" {
			width = DefaultDIZWidth
		} else {
			width = DefaultWidth
		}
	}

	c := NewCanvas(width, 0)
	c.Sauce = rec
	c.Encoding = enc
	c.ICEColors = ice
	c.NinePixel = ninePx
	c.Aspect = aspect
	c.FontName = fontName
	c.Format = format

	return &Parser{
		opts:          opts,
		canvas:        c,
		encoding:      enc,
		iceColors:     ice,
		autowrap:      true,
		plainText:     opts.PlainText,
		isAmiga:       enc == cp437.Latin1 || cp437.IsAmigaFont(fontName),
		sgr:           defaultSGR(),
		csiParams:     make([]csiParam, 0, 16),
		atStreamStart: true,
	}
}

// Canvas returns the live Canvas being populated by the parser.
func (p *Parser) Canvas() *Canvas {
	return p.canvas
}

// Cursor returns the current 0-based (col, row) cursor coordinates.
func (p *Parser) Cursor() (col, row int) {
	return p.col, p.row
}

// InEscape reports whether the parser is currently mid-escape sequence or
// mid-UTF-8 multibyte rune (useful for baud-rate GIF framing).
func (p *Parser) InEscape() bool {
	return p.state != stateGround || p.utf8Len > 0
}

// EOF reports whether the parser has encountered a 0x1A SUB end-of-file marker.
func (p *Parser) EOF() bool {
	return p.eof
}

// Feed advances the parser by chunk and returns the bounding rectangle of cells
// modified during this call and whether any cell changed.
func (p *Parser) Feed(chunk []byte) (Rect, bool) {
	p.dirty = Rect{}
	p.changed = false

	for _, b := range chunk {
		if p.eof {
			break
		}
		p.feedByte(b)
	}
	return p.dirty, p.changed
}

// Parse parses a complete ANSI, ASCII, NFO, or DIZ byte slice (including
// optional trailing SAUCE 00.5 metadata) into a Canvas.
func Parse(data []byte, opts Options) (*Canvas, error) {
	rec, payload, err := sauce.Parse(data)
	if err != nil {
		return nil, err
	}

	// Trim payload at first 0x1A SUB so detection and measurement ignore any
	// trailing binary bytes after EOF.
	if idx := bytes.IndexByte(payload, sauce.EOFByte); idx >= 0 {
		payload = payload[:idx]
	}

	resolved := opts
	if resolved.Sauce == nil {
		resolved.Sauce = rec
	}

	format := normalizeFormat(resolved.Format)
	if format == "" {
		if rec != nil && rec.DataType == sauce.DataTypeCharacter && rec.FileType == sauce.FileTypeASCII {
			format = "ascii"
		} else {
			format = "ans"
		}
	}
	resolved.Format = format

	fontName := resolved.FontName
	if fontName == "" && rec != nil {
		fontName = rec.FontName()
	}

	if resolved.Encoding == cp437.Auto {
		resolved.Encoding = cp437.DetectEncoding(payload, fontName)
	}

	isPlainFormat := isPlainTextFormat(format)
	hasCSI := bytes.Contains(payload, []byte{0x1B, '['})
	if isPlainFormat && !hasCSI {
		resolved.PlainText = true
	}

	if resolved.Width <= 0 && (rec == nil || rec.Width() <= 0) {
		switch {
		case format == "diz":
			resolved.Width = DefaultDIZWidth
		case isPlainFormat && !hasCSI:
			w := measurePlainWidth(payload, resolved.Encoding)
			if w > 0 {
				resolved.Width = w
			} else {
				resolved.Width = DefaultWidth
			}
		default:
			resolved.Width = DefaultWidth
		}
	}

	p := NewParser(resolved)
	p.Feed(payload)

	if resolved.PreserveHeight && rec != nil && rec.Height() > p.canvas.Height {
		p.canvas.EnsureHeight(rec.Height())
	}
	return p.canvas, nil
}

func (p *Parser) feedByte(b byte) {
	// 0x1A (SUB) terminates the ANSI/ASCII stream in any state.
	if b == sauce.EOFByte {
		p.eof = true
		p.state = stateGround
		p.utf8Len = 0
		p.utf8Expected = 0
		return
	}

	if p.state == stateGround {
		p.feedGround(b)
		return
	}

	p.lastWasCR = false

	switch p.state {
	case stateEscape:
		p.feedEscape(b)
	case stateCSIEntry:
		p.feedCSIEntry(b)
	case stateCSIParam:
		p.feedCSIParam(b)
	case stateCSIIntermediate:
		p.feedCSIIntermediate(b)
	case stateOSC:
		if b == 0x07 {
			p.state = stateGround
		} else if b == 0x1B {
			p.state = stateOSCEsc
		}
	case stateOSCEsc:
		if b == '\\' {
			p.state = stateGround
		} else if b != 0x1B {
			p.state = stateOSC
		}
	}
}

func (p *Parser) feedGround(b byte) {
	if p.encoding == cp437.UTF8 {
		p.feedGroundUTF8(b)
		return
	}
	p.atStreamStart = false
	if p.handleControl(b) {
		return
	}
	if p.encoding == cp437.Latin1 {
		p.putCell(b, cp437.Latin1ToRune(b))
	} else {
		p.putCell(b, cp437.ToRune(b))
	}
}

func (p *Parser) feedGroundUTF8(b byte) {
	if p.utf8Len > 0 {
		if (b & 0xC0) == 0x80 {
			p.utf8Buf[p.utf8Len] = b
			p.utf8Len++
			if p.utf8Len == p.utf8Expected {
				n := p.utf8Len
				p.utf8Len = 0
				p.utf8Expected = 0
				r, size := utf8.DecodeRune(p.utf8Buf[:n])
				if r == utf8.RuneError && size == 1 {
					p.atStreamStart = false
					for i := 0; i < n; i++ {
						p.putCell(p.utf8Buf[i], cp437.ToRune(p.utf8Buf[i]))
					}
					return
				}
				if p.atStreamStart && r == '\uFEFF' {
					p.atStreamStart = false
					return
				}
				p.atStreamStart = false
				p.putUnicodeRune(r)
			}
			return
		}
		// Broken multibyte UTF-8 sequence: flush buffered bytes safely, then handle b.
		n := p.utf8Len
		p.utf8Len = 0
		p.utf8Expected = 0
		p.atStreamStart = false
		for i := 0; i < n; i++ {
			p.putCell(p.utf8Buf[i], cp437.ToRune(p.utf8Buf[i]))
		}
	}

	if b < 0x80 {
		p.atStreamStart = false
		if p.handleControl(b) {
			return
		}
		p.putCell(b, cp437.ToRune(b))
		return
	}

	expected := utf8SeqLen(b)
	if expected > 0 {
		p.utf8Buf[0] = b
		p.utf8Len = 1
		p.utf8Expected = expected
		return
	}

	// Orphan continuation or invalid lead byte: fallback cleanly to CP437.
	p.atStreamStart = false
	p.putCell(b, cp437.ToRune(b))
}

func utf8SeqLen(lead byte) int {
	switch {
	case lead >= 0xC2 && lead <= 0xDF:
		return 2
	case lead >= 0xE0 && lead <= 0xEF:
		return 3
	case lead >= 0xF0 && lead <= 0xF4:
		return 4
	default:
		return 0
	}
}

func (p *Parser) putUnicodeRune(r rune) {
	var glyph byte
	if b, ok := cp437.RuneToCP437(r); ok {
		glyph = b
	} else if p.isAmiga {
		if b, ok := cp437.RuneToLatin1(r); ok {
			glyph = b
		} else {
			glyph = cp437.FallbackCP437(r)
		}
	} else {
		glyph = cp437.FallbackCP437(r)
	}
	p.putCell(glyph, r)
}

// handleControl dispatches ANSI stream control bytes in GROUND state.
// Returns true if b was consumed as a control character.
func (p *Parser) handleControl(b byte) bool {
	if b != 0x0A {
		if b == 0x0D {
			p.col = 0
			p.pendingWrap = false
			p.lastWasCR = true
			return true
		}
		p.lastWasCR = false
	}

	switch b {
	case 0x00, 0x07: // NUL, BEL -> ignore
		return true
	case 0x08: // BS
		if p.col > 0 {
			p.col--
		}
		p.pendingWrap = false
		return true
	case 0x09: // HT (8-col tab stops, clamped to canvas width)
		p.pendingWrap = false
		nextCol := (p.col + 8) &^ 7
		if nextCol >= p.canvas.Width {
			nextCol = p.canvas.Width - 1
		}
		if nextCol > p.col {
			p.canvas.EnsureHeight(p.row + 1)
			blank := p.resolveCell(' ', ' ')
			for p.col < nextCol {
				p.canvas.Cells[p.row*p.canvas.Width+p.col] = blank
				p.markDirty(p.col, p.row)
				p.col++
			}
		}
		return true
	case 0x0A: // LF
		p.row++
		p.pendingWrap = false
		if !p.opts.StrictLF && !p.lastWasCR {
			p.col = 0
		}
		p.lastWasCR = false
		return true
	case 0x1B: // ESC
		if p.plainText {
			return false
		}
		p.state = stateEscape
		return true
	default:
		return false
	}
}

func (p *Parser) feedEscape(b byte) {
	switch b {
	case '[':
		p.resetCSI()
		p.state = stateCSIEntry
	case '7': // DEC save cursor + SGR
		p.decSavedCol = p.col
		p.decSavedRow = p.row
		p.decSavedSGR = p.sgr
		p.decSavedPendingWrap = p.pendingWrap
		p.hasDECSaved = true
		p.state = stateGround
	case '8': // DEC restore cursor + SGR
		if p.hasDECSaved {
			p.col = clamp(p.decSavedCol, 0, p.canvas.Width-1)
			p.row = p.decSavedRow
			p.sgr = p.decSavedSGR
			p.pendingWrap = p.decSavedPendingWrap
		}
		p.state = stateGround
	case ']': // OSC -> ignore until BEL or ST
		p.state = stateOSC
	case 0x1B: // Restart ESC
		p.state = stateEscape
	default:
		// Drop unrecognized 2-byte ESC sequence cleanly.
		p.state = stateGround
	}
}

func (p *Parser) resetCSI() {
	p.csiPrefix = 0
	p.csiParams = p.csiParams[:0]
	p.csiCurVal = 0
	p.csiHasDigit = false
	p.csiHasSlot = false
	p.csiInSub = false
	p.csiCurSubVal = 0
	p.csiSubDigit = false
}

func (p *Parser) feedCSIEntry(b byte) {
	switch {
	case b == '?' || b == '=' || b == '>' || b == '<':
		p.csiPrefix = b
		p.state = stateCSIParam
	case (b >= '0' && b <= '9') || b == ';' || b == ':':
		p.state = stateCSIParam
		p.feedCSIParam(b)
	case b >= 0x20 && b <= 0x2F:
		p.state = stateCSIIntermediate
	case b >= 0x40 && b <= 0x7E:
		p.dispatchCSI(b)
		p.state = stateGround
	case b == 0x1B:
		p.state = stateEscape
	default:
		p.state = stateGround
	}
}

func (p *Parser) feedCSIParam(b byte) {
	switch {
	case b >= '0' && b <= '9':
		d := int(b - '0')
		p.csiHasSlot = true
		if p.csiInSub {
			if p.csiCurSubVal < 65535 {
				p.csiCurSubVal = p.csiCurSubVal*10 + d
			}
			p.csiSubDigit = true
		} else {
			if p.csiCurVal < 65535 {
				p.csiCurVal = p.csiCurVal*10 + d
			}
			p.csiHasDigit = true
		}
	case b == ':':
		p.csiHasSlot = true
		if !p.csiInSub {
			if len(p.csiParams) < maxCSIParams {
				p.csiParams = append(p.csiParams, csiParam{
					val:     p.csiCurVal,
					present: p.csiHasDigit,
				})
			}
			p.csiInSub = true
			p.csiCurSubVal = 0
			p.csiSubDigit = false
		} else {
			p.pushSubParam()
		}
	case b == ';':
		p.pushParam()
		p.csiHasSlot = true // trailing ';' introduces a new empty parameter slot
	case b >= 0x20 && b <= 0x2F:
		p.finishCurrentParam()
		p.state = stateCSIIntermediate
	case b >= 0x40 && b <= 0x7E:
		p.finishCurrentParam()
		p.dispatchCSI(b)
		p.state = stateGround
	case b == 0x1B:
		p.state = stateEscape
	default:
		p.state = stateGround
	}
}

func (p *Parser) feedCSIIntermediate(b byte) {
	switch {
	case b >= 0x20 && b <= 0x2F:
		// Consume intermediate bytes
	case b >= 0x40 && b <= 0x7E:
		// Commands with intermediate bytes are ignored safely (except no-intermediate ones)
		p.state = stateGround
	case b == 0x1B:
		p.state = stateEscape
	default:
		p.state = stateGround
	}
}

func (p *Parser) pushSubParam() {
	if len(p.csiParams) > 0 {
		last := &p.csiParams[len(p.csiParams)-1]
		if len(last.sub) < 16 {
			last.sub = append(last.sub, csiSubParam{
				val:     p.csiCurSubVal,
				present: p.csiSubDigit,
			})
		}
	}
	p.csiCurSubVal = 0
	p.csiSubDigit = false
}

func (p *Parser) pushParam() {
	if p.csiInSub {
		p.pushSubParam()
		p.csiInSub = false
	} else if len(p.csiParams) < maxCSIParams {
		p.csiParams = append(p.csiParams, csiParam{
			val:     p.csiCurVal,
			present: p.csiHasDigit,
		})
	}
	p.csiCurVal = 0
	p.csiHasDigit = false
}

func (p *Parser) finishCurrentParam() {
	if p.csiHasSlot {
		p.pushParam()
		p.csiHasSlot = false
	}
}

// param1 returns parameter idx, defaulting both missing and 0 values to def (typically 1).
func (p *Parser) param1(idx, def int) int {
	if idx >= len(p.csiParams) || !p.csiParams[idx].present || p.csiParams[idx].val <= 0 {
		return def
	}
	return p.csiParams[idx].val
}

// param0 returns parameter idx, defaulting missing values to def (typically 0).
func (p *Parser) param0(idx, def int) int {
	if idx >= len(p.csiParams) || !p.csiParams[idx].present {
		return def
	}
	return p.csiParams[idx].val
}

func (p *Parser) dispatchCSI(cmd byte) {
	// Private-prefix sequences (? and =)
	if p.csiPrefix != 0 {
		switch cmd {
		case 'h': // Set mode
			for _, prm := range p.csiParams {
				switch {
				case p.csiPrefix == '?' && prm.val == 33:
					if !p.opts.DisableICE {
						p.iceColors = true
						p.canvas.ICEColors = true
					}
				case (p.csiPrefix == '?' || p.csiPrefix == '=') && prm.val == 7:
					p.autowrap = true
				}
			}
		case 'l': // Reset mode
			for _, prm := range p.csiParams {
				switch {
				case p.csiPrefix == '?' && prm.val == 33:
					p.iceColors = false
					p.canvas.ICEColors = false
				case (p.csiPrefix == '?' || p.csiPrefix == '=') && prm.val == 7:
					p.autowrap = false
				}
			}
		}
		return
	}

	switch cmd {
	case 'm': // SGR — intentionally does NOT clear pendingWrap!
		p.applySGR()
	case 't': // PabloDraw / CTerm 24-bit TrueColor: CSI 1;R;G;Bt (FG) or CSI 0;R;G;Bt (BG)
		if len(p.csiParams) == 4 && p.csiParams[0].present && (p.csiParams[0].val == 0 || p.csiParams[0].val == 1) {
			r := clampByte(p.csiParams[1].val)
			g := clampByte(p.csiParams[2].val)
			b := clampByte(p.csiParams[3].val)
			if p.csiParams[0].val == 1 {
				p.sgr.fgExt = true
				p.sgr.fgBright = false
				p.sgr.fgExtColor = RGB(r, g, b)
			} else {
				p.sgr.bgExt = true
				p.sgr.bgBright = false
				p.sgr.bgExtColor = RGB(r, g, b)
			}
		}
	case 'A': // CUU — Cursor Up
		n := p.param1(0, 1)
		p.row -= n
		if p.row < 0 {
			p.row = 0
		}
		p.pendingWrap = false
	case 'B': // CUD — Cursor Down
		n := p.param1(0, 1)
		p.row += n
		p.pendingWrap = false
	case 'C': // CUF — Cursor Forward
		n := p.param1(0, 1)
		p.col = clamp(p.col+n, 0, p.canvas.Width-1)
		p.pendingWrap = false
	case 'D': // CUB — Cursor Backward
		n := p.param1(0, 1)
		p.col = clamp(p.col-n, 0, p.canvas.Width-1)
		p.pendingWrap = false
	case 'E': // CNL — Cursor Next Line
		n := p.param1(0, 1)
		p.row += n
		p.col = 0
		p.pendingWrap = false
	case 'F': // CPL — Cursor Previous Line
		n := p.param1(0, 1)
		p.row -= n
		if p.row < 0 {
			p.row = 0
		}
		p.col = 0
		p.pendingWrap = false
	case 'G': // CHA — Cursor Horizontal Absolute
		c := p.param1(0, 1)
		p.col = clamp(c-1, 0, p.canvas.Width-1)
		p.pendingWrap = false
	case 'H', 'f': // CUP / HVP — Cursor Position
		r := p.param1(0, 1)
		c := p.param1(1, 1)
		p.row = r - 1
		if p.row < 0 {
			p.row = 0
		}
		p.col = clamp(c-1, 0, p.canvas.Width-1)
		p.pendingWrap = false
	case 's': // SCP — Save Cursor Position
		p.savedCol = p.col
		p.savedRow = p.row
		p.hasSaved = true
	case 'u': // RCP — Restore Cursor Position
		if p.hasSaved {
			p.col = clamp(p.savedCol, 0, p.canvas.Width-1)
			p.row = p.savedRow
		}
		p.pendingWrap = false
	case 'J': // ED — Erase in Display
		p.eraseDisplay(p.param0(0, 0))
	case 'K': // EL — Erase in Line
		p.eraseLine(p.param0(0, 0))
	case 'n': // DSR (e.g. ESC[6n) — ignore silently in offline rendering
	}
}

func (p *Parser) applySGR() {
	if len(p.csiParams) == 0 {
		p.sgr = defaultSGR()
		return
	}

	params := p.csiParams
	for i := 0; i < len(params); i++ {
		code := 0
		if params[i].present {
			code = params[i].val
		}

		switch {
		case code == 0:
			p.sgr = defaultSGR()
		case code == 1:
			p.sgr.bold = true
		case code == 2:
			p.sgr.bold = false
		case code == 4:
			p.sgr.underline = true
		case code == 5 || code == 6:
			p.sgr.blink = true
		case code == 7:
			p.sgr.reverse = true
		case code == 8:
			p.sgr.conceal = true
		case code == 22:
			p.sgr.bold = false
		case code == 24:
			p.sgr.underline = false
		case code == 25:
			p.sgr.blink = false
		case code == 27:
			p.sgr.reverse = false
		case code == 28:
			p.sgr.conceal = false
		case code >= 30 && code <= 37:
			p.sgr.fgBase = ANSIToVGA[code-30]
			p.sgr.fgBright = false
			p.sgr.fgExt = false
		case code == 38:
			if col, consumed, ok := parseExtendedSGRColor(params, i); ok {
				p.sgr.fgExt = true
				p.sgr.fgBright = false
				p.sgr.fgExtColor = col
				i += consumed
			} else if len(params[i].sub) == 0 {
				// Truncated semicolon-form 38; stop parsing malformed SGR args.
				return
			}
		case code == 39:
			p.sgr.fgBase = VGALightGray
			p.sgr.fgBright = false
			p.sgr.fgExt = false
		case code >= 40 && code <= 47:
			p.sgr.bgBase = ANSIToVGA[code-40]
			p.sgr.bgBright = false
			p.sgr.bgExt = false
		case code == 48:
			if col, consumed, ok := parseExtendedSGRColor(params, i); ok {
				p.sgr.bgExt = true
				p.sgr.bgBright = false
				p.sgr.bgExtColor = col
				i += consumed
			} else if len(params[i].sub) == 0 {
				// Truncated semicolon-form 48; stop parsing malformed SGR args.
				return
			}
		case code == 49:
			p.sgr.bgBase = VGABlack
			p.sgr.bgBright = false
			p.sgr.bgExt = false
		case code >= 90 && code <= 97:
			p.sgr.fgBase = ANSIToVGA[code-90]
			p.sgr.fgBright = true
			p.sgr.fgExt = false
		case code >= 100 && code <= 107:
			p.sgr.bgBase = ANSIToVGA[code-100]
			p.sgr.bgBright = true
			p.sgr.bgExt = false
		}
	}
}

// parseExtendedSGRColor parses 38/48 256-color and 24-bit TrueColor parameters
// in both semicolon form (38;5;n / 38;2;r;g;b) and ISO-8613-3 colon subparam
// form (38:5:n / 38:2:r:g:b / 38:2::r:g:b).
func parseExtendedSGRColor(params []csiParam, idx int) (Color, int, bool) {
	// Colon subparameter form (all inside params[idx].sub)
	sub := params[idx].sub
	if len(sub) > 0 {
		switch sub[0].val {
		case 5:
			if len(sub) >= 2 {
				return Xterm(clampByte(sub[1].val)), 0, true
			}
		case 2:
			if len(sub) >= 5 {
				// ISO-8613-3: 38:2:<colorspace>:r:g:b
				return RGB(clampByte(sub[2].val), clampByte(sub[3].val), clampByte(sub[4].val)), 0, true
			}
			if len(sub) == 4 {
				// Shorthand colon form: 38:2:r:g:b
				return RGB(clampByte(sub[1].val), clampByte(sub[2].val), clampByte(sub[3].val)), 0, true
			}
		}
		return Color{}, 0, false
	}

	// Standard semicolon form
	if idx+1 >= len(params) {
		return Color{}, 0, false
	}
	mode := params[idx+1].val
	switch mode {
	case 5:
		if idx+2 < len(params) {
			return Xterm(clampByte(params[idx+2].val)), 2, true
		}
	case 2:
		if idx+4 < len(params) {
			return RGB(
				clampByte(params[idx+2].val),
				clampByte(params[idx+3].val),
				clampByte(params[idx+4].val),
			), 4, true
		}
	}
	return Color{}, 0, false
}

func (p *Parser) eraseDisplay(mode int) {
	blank := p.resolveCell(' ', ' ')
	switch mode {
	case 0: // Cursor to end of canvas
		if p.row >= p.canvas.Height {
			return
		}
		for x := p.col; x < p.canvas.Width; x++ {
			p.canvas.Cells[p.row*p.canvas.Width+x] = blank
			p.markDirty(x, p.row)
		}
		for y := p.row + 1; y < p.canvas.Height; y++ {
			rowOff := y * p.canvas.Width
			for x := 0; x < p.canvas.Width; x++ {
				p.canvas.Cells[rowOff+x] = blank
			}
			p.markDirtyRect(0, y, p.canvas.Width, y+1)
		}
	case 1: // Start of canvas through cursor
		p.canvas.EnsureHeight(p.row + 1)
		for y := 0; y < p.row; y++ {
			rowOff := y * p.canvas.Width
			for x := 0; x < p.canvas.Width; x++ {
				p.canvas.Cells[rowOff+x] = blank
			}
			p.markDirtyRect(0, y, p.canvas.Width, y+1)
		}
		for x := 0; x <= p.col && x < p.canvas.Width; x++ {
			p.canvas.Cells[p.row*p.canvas.Width+x] = blank
			p.markDirty(x, p.row)
		}
	case 2: // Clear entire canvas and home cursor to (0, 0) per DOS ANSI.SYS
		if p.canvas.Height > 0 {
			for i := range p.canvas.Cells {
				p.canvas.Cells[i] = blank
			}
			p.markDirtyRect(0, 0, p.canvas.Width, p.canvas.Height)
		}
		p.col = 0
		p.row = 0
		p.pendingWrap = false
	}
}

func (p *Parser) eraseLine(mode int) {
	p.canvas.EnsureHeight(p.row + 1)
	blank := p.resolveCell(' ', ' ')
	rowOff := p.row * p.canvas.Width

	startX, endX := 0, p.canvas.Width
	switch mode {
	case 0:
		startX = p.col
	case 1:
		endX = p.col + 1
		if endX > p.canvas.Width {
			endX = p.canvas.Width
		}
	case 2:
		// full row [0, Width)
	default:
		return
	}

	for x := startX; x < endX; x++ {
		p.canvas.Cells[rowOff+x] = blank
	}
	if startX < endX {
		p.markDirtyRect(startX, p.row, endX, p.row+1)
	}
}

func (p *Parser) resolveCell(glyph byte, r rune) Cell {
	fg, bg, blinking := p.sgr.resolve(p.iceColors)
	return Cell{
		Glyph:     glyph,
		Rune:      r,
		FG:        fg,
		BG:        bg,
		Bold:      p.sgr.bold,
		Blink:     blinking,
		Reverse:   p.sgr.reverse,
		Underline: p.sgr.underline,
	}
}

func (p *Parser) putCell(glyph byte, r rune) {
	if p.pendingWrap && p.autowrap {
		p.col = 0
		p.row++
		p.pendingWrap = false
	}
	p.canvas.EnsureHeight(p.row + 1)
	p.canvas.Cells[p.row*p.canvas.Width+p.col] = p.resolveCell(glyph, r)
	p.markDirty(p.col, p.row)

	if p.col >= p.canvas.Width-1 {
		p.col = p.canvas.Width - 1
		if p.autowrap {
			p.pendingWrap = true
		}
	} else {
		p.col++
	}
}

func (p *Parser) markDirty(x, y int) {
	p.dirty = p.dirty.AddPoint(x, y)
	p.changed = true
}

func (p *Parser) markDirtyRect(minX, minY, maxX, maxY int) {
	if minX >= maxX || minY >= maxY {
		return
	}
	p.dirty = p.dirty.Union(Rect{MinX: minX, MinY: minY, MaxX: maxX, MaxY: maxY})
	p.changed = true
}

func normalizeFormat(f string) string {
	f = strings.ToLower(strings.TrimSpace(f))
	return strings.TrimPrefix(f, ".")
}

func isPlainTextFormat(f string) bool {
	switch f {
	case "asc", "ascii", "nfo", "diz", "txt":
		return true
	default:
		return false
	}
}

// measurePlainWidth computes the longest line width in characters for plain
// ASCII/NFO payloads (respecting 8-column tabs and UTF-8 rune boundaries).
func measurePlainWidth(payload []byte, enc cp437.Encoding) int {
	data := payload
	if enc == cp437.UTF8 && len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		data = data[3:]
	}

	maxW := 0
	col := 0
	hasNewline := false

	if enc == cp437.UTF8 {
		for i := 0; i < len(data); {
			r, size := utf8.DecodeRune(data[i:])
			i += size
			switch r {
			case '\r':
				if col > maxW {
					maxW = col
				}
				col = 0
			case '\n':
				hasNewline = true
				if col > maxW {
					maxW = col
				}
				col = 0
			case '\t':
				col = (col + 8) &^ 7
			case '\b':
				if col > 0 {
					col--
				}
			case 0x00, 0x07:
				// ignored
			default:
				col++
			}
		}
	} else {
		for _, b := range data {
			switch b {
			case '\r':
				if col > maxW {
					maxW = col
				}
				col = 0
			case '\n':
				hasNewline = true
				if col > maxW {
					maxW = col
				}
				col = 0
			case '\t':
				col = (col + 8) &^ 7
			case '\b':
				if col > 0 {
					col--
				}
			case 0x00, 0x07:
				// ignored
			default:
				col++
			}
		}
	}

	if col > maxW {
		maxW = col
	}
	if maxW == 0 {
		return DefaultWidth
	}
	// If an unwrapped raw stream has no newlines and exceeds 80 cols, wrap at 80.
	if !hasNewline && maxW > DefaultWidth {
		return DefaultWidth
	}
	return maxW
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampByte(v int) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}
