package sauce

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestANSiFlagsBitLayout(t *testing.T) {
	f := NewANSiFlags(true, LetterSpacing9px, AspectRatioLegacy)
	// Bit 0 = 1 (NonBlink), Bits 1-2 = 10 (2 << 1 = 4), Bits 3-4 = 01 (1 << 3 = 8) => 1 + 4 + 8 = 13 (0x0D)
	if f != 0x0D {
		t.Fatalf("ANSiFlags = 0x%02X, want 0x0D", byte(f))
	}
	if !f.NonBlink() || !f.ICEColors() {
		t.Errorf("NonBlink/ICEColors = false, want true")
	}
	if got := f.LetterSpacing(); got != LetterSpacing9px || got.String() != "9px" {
		t.Errorf("LetterSpacing = %v (%q), want 9px", got, got.String())
	}
	if got := f.AspectRatio(); got != AspectRatioLegacy || got.String() != "legacy" {
		t.Errorf("AspectRatio = %v (%q), want legacy", got, got.String())
	}

	f.SetNonBlink(false)
	f.SetLetterSpacing(LetterSpacing8px)
	f.SetAspectRatio(AspectRatioSquare)
	// Bit 0 = 0, Bits 1-2 = 01 (2), Bits 3-4 = 10 (16) => 18 (0x12)
	if f != 0x12 {
		t.Fatalf("updated ANSiFlags = 0x%02X, want 0x12", byte(f))
	}
	if f.NonBlink() {
		t.Errorf("NonBlink should be false")
	}
	if f.LetterSpacing() != LetterSpacing8px {
		t.Errorf("LetterSpacing = %v, want 8px", f.LetterSpacing())
	}
	if f.AspectRatio() != AspectRatioSquare {
		t.Errorf("AspectRatio = %v, want square", f.AspectRatio())
	}
}

func TestRoundTripWithCommentsAndCP437(t *testing.T) {
	payload := []byte("\x1b[1;36mHELLO BBS\x1b[0m\r\n")
	orig := &Record{
		Title:    "SysOp's Café ╔═╗",
		Author:   "DeadPhish",
		Group:    "ACiD Productions",
		Date:     "19960704",
		DataType: DataTypeCharacter,
		FileType: FileTypeANSi,
		TInfo1:   80,
		TInfo2:   42,
		TFlags:   NewANSiFlags(true, LetterSpacing9px, AspectRatioLegacy),
		TInfoS:   "IBM VGA",
		Comments: []string{
			"Drawn in PabloDraw with ░▒▓ blocks!",
			"Call The Underground BBS: 28.8k",
		},
	}

	full := Append(payload, orig)
	expectedLen := len(payload) + 1 + CommentHeaderSize + 2*CommentLineSize + RecordSize
	if len(full) != expectedLen {
		t.Fatalf("Append length = %d, want %d", len(full), expectedLen)
	}

	got, stripped, err := Parse(full)
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	if !bytes.Equal(stripped, payload) {
		t.Fatalf("stripped payload = %q, want %q", stripped, payload)
	}
	if got == nil {
		t.Fatalf("expected non-nil Record")
	}
	if got.Version != "00" {
		t.Errorf("Version = %q, want 00", got.Version)
	}
	if got.Title != orig.Title {
		t.Errorf("Title = %q, want %q", got.Title, orig.Title)
	}
	if got.Author != orig.Author {
		t.Errorf("Author = %q, want %q", got.Author, orig.Author)
	}
	if got.Group != orig.Group {
		t.Errorf("Group = %q, want %q", got.Group, orig.Group)
	}
	if got.Date != "19960704" || got.FormattedDate() != "1996-07-04" {
		t.Errorf("Date = %q / %q", got.Date, got.FormattedDate())
	}
	if got.FileSize != uint32(len(payload)) {
		t.Errorf("FileSize = %d, want %d", got.FileSize, len(payload))
	}
	if got.DataType != DataTypeCharacter || got.FileType != FileTypeANSi || got.FileTypeName() != "ANSi" {
		t.Errorf("DataType/FileType = %v/%d (%s)", got.DataType, got.FileType, got.FileTypeName())
	}
	if got.Width() != 80 || got.Height() != 42 {
		t.Errorf("Width/Height = %d/%d, want 80/42", got.Width(), got.Height())
	}
	if got.FontName() != "IBM VGA" {
		t.Errorf("FontName = %q, want IBM VGA", got.FontName())
	}
	if !got.NonBlink() || got.LetterSpacing() != LetterSpacing9px || got.AspectRatio() != AspectRatioLegacy {
		t.Errorf("Flags mismatch: %02X", byte(got.TFlags))
	}
	if len(got.Comments) != 2 || got.Comments[0] != orig.Comments[0] || got.Comments[1] != orig.Comments[1] {
		t.Errorf("Comments = %#v, want %#v", got.Comments, orig.Comments)
	}
}

func TestParseAbsentSAUCEAndEOFStripping(t *testing.T) {
	// Short file without SAUCE
	rec, payload, err := Parse([]byte("plain ascii\r\n"))
	if err != nil || rec != nil || string(payload) != "plain ascii\r\n" {
		t.Fatalf("short plain: got (%v, %q, %v)", rec, payload, err)
	}

	// Short file with trailing 0x1A
	rec, payload, err = Parse([]byte("plain ascii\x1a"))
	if err != nil || rec != nil || string(payload) != "plain ascii" {
		t.Fatalf("short eof: got (%v, %q, %v)", rec, payload, err)
	}

	// >= 128 bytes without SAUCE magic
	big := bytes.Repeat([]byte("A"), 200)
	rec, payload, err = Parse(big)
	if err != nil || rec != nil || !bytes.Equal(payload, big) {
		t.Fatalf("big plain: got (%v, len=%d, %v)", rec, len(payload), err)
	}

	// Append with nil record copies payload safely
	cp := Append([]byte("abc"), nil)
	if string(cp) != "abc" {
		t.Fatalf("Append(nil) = %q, want abc", cp)
	}
}

func TestParseSAUCEWithoutEOFMarkerAndDirtyZString(t *testing.T) {
	payload := []byte("ART DATA")
	var raw [RecordSize]byte
	copy(raw[0:7], "SAUCE00")
	copy(raw[7:12], "Title")
	raw[94] = byte(DataTypeBinaryText)
	raw[95] = 80 // BinaryText width = 80 * 2 = 160!
	binary.LittleEndian.PutUint16(raw[96:98], 0)
	// ZString with dirty bytes after NUL terminator
	copy(raw[106:], "Amiga Topaz 2+\x00JUNK!!")

	data := append(append([]byte(nil), payload...), raw[:]...)
	rec, gotPayload, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	if !bytes.Equal(gotPayload, payload) {
		t.Fatalf("payload = %q, want %q", gotPayload, payload)
	}
	if rec.Width() != 160 {
		t.Errorf("BinaryText Width = %d, want 160", rec.Width())
	}
	if rec.FontName() != "Amiga Topaz 2+" {
		t.Errorf("FontName = %q, want %q", rec.FontName(), "Amiga Topaz 2+")
	}
}

func TestParseSAUCECorruptCommentHeaderDoesNotFail(t *testing.T) {
	payload := []byte("SAFE PAYLOAD")
	var raw [RecordSize]byte
	copy(raw[0:7], "SAUCE00")
	raw[104] = 2 // Claims 2 comments, but no COMNT block precedes record!
	data := append(append([]byte(nil), payload...), EOFByte)
	data = append(data, raw[:]...)

	rec, gotPayload, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	if rec == nil || len(rec.Comments) != 0 {
		t.Fatalf("expected record with 0 comments, got %#v", rec)
	}
	if !bytes.Equal(gotPayload, payload) {
		t.Fatalf("payload = %q, want %q", gotPayload, payload)
	}
}

func TestNilRecordHelpers(t *testing.T) {
	var r *Record
	if r.Width() != 0 || r.Height() != 0 || r.FontName() != "" || r.NonBlink() ||
		r.LetterSpacing() != LetterSpacingLegacy || r.AspectRatio() != AspectRatioNone ||
		r.FormattedDate() != "" || r.FileTypeName() != "" {
		t.Fatalf("nil Record helpers did not return safe zero values")
	}
}

func TestStripTruncationAndNames(t *testing.T) {
	rec := &Record{
		Title:    "This title is definitely longer than thirty-five characters!",
		Author:   "VeryLongAuthorNameExceeding20Chars",
		Group:    "VeryLongGroupNameExceeding20Chars",
		Date:     "20261220EXTRA",
		DataType: DataTypeCharacter,
		FileType: FileTypePCBoard,
		TInfo1:   80,
		TInfo2:   25,
		TInfo3:   1,
		TInfo4:   2,
		TInfoS:   "Amiga MicroKnight Plus Extra",
	}
	full := Append([]byte("BODY"), rec)
	if got := string(Strip(full)); got != "BODY" {
		t.Fatalf("Strip = %q, want BODY", got)
	}
	parsed, _, err := Parse(full)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Title) != 35 || len(parsed.Author) != 20 || len(parsed.Group) != 20 || len(parsed.Date) != 8 || len(parsed.TInfoS) != 22 {
		t.Errorf("truncation lengths unexpected: title=%d author=%d group=%d date=%d font=%d",
			len(parsed.Title), len(parsed.Author), len(parsed.Group), len(parsed.Date), len(parsed.TInfoS))
	}
	if parsed.TInfo3 != 1 || parsed.TInfo4 != 2 {
		t.Errorf("TInfo3/4 = %d/%d, want 1/2", parsed.TInfo3, parsed.TInfo4)
	}
	if parsed.FileTypeName() != "PCBoard" || parsed.DataType.String() != "Character" {
		t.Errorf("names = %q / %q", parsed.FileTypeName(), parsed.DataType.String())
	}
}
