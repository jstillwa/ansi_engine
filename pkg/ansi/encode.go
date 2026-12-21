package ansi

import (
	"bytes"
	"strconv"
	"unicode/utf8"

	"github.com/jstillwa/ansi_engine/pkg/cp437"
	"github.com/jstillwa/ansi_engine/pkg/sauce"
)

// EncodeANSI serializes a Canvas back into a clean .ans byte stream with
// minimal SGR delta sequences and optional trailing SAUCE 00.5 metadata (when
// c.Sauce != nil).
func EncodeANSI(c *Canvas) []byte {
	if c == nil {
		return nil
	}

	var buf bytes.Buffer
	buf.Grow(c.Width * c.Height * 2)

	// Emit SyncTERM iCE toggle when the canvas uses iCE colors and has no
	// SAUCE record declaring NonBlink so the stream self-describes accurately.
	if c.ICEColors && (c.Sauce == nil || !c.Sauce.NonBlink()) {
		buf.WriteString("\x1b[?33h")
	}

	curFG := VGA(VGALightGray)
	curBG := VGA(VGABlack)
	curBold := false
	curBlinkAttr := false // tracks SGR 5 state (either blink or iCE bright BG)
	curUnderline := false
	defaultBG := VGA(VGABlack)
	useUTF8 := c.Encoding == cp437.UTF8

	var codes []int
	var runeBuf [utf8.UTFMax]byte

	emitSGR := func(targetFG, targetBG Color, targetBlink, targetUnderline bool, includeFG bool) {
		codes = codes[:0]

		wantBold := curBold
		if includeFG && targetFG.Kind == ColorIndexed16 {
			wantBold = targetFG.Index >= 8
		}

		wantBlinkAttr := curBlinkAttr
		if c.ICEColors {
			if targetBG.Kind == ColorIndexed16 {
				wantBlinkAttr = targetBG.Index >= 8
			} else {
				wantBlinkAttr = false
			}
		} else if includeFG {
			wantBlinkAttr = targetBlink
		}

		// Determine if attributes changed.
		fgChanged := includeFG && (targetFG != curFG || (targetFG.Kind == ColorIndexed16 && wantBold != curBold))
		bgChanged := targetBG != curBG || (c.ICEColors && wantBlinkAttr != curBlinkAttr)
		blinkChanged := !c.ICEColors && includeFG && wantBlinkAttr != curBlinkAttr
		underlineChanged := targetUnderline != curUnderline

		if !fgChanged && !bgChanged && !blinkChanged && !underlineChanged {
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
		if curUnderline && !targetUnderline {
			codes = append(codes, 24)
			curUnderline = false
		}

		if wantBold && !curBold {
			codes = append(codes, 1)
			curBold = true
		}
		if wantBlinkAttr && !curBlinkAttr {
			codes = append(codes, 5)
			curBlinkAttr = true
		}
		if targetUnderline && !curUnderline {
			codes = append(codes, 4)
			curUnderline = true
		}

		if fgChanged {
			switch targetFG.Kind {
			case ColorIndexed16:
				codes = append(codes, 30+int(VGAToANSI[targetFG.Index&0x07]))
			case ColorIndexed256:
				codes = append(codes, 38, 5, int(targetFG.Index))
			case ColorRGB:
				codes = append(codes, 38, 2, int(targetFG.R), int(targetFG.G), int(targetFG.B))
			}
			curFG = targetFG
		}

		if bgChanged {
			switch targetBG.Kind {
			case ColorIndexed16:
				if targetBG.Index >= 8 && !c.ICEColors {
					codes = append(codes, 100+int(VGAToANSI[targetBG.Index&0x07]))
				} else {
					codes = append(codes, 40+int(VGAToANSI[targetBG.Index&0x07]))
				}
			case ColorIndexed256:
				codes = append(codes, 48, 5, int(targetBG.Index))
			case ColorRGB:
				codes = append(codes, 48, 2, int(targetBG.R), int(targetBG.G), int(targetBG.B))
			}
			curBG = targetBG
		}

		if len(codes) == 0 {
			return
		}
		buf.WriteString("\x1b[")
		for i, code := range codes {
			if i > 0 {
				buf.WriteByte(';')
			}
			buf.WriteString(strconv.Itoa(code))
		}
		buf.WriteByte('m')
	}

	for y := 0; y < c.Height; y++ {
		row := c.Row(y)

		// Trim trailing default-background blank cells to keep output compact.
		end := len(row)
		for end > 0 {
			cell := row[end-1]
			if cell.IsBlank() && !cell.Underline && cell.BG == defaultBG {
				end--
			} else {
				break
			}
		}

		// Ensure a completely blank final row still materializes on re-parse.
		if end == 0 && y == c.Height-1 && len(row) > 0 {
			end = 1
		}

		for x := 0; x < end; x++ {
			cell := row[x]
			includeFG := !cell.IsBlank() || cell.Underline
			emitSGR(cell.FG, cell.BG, cell.Blink, cell.Underline, includeFG)

			if useUTF8 {
				r := cell.Rune
				if r == 0 {
					r = ' '
				}
				if r < 0x20 || r == 0x7F {
					r = cp437.ToRune(byte(r))
				}
				n := utf8.EncodeRune(runeBuf[:], r)
				buf.Write(runeBuf[:n])
			} else {
				g := cell.Glyph
				if g == 0 && cell.Rune != 0 && cell.Rune != ' ' {
					g = cp437.FallbackCP437(cell.Rune)
				}
				buf.WriteByte(safeANSIGlyphByte(g))
			}
		}

		if y < c.Height-1 {
			// Reset BG before CRLF if non-default so terminals don't smear BG.
			if curBG != defaultBG || curBlinkAttr {
				buf.WriteString("\x1b[0m")
				curFG = VGA(VGALightGray)
				curBG = defaultBG
				curBold = false
				curBlinkAttr = false
				curUnderline = false
			}
			buf.WriteString("\r\n")
		}
	}

	// Reset attributes at end of stream if non-default.
	if curFG != VGA(VGALightGray) || curBG != defaultBG || curBold || curBlinkAttr || curUnderline {
		buf.WriteString("\x1b[0m")
	}

	payload := buf.Bytes()
	if c.Sauce == nil {
		return payload
	}

	recCopy := *c.Sauce
	if recCopy.DataType == sauce.DataTypeNone {
		recCopy.DataType = sauce.DataTypeCharacter
		recCopy.FileType = sauce.FileTypeANSi
	}
	if recCopy.TInfo1 == 0 && c.Width > 0 {
		recCopy.TInfo1 = uint16(c.Width)
	}
	if recCopy.TInfo2 == 0 && c.Height > 0 {
		recCopy.TInfo2 = uint16(c.Height)
	}
	recCopy.FileSize = uint32(len(payload))
	return sauce.Append(payload, &recCopy)
}

// safeANSIGlyphByte replaces active ANSI stream control bytes with space so
// serialized .ans streams cannot trigger unintended CR/LF/TAB/BS/EOF/ESC.
func safeANSIGlyphByte(b byte) byte {
	switch b {
	case 0x00, 0x07, 0x08, 0x09, 0x0A, 0x0D, 0x1A, 0x1B:
		return ' '
	default:
		return b
	}
}
