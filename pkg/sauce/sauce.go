// Package sauce implements reading and writing SAUCE 00.5 metadata records
// and COMNT comment blocks for ANSI, ASCII, BinaryText, and BBS art files.
package sauce

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/jstillwa/ansi_engine/pkg/cp437"
)

const (
	// RecordSize is the fixed byte length of a SAUCE 00 record.
	RecordSize = 128
	// CommentHeaderSize is the length of the "COMNT" block magic.
	CommentHeaderSize = 5
	// CommentLineSize is the fixed byte length of each SAUCE comment line.
	CommentLineSize = 64
	// MaxComments is the maximum number of comment lines representable in SAUCE.
	MaxComments = 255
	// Magic is the 5-byte SAUCE identifier.
	Magic = "SAUCE"
	// Version00 is the SAUCE 00.5 version field.
	Version00 = "00"
	// CommentMagic is the 5-byte COMNT block identifier.
	CommentMagic = "COMNT"
	// EOFByte is the DOS SUB (Ctrl-Z) end-of-file separator preceding SAUCE.
	EOFByte = 0x1A
)

// DataType identifies the primary SAUCE file category.
type DataType uint8

const (
	DataTypeNone       DataType = 0
	DataTypeCharacter  DataType = 1
	DataTypeBitmap     DataType = 2
	DataTypeVector     DataType = 3
	DataTypeAudio      DataType = 4
	DataTypeBinaryText DataType = 5
	DataTypeXBin       DataType = 6
	DataTypeArchive    DataType = 7
	DataTypeExecutable DataType = 8
)

// String returns the human-readable name of a SAUCE DataType.
func (d DataType) String() string {
	switch d {
	case DataTypeNone:
		return "None"
	case DataTypeCharacter:
		return "Character"
	case DataTypeBitmap:
		return "Bitmap"
	case DataTypeVector:
		return "Vector"
	case DataTypeAudio:
		return "Audio"
	case DataTypeBinaryText:
		return "BinaryText"
	case DataTypeXBin:
		return "XBin"
	case DataTypeArchive:
		return "Archive"
	case DataTypeExecutable:
		return "Executable"
	default:
		return fmt.Sprintf("DataType(%d)", d)
	}
}

// FileType values when DataType == DataTypeCharacter.
const (
	FileTypeASCII      uint8 = 0
	FileTypeANSi       uint8 = 1
	FileTypeANSiMation uint8 = 2
	FileTypeRIP        uint8 = 3
	FileTypePCBoard    uint8 = 4
	FileTypeAvatar     uint8 = 5
	FileTypeHTML       uint8 = 6
	FileTypeSource     uint8 = 7
	FileTypeTundraDraw uint8 = 8
)

// LetterSpacing represents bits 1–2 (LL) of SAUCE ANSiFlags.
type LetterSpacing uint8

const (
	LetterSpacingLegacy  LetterSpacing = 0 // 00: Legacy / no preference (default 8px)
	LetterSpacing8px     LetterSpacing = 1 // 01: 8-pixel font
	LetterSpacing9px     LetterSpacing = 2 // 10: 9-pixel VGA font (LGE 0xC0–0xDF)
	LetterSpacingInvalid LetterSpacing = 3 // 11: Reserved / invalid
)

// String returns a concise name for the letter spacing preference.
func (l LetterSpacing) String() string {
	switch l {
	case LetterSpacingLegacy:
		return "legacy"
	case LetterSpacing8px:
		return "8px"
	case LetterSpacing9px:
		return "9px"
	default:
		return "invalid"
	}
}

// AspectRatio represents bits 3–4 (AA) of SAUCE ANSiFlags.
type AspectRatio uint8

const (
	AspectRatioNone    AspectRatio = 0 // 00: Legacy / no preference
	AspectRatioLegacy  AspectRatio = 1 // 01: Legacy CRT non-square pixels (4:3 stretch)
	AspectRatioSquare  AspectRatio = 2 // 10: Modern 1:1 square pixels
	AspectRatioInvalid AspectRatio = 3 // 11: Reserved / invalid
)

// String returns a concise name for the aspect ratio preference.
func (a AspectRatio) String() string {
	switch a {
	case AspectRatioNone:
		return "none"
	case AspectRatioLegacy:
		return "legacy"
	case AspectRatioSquare:
		return "square"
	default:
		return "invalid"
	}
}

// ANSiFlags encodes the SAUCE 00.5 TFlags bitfield for Character (ASCII, ANSi,
// ANSiMation) and BinaryText files:
//
//	Bit 0:   B  - Non-Blink (iCE Colors)
//	Bit 1-2: LL - Letter Spacing (8px / 9px / legacy)
//	Bit 3-4: AA - Aspect Ratio (legacy CRT / square / none)
//	Bit 5-7: Reserved (0)
type ANSiFlags uint8

// NewANSiFlags constructs an ANSiFlags bitfield from typed components.
func NewANSiFlags(nonBlink bool, ls LetterSpacing, ar AspectRatio) ANSiFlags {
	var f ANSiFlags
	f.SetNonBlink(nonBlink)
	f.SetLetterSpacing(ls)
	f.SetAspectRatio(ar)
	return f
}

// NonBlink reports whether the Non-Blink (iCE Color) bit is set.
func (f ANSiFlags) NonBlink() bool {
	return (f & 0x01) != 0
}

// ICEColors is an alias for NonBlink.
func (f ANSiFlags) ICEColors() bool {
	return f.NonBlink()
}

// SetNonBlink sets or clears the Non-Blink (iCE Color) bit.
func (f *ANSiFlags) SetNonBlink(v bool) {
	if v {
		*f |= 0x01
	} else {
		*f &^= 0x01
	}
}

// LetterSpacing returns the 2-bit letter spacing preference (bits 1–2).
func (f ANSiFlags) LetterSpacing() LetterSpacing {
	return LetterSpacing((f >> 1) & 0x03)
}

// SetLetterSpacing sets bits 1–2 of the flags to ls.
func (f *ANSiFlags) SetLetterSpacing(ls LetterSpacing) {
	*f = (*f &^ (0x03 << 1)) | (ANSiFlags(ls&0x03) << 1)
}

// AspectRatio returns the 2-bit pixel aspect ratio preference (bits 3–4).
func (f ANSiFlags) AspectRatio() AspectRatio {
	return AspectRatio((f >> 3) & 0x03)
}

// SetAspectRatio sets bits 3–4 of the flags to ar.
func (f *ANSiFlags) SetAspectRatio(ar AspectRatio) {
	*f = (*f &^ (0x03 << 3)) | (ANSiFlags(ar&0x03) << 3)
}

// Record holds a parsed SAUCE 00.5 metadata record and optional COMNT lines.
type Record struct {
	Version  string
	Title    string
	Author   string
	Group    string
	Date     string // CCYYMMDD
	FileSize uint32
	DataType DataType
	FileType uint8
	TInfo1   uint16
	TInfo2   uint16
	TInfo3   uint16
	TInfo4   uint16
	TFlags   ANSiFlags
	TInfoS   string // Font name (ZString, up to 22 bytes)
	Comments []string
}

// Width returns the declared width in columns (TInfo1 for Character files, or
// FileType*2 for BinaryText files). Returns 0 if unspecified or r is nil.
func (r *Record) Width() int {
	if r == nil {
		return 0
	}
	if r.DataType == DataTypeBinaryText {
		return int(r.FileType) * 2
	}
	return int(r.TInfo1)
}

// Height returns the advisory height in lines (TInfo2). Returns 0 if
// unspecified or r is nil.
func (r *Record) Height() int {
	if r == nil {
		return 0
	}
	return int(r.TInfo2)
}

// FontName returns the SAUCE TInfoS font name (e.g. "IBM VGA", "Amiga Topaz 2+").
func (r *Record) FontName() string {
	if r == nil {
		return ""
	}
	return r.TInfoS
}

// NonBlink reports whether SAUCE ANSiFlags enable iCE (non-blink) colors.
func (r *Record) NonBlink() bool {
	if r == nil {
		return false
	}
	return r.TFlags.NonBlink()
}

// ICEColors is an alias for NonBlink.
func (r *Record) ICEColors() bool {
	return r.NonBlink()
}

// LetterSpacing returns the SAUCE letter spacing preference.
func (r *Record) LetterSpacing() LetterSpacing {
	if r == nil {
		return LetterSpacingLegacy
	}
	return r.TFlags.LetterSpacing()
}

// AspectRatio returns the SAUCE pixel aspect ratio preference.
func (r *Record) AspectRatio() AspectRatio {
	if r == nil {
		return AspectRatioNone
	}
	return r.TFlags.AspectRatio()
}

// FormattedDate returns Date formatted as YYYY-MM-DD when it is an 8-digit
// CCYYMMDD string, or the raw Date string otherwise.
func (r *Record) FormattedDate() string {
	if r == nil {
		return ""
	}
	if len(r.Date) == 8 {
		allDigits := true
		for i := 0; i < 8; i++ {
			if r.Date[i] < '0' || r.Date[i] > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			return r.Date[0:4] + "-" + r.Date[4:6] + "-" + r.Date[6:8]
		}
	}
	return r.Date
}

// FileTypeName returns a human-readable description of the file type.
func (r *Record) FileTypeName() string {
	if r == nil {
		return ""
	}
	if r.DataType == DataTypeCharacter {
		switch r.FileType {
		case FileTypeASCII:
			return "ASCII"
		case FileTypeANSi:
			return "ANSi"
		case FileTypeANSiMation:
			return "ANSiMation"
		case FileTypeRIP:
			return "RIP"
		case FileTypePCBoard:
			return "PCBoard"
		case FileTypeAvatar:
			return "Avatar"
		case FileTypeHTML:
			return "HTML"
		case FileTypeSource:
			return "Source"
		case FileTypeTundraDraw:
			return "TundraDraw"
		default:
			return fmt.Sprintf("Character(%d)", r.FileType)
		}
	}
	return r.DataType.String()
}

// Parse inspects data for a trailing SAUCE 00.5 record (and optional COMNT
// block). It returns:
//   - rec: the parsed *Record, or nil if no SAUCE 00 record is present
//   - payload: a sub-slice of data with SAUCE, COMNT, and a single trailing
//     0x1A EOF separator stripped
//   - err: reserved for future hard parse errors (currently always nil for valid/absent SAUCE)
func Parse(data []byte) (*Record, []byte, error) {
	if len(data) < RecordSize {
		return nil, stripTrailingEOF(data), nil
	}

	sauceStart := len(data) - RecordSize
	raw := data[sauceStart:]
	if string(raw[0:5]) != Magic || string(raw[5:7]) != Version00 {
		return nil, stripTrailingEOF(data), nil
	}

	rec := &Record{
		Version:  string(raw[5:7]),
		Title:    decodePaddedCP437(raw[7:42]),
		Author:   decodePaddedCP437(raw[42:62]),
		Group:    decodePaddedCP437(raw[62:82]),
		Date:     strings.TrimRight(string(raw[82:90]), " \x00"),
		FileSize: binary.LittleEndian.Uint32(raw[90:94]),
		DataType: DataType(raw[94]),
		FileType: raw[95],
		TInfo1:   binary.LittleEndian.Uint16(raw[96:98]),
		TInfo2:   binary.LittleEndian.Uint16(raw[98:100]),
		TInfo3:   binary.LittleEndian.Uint16(raw[100:102]),
		TInfo4:   binary.LittleEndian.Uint16(raw[102:104]),
		TFlags:   ANSiFlags(raw[105]),
		TInfoS:   decodeZStringCP437(raw[106:128]),
	}

	payloadEnd := sauceStart
	commentCount := int(raw[104])
	if commentCount > 0 {
		comntLen := CommentHeaderSize + commentCount*CommentLineSize
		if payloadEnd >= comntLen {
			comntStart := payloadEnd - comntLen
			if string(data[comntStart:comntStart+CommentHeaderSize]) == CommentMagic {
				rec.Comments = make([]string, commentCount)
				linesBase := comntStart + CommentHeaderSize
				for i := 0; i < commentCount; i++ {
					lineStart := linesBase + i*CommentLineSize
					rec.Comments[i] = decodePaddedCP437(data[lineStart : lineStart+CommentLineSize])
				}
				payloadEnd = comntStart
			}
		}
	}

	payload := stripTrailingEOF(data[:payloadEnd])
	return rec, payload, nil
}

// Strip removes any trailing SAUCE record, COMNT block, and single 0x1A EOF
// marker from data and returns the art payload sub-slice.
func Strip(data []byte) []byte {
	_, payload, _ := Parse(data)
	return payload
}

// Append returns a new byte slice containing payload, a 0x1A EOF separator,
// an optional COMNT block (when len(rec.Comments) > 0), and the 128-byte
// SAUCE 00.5 record. If rec is nil, a copy of payload is returned unchanged.
// When rec.FileSize is 0, the written FileSize field defaults to len(payload).
func Append(payload []byte, rec *Record) []byte {
	if rec == nil {
		out := make([]byte, len(payload))
		copy(out, payload)
		return out
	}

	commentCount := len(rec.Comments)
	if commentCount > MaxComments {
		commentCount = MaxComments
	}

	totalLen := len(payload) + 1 + RecordSize
	if commentCount > 0 {
		totalLen += CommentHeaderSize + commentCount*CommentLineSize
	}

	out := make([]byte, 0, totalLen)
	out = append(out, payload...)
	out = append(out, EOFByte)

	if commentCount > 0 {
		out = append(out, CommentMagic...)
		var line [CommentLineSize]byte
		for i := 0; i < commentCount; i++ {
			encodePaddedCP437(line[:], rec.Comments[i], ' ')
			out = append(out, line[:]...)
		}
	}

	var raw [RecordSize]byte
	copy(raw[0:5], Magic)
	ver := rec.Version
	if len(ver) != 2 {
		ver = Version00
	}
	copy(raw[5:7], ver)

	encodePaddedCP437(raw[7:42], rec.Title, ' ')
	encodePaddedCP437(raw[42:62], rec.Author, ' ')
	encodePaddedCP437(raw[62:82], rec.Group, ' ')
	encodePaddedASCII(raw[82:90], rec.Date, ' ')

	fileSize := rec.FileSize
	if fileSize == 0 {
		fileSize = uint32(len(payload))
	}
	binary.LittleEndian.PutUint32(raw[90:94], fileSize)

	raw[94] = byte(rec.DataType)
	raw[95] = rec.FileType
	binary.LittleEndian.PutUint16(raw[96:98], rec.TInfo1)
	binary.LittleEndian.PutUint16(raw[98:100], rec.TInfo2)
	binary.LittleEndian.PutUint16(raw[100:102], rec.TInfo3)
	binary.LittleEndian.PutUint16(raw[102:104], rec.TInfo4)
	raw[104] = byte(commentCount)
	raw[105] = byte(rec.TFlags)
	encodePaddedCP437(raw[106:128], rec.TInfoS, 0x00)

	out = append(out, raw[:]...)
	return out
}

func stripTrailingEOF(data []byte) []byte {
	if len(data) > 0 && data[len(data)-1] == EOFByte {
		return data[:len(data)-1]
	}
	return data
}

func decodePaddedCP437(b []byte) string {
	trimmed := bytes.TrimRight(b, " \x00")
	return cp437.Decode(trimmed)
}

func decodeZStringCP437(b []byte) string {
	if nul := bytes.IndexByte(b, 0x00); nul >= 0 {
		b = b[:nul]
	}
	trimmed := bytes.TrimRight(b, " ")
	return cp437.Decode(trimmed)
}

func encodePaddedCP437(dst []byte, s string, pad byte) {
	for i := range dst {
		dst[i] = pad
	}
	enc := cp437.EncodeCP437(s)
	copy(dst, enc)
}

func encodePaddedASCII(dst []byte, s string, pad byte) {
	for i := range dst {
		dst[i] = pad
	}
	for i := 0; i < len(s) && i < len(dst); i++ {
		c := s[i]
		if c < 0x20 || c > 0x7E {
			c = ' '
		}
		dst[i] = c
	}
}
