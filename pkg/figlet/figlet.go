// Package figlet provides a zero-dependency FIGlet (.flf) banner font parser
// and horizontal kerning/smushing renderer with embedded BSD-3-Clause fonts.
package figlet

import (
	"bufio"
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Horizontal layout / smushing mode bits defined by the FIGfont v2 specification.
const (
	smEqual     = 1 << 0 // Rule 1: equal character smushing
	smLowline   = 1 << 1 // Rule 2: underscore smushing
	smHierarchy = 1 << 2 // Rule 3: hierarchy smushing
	smPair      = 1 << 3 // Rule 4: opposite pair smushing
	smBigX      = 1 << 4 // Rule 5: big X smushing
	smHardblank = 1 << 5 // Rule 6: hardblank smushing
	smKern      = 1 << 6 // Horizontal fitting (kerning)
	smSmush     = 1 << 7 // Horizontal smushing
)

// DefaultFontName is the fallback font used when Render is called with an empty font name.
const DefaultFontName = "standard"

// Required German character codes appearing right after ASCII 32..126 in every FIGfont v2 file.
var deutschCodes = [7]rune{196, 214, 220, 228, 246, 252, 223}

//go:embed fonts/*.flf
var embeddedFontsFS embed.FS

// Font represents a parsed FIGlet v2 (.flf) banner font.
// A parsed Font is immutable and safe for concurrent use by multiple goroutines.
type Font struct {
	Name           string
	Hardblank      rune
	Height         int
	Baseline       int
	MaxLength      int
	OldLayout      int
	FullLayout     int
	PrintDirection int
	Comment        string

	glyphs map[rune][][]rune
}

var (
	bundledFonts map[string]*Font
	bundledNames []string
)

func init() {
	entries, err := embeddedFontsFS.ReadDir("fonts")
	if err != nil {
		panic("figlet: failed to read embedded fonts: " + err.Error())
	}
	bundledFonts = make(map[string]*Font, len(entries))
	bundledNames = make([]string, 0, len(entries))

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".flf") {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), ".flf")
		data, err := embeddedFontsFS.ReadFile(path.Join("fonts", entry.Name()))
		if err != nil {
			panic("figlet: failed to read embedded font " + entry.Name() + ": " + err.Error())
		}
		f, err := ParseBytes(name, data)
		if err != nil {
			panic("figlet: failed to parse embedded font " + entry.Name() + ": " + err.Error())
		}
		key := strings.ToLower(name)
		bundledFonts[key] = f
		bundledNames = append(bundledNames, key)
	}
	sort.Strings(bundledNames)
}

// List returns the sorted names of all bundled FIGlet fonts.
func List() []string {
	out := make([]string, len(bundledNames))
	copy(out, bundledNames)
	return out
}

// Lookup finds a bundled FIGlet font by name (case-insensitive, optional ".flf" suffix).
func Lookup(name string) (*Font, bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	key = strings.TrimSuffix(key, ".flf")
	if key == "" {
		return nil, false
	}
	f, ok := bundledFonts[key]
	return f, ok
}

// Sentinel errors returned by Render and Parse.
var (
	ErrUnknownFont = errors.New("figlet: unknown font")
	ErrInvalidFont = errors.New("figlet: invalid font")
)

// Render renders text using the named bundled FIGlet font.
// If fontName is empty, DefaultFontName ("standard") is used.
func Render(text, fontName string) ([]string, error) {
	if strings.TrimSpace(fontName) == "" {
		fontName = DefaultFontName
	}
	f, ok := Lookup(fontName)
	if !ok {
		return nil, fmt.Errorf("%w %q (available: %s)", ErrUnknownFont, fontName, strings.Join(bundledNames, ", "))
	}
	return f.Render(text), nil
}

// ParseBytes parses a FIGfont v2 (.flf) font from raw bytes.
func ParseBytes(name string, data []byte) (*Font, error) {
	return Parse(name, bytes.NewReader(data))
}

// Parse parses a FIGfont v2 (.flf) font from r.
func Parse(name string, r io.Reader) (*Font, error) {
	lines, err := readAllLines(r)
	if err != nil {
		return nil, fmt.Errorf("figlet: reading %q: %w", name, err)
	}
	if len(lines) == 0 {
		return nil, fmt.Errorf("%w: empty font %q", ErrInvalidFont, name)
	}

	f, commentLines, err := parseHeader(name, lines[0])
	if err != nil {
		return nil, err
	}

	idx := 1
	if idx+commentLines > len(lines) {
		return nil, fmt.Errorf("%w: %q truncated inside comments (expected %d lines)", ErrInvalidFont, name, commentLines)
	}
	if commentLines > 0 {
		f.Comment = strings.Join(lines[idx:idx+commentLines], "\n")
	}
	idx += commentLines

	f.glyphs = make(map[rune][][]rune, 128)

	// 1. Required 95 printable ASCII characters (32..126).
	for code := rune(32); code <= 126; code++ {
		if idx+f.Height > len(lines) {
			return nil, fmt.Errorf("%w: %q truncated at ASCII char %d", ErrInvalidFont, name, code)
		}
		f.glyphs[code] = parseGlyph(lines[idx:idx+f.Height], f.Height)
		idx += f.Height
	}

	// 2. Required 7 German characters.
	for _, code := range deutschCodes {
		if idx+f.Height > len(lines) {
			return nil, fmt.Errorf("%w: %q truncated at German char %d", ErrInvalidFont, name, code)
		}
		f.glyphs[code] = parseGlyph(lines[idx:idx+f.Height], f.Height)
		idx += f.Height
	}

	// 3. Optional code-tagged extended characters until EOF.
	for idx < len(lines) {
		tagLine := strings.TrimSpace(lines[idx])
		idx++
		if tagLine == "" {
			continue
		}
		fields := strings.Fields(tagLine)
		if len(fields) == 0 {
			continue
		}
		codeVal, err := strconv.ParseInt(fields[0], 0, 64)
		if err != nil {
			// Stop cleanly if trailing non-tag garbage appears after valid characters.
			break
		}
		if idx+f.Height > len(lines) {
			break
		}
		glyph := parseGlyph(lines[idx:idx+f.Height], f.Height)
		idx += f.Height
		if codeVal >= 0 && codeVal <= unicode.MaxRune {
			f.glyphs[rune(codeVal)] = glyph
		}
	}

	return f, nil
}

func readAllLines(r io.Reader) ([]string, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	// Normalize CRLF and lone CR to LF.
	raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	raw = bytes.ReplaceAll(raw, []byte("\r"), []byte("\n"))

	var lines []string
	sc := bufio.NewScanner(bytes.NewReader(raw))
	// Allow wide lines in custom Unicode .flf files.
	sc.Buffer(make([]byte, 4096), 1024*1024)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return lines, nil
}

func parseHeader(name, headerLine string) (*Font, int, error) {
	if !strings.HasPrefix(headerLine, "flf2a") {
		return nil, 0, fmt.Errorf("%w: %q invalid signature (expected flf2a)", ErrInvalidFont, name)
	}
	rest := headerLine[5:]
	hardblank, hbSize := utf8.DecodeRuneInString(rest)
	if hardblank == utf8.RuneError && hbSize <= 1 {
		return nil, 0, fmt.Errorf("%w: %q missing or invalid hardblank", ErrInvalidFont, name)
	}
	fields := strings.Fields(rest[hbSize:])
	if len(fields) < 5 {
		return nil, 0, fmt.Errorf("%w: %q header requires at least 5 numeric parameters, got %d", ErrInvalidFont, name, len(fields))
	}

	parseInt := func(s string) (int, error) {
		return strconv.Atoi(s)
	}

	height, err := parseInt(fields[0])
	if err != nil || height < 1 {
		return nil, 0, fmt.Errorf("%w: %q invalid height %q", ErrInvalidFont, name, fields[0])
	}
	baseline, err := parseInt(fields[1])
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %q invalid baseline %q", ErrInvalidFont, name, fields[1])
	}
	maxLen, err := parseInt(fields[2])
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %q invalid max_length %q", ErrInvalidFont, name, fields[2])
	}
	oldLayout, err := parseInt(fields[3])
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %q invalid old_layout %q", ErrInvalidFont, name, fields[3])
	}
	commentLines, err := parseInt(fields[4])
	if err != nil || commentLines < 0 {
		return nil, 0, fmt.Errorf("%w: %q invalid comment_lines %q", ErrInvalidFont, name, fields[4])
	}

	printDir := 0
	if len(fields) >= 6 {
		if v, err := parseInt(fields[5]); err == nil {
			printDir = v
		}
	}

	var fullLayout int
	if len(fields) >= 7 {
		v, err := parseInt(fields[6])
		if err != nil {
			return nil, 0, fmt.Errorf("%w: %q invalid full_layout %q", ErrInvalidFont, name, fields[6])
		}
		fullLayout = v
	} else {
		// Derive full_layout from old_layout per FIGfont v2 specification.
		switch {
		case oldLayout < 0:
			fullLayout = 0
		case oldLayout == 0:
			fullLayout = smKern
		default:
			fullLayout = (oldLayout & 63) | smSmush
		}
	}

	return &Font{
		Name:           name,
		Hardblank:      hardblank,
		Height:         height,
		Baseline:       baseline,
		MaxLength:      maxLen,
		OldLayout:      oldLayout,
		FullLayout:     fullLayout,
		PrintDirection: printDir,
	}, commentLines, nil
}

func parseGlyph(rawRows []string, height int) [][]rune {
	rows := make([][]rune, height)
	maxWidth := 0
	for i := 0; i < height; i++ {
		s := strings.TrimRight(rawRows[i], " \t\r\n")
		runes := []rune(s)
		if len(runes) > 0 {
			endChar := runes[len(runes)-1]
			// Strip one endmark on non-final rows, and up to two on the final row.
			runes = runes[:len(runes)-1]
			if i == height-1 && len(runes) > 0 && runes[len(runes)-1] == endChar {
				runes = runes[:len(runes)-1]
			}
		}
		rows[i] = runes
		if len(runes) > maxWidth {
			maxWidth = len(runes)
		}
	}
	// Ensure uniform row widths within a glyph so smushing arithmetic is always bounds-safe.
	for i := 0; i < height; i++ {
		if len(rows[i]) < maxWidth {
			padded := make([]rune, maxWidth)
			copy(padded, rows[i])
			for j := len(rows[i]); j < maxWidth; j++ {
				padded[j] = ' '
			}
			rows[i] = padded
		}
	}
	return rows
}

// HasGlyph reports whether the font defines an explicit glyph for rune r.
func (f *Font) HasGlyph(r rune) bool {
	if f == nil {
		return false
	}
	_, ok := f.glyphs[r]
	return ok
}

// Render renders text into banner lines using the font's default horizontal
// layout (smushing, kerning, or full-width) and replaces hardblanks with spaces.
// Embedded newlines split text into stacked banner blocks of Height lines each.
func (f *Font) Render(text string) []string {
	if f == nil || f.Height <= 0 {
		return nil
	}
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	inputLines := strings.Split(normalized, "\n")

	result := make([]string, 0, len(inputLines)*f.Height)
	for _, line := range inputLines {
		result = append(result, f.renderSingleLine(line)...)
	}
	return result
}

// RenderString renders text and joins the resulting banner lines with '\n'.
func (f *Font) RenderString(text string) string {
	return strings.Join(f.Render(text), "\n")
}

func (f *Font) renderSingleLine(line string) []string {
	out := make([][]rune, f.Height)
	prevWidth := 0

	for _, r := range line {
		if r == '\t' {
			r = ' '
		} else if (r >= 0 && r < 0x20) || r == 0x7F {
			continue
		}

		glyph := f.resolveGlyph(r)
		if len(glyph) != f.Height {
			continue
		}
		currWidth := len(glyph[0])
		if currWidth == 0 {
			prevWidth = 0
			continue
		}

		outLen := len(out[0])
		smush := f.smushAmount(out, glyph, prevWidth, currWidth)

		if f.PrintDirection == 1 {
			// Right-to-left: prepend glyph onto the left of out.
			for row := 0; row < f.Height; row++ {
				merged := make([]rune, 0, currWidth+outLen-smush)
				merged = append(merged, glyph[row][:currWidth-smush]...)
				for k := 0; k < smush; k++ {
					lc := glyph[row][currWidth-smush+k]
					rc := out[row][k]
					m := f.smushChars(lc, rc, currWidth, prevWidth)
					if m == 0 {
						m = lc
					}
					merged = append(merged, m)
				}
				merged = append(merged, out[row][smush:]...)
				out[row] = merged
			}
		} else {
			// Left-to-right: append glyph onto the right of out.
			startK := 0
			if smush > outLen {
				startK = smush - outLen
			}
			for row := 0; row < f.Height; row++ {
				for k := startK; k < smush; k++ {
					col := outLen - smush + k
					m := f.smushChars(out[row][col], glyph[row][k], prevWidth, currWidth)
					if m != 0 {
						out[row][col] = m
					}
				}
				out[row] = append(out[row], glyph[row][smush:]...)
			}
		}
		prevWidth = currWidth
	}

	lines := make([]string, f.Height)
	for row := 0; row < f.Height; row++ {
		if len(out[row]) == 0 {
			lines[row] = ""
			continue
		}
		// Replace hardblanks with ordinary spaces in the final output.
		for i, ch := range out[row] {
			if ch == f.Hardblank {
				out[row][i] = ' '
			}
		}
		lines[row] = string(out[row])
	}
	return lines
}

// resolveGlyph returns the glyph for r with graceful ASCII/fallback mapping for unsupported runes.
func (f *Font) resolveGlyph(r rune) [][]rune {
	if g, ok := f.glyphs[r]; ok {
		return g
	}
	// Map common typographic Unicode punctuation & spaces to ASCII equivalents.
	switch r {
	case '\u00A0', '\u2000', '\u2001', '\u2002', '\u2003', '\u2009', '\u202F':
		if g, ok := f.glyphs[' ']; ok {
			return g
		}
	case '\u2018', '\u2019', '\u2032':
		if g, ok := f.glyphs['\'']; ok {
			return g
		}
	case '\u201C', '\u201D', '\u2033':
		if g, ok := f.glyphs['"']; ok {
			return g
		}
	case '\u2010', '\u2011', '\u2012', '\u2013', '\u2014', '\u2212':
		if g, ok := f.glyphs['-']; ok {
			return g
		}
	}
	if unicode.IsSpace(r) {
		if g, ok := f.glyphs[' ']; ok {
			return g
		}
	}
	if g, ok := f.glyphs['?']; ok {
		return g
	}
	if g, ok := f.glyphs[' ']; ok {
		return g
	}
	return nil
}

func (f *Font) smushAmount(out, glyph [][]rune, prevWidth, currWidth int) int {
	smushMode := f.FullLayout & 0xFF
	if smushMode&(smSmush|smKern) == 0 {
		return 0
	}

	outLen := len(out[0])
	maxSmush := currWidth
	if f.PrintDirection == 1 && maxSmush > outLen {
		maxSmush = outLen
	}

	for row := 0; row < f.Height; row++ {
		var ch1, ch2 rune
		var amt int

		if f.PrintDirection == 1 {
			// RTL: glyph is on the left, out is on the right.
			charbd := currWidth - 1
			for charbd >= 0 {
				ch1 = glyph[row][charbd]
				if ch1 != ' ' {
					break
				}
				charbd--
			}
			if charbd < 0 {
				charbd = 0
				ch1 = ' '
			}

			linebd := 0
			for linebd < outLen {
				ch2 = out[row][linebd]
				if ch2 != ' ' {
					break
				}
				linebd++
			}
			if linebd >= outLen {
				ch2 = 0
			}

			amt = linebd + currWidth - 1 - charbd
		} else {
			// LTR: out is on the left, glyph is on the right.
			linebd := outLen - 1
			for linebd >= 0 {
				ch1 = out[row][linebd]
				if ch1 != ' ' {
					break
				}
				linebd--
			}
			if linebd < 0 {
				linebd = 0
				ch1 = ' '
			}

			charbd := 0
			for charbd < currWidth {
				ch2 = glyph[row][charbd]
				if ch2 != ' ' {
					break
				}
				charbd++
			}
			if charbd >= currWidth {
				ch2 = 0
			}

			amt = charbd + outLen - 1 - linebd
		}

		if ch1 == 0 || ch1 == ' ' {
			amt++
		} else if ch2 != 0 {
			lWidth, rWidth := prevWidth, currWidth
			if f.PrintDirection == 1 {
				lWidth, rWidth = currWidth, prevWidth
			}
			if f.smushChars(ch1, ch2, lWidth, rWidth) != 0 {
				amt++
			}
		}

		if amt < maxSmush {
			maxSmush = amt
		}
	}

	if maxSmush < 0 {
		return 0
	}
	return maxSmush
}

func (f *Font) smushChars(lch, rch rune, prevWidth, currWidth int) rune {
	if lch == ' ' {
		return rch
	}
	if rch == ' ' {
		return lch
	}

	// Disallow overlapping if either character has width < 2 (FIGfont v2 rule).
	if prevWidth < 2 || currWidth < 2 {
		return 0
	}

	smushMode := f.FullLayout & 0xFF
	if smushMode&smSmush == 0 {
		return 0 // kerning only
	}

	// Universal smushing when no controlled rules (bits 0..5) are set.
	if smushMode&63 == 0 {
		if lch == f.Hardblank {
			return rch
		}
		if rch == f.Hardblank {
			return lch
		}
		if f.PrintDirection == 1 {
			return lch
		}
		return rch
	}

	// Rule 6: Hardblank smushing.
	if smushMode&smHardblank != 0 {
		if lch == f.Hardblank && rch == f.Hardblank {
			return lch
		}
	}
	if lch == f.Hardblank || rch == f.Hardblank {
		return 0
	}

	// Rule 1: Equal character smushing.
	if smushMode&smEqual != 0 && lch == rch {
		return lch
	}

	// Rule 2: Underscore smushing.
	if smushMode&smLowline != 0 {
		if lch == '_' && isLowlinePartner(rch) {
			return rch
		}
		if rch == '_' && isLowlinePartner(lch) {
			return lch
		}
	}

	// Rule 3: Hierarchy smushing.
	if smushMode&smHierarchy != 0 {
		lc := hierarchyClass(lch)
		rc := hierarchyClass(rch)
		if lc >= 0 && rc >= 0 && lc != rc {
			if lc > rc {
				return lch
			}
			return rch
		}
	}

	// Rule 4: Opposite pair smushing.
	if smushMode&smPair != 0 {
		if isOppositePair(lch, rch) {
			return '|'
		}
	}

	// Rule 5: Big X smushing.
	if smushMode&smBigX != 0 {
		if lch == '/' && rch == '\\' {
			return '|'
		}
		if lch == '\\' && rch == '/' {
			return 'Y'
		}
		if lch == '>' && rch == '<' {
			return 'X'
		}
	}

	return 0
}

func isLowlinePartner(r rune) bool {
	switch r {
	case '|', '/', '\\', '[', ']', '{', '}', '(', ')', '<', '>':
		return true
	default:
		return false
	}
}

func hierarchyClass(r rune) int {
	switch r {
	case '|':
		return 0
	case '/', '\\':
		return 1
	case '[', ']':
		return 2
	case '{', '}':
		return 3
	case '(', ')':
		return 4
	case '<', '>':
		return 5
	default:
		return -1
	}
}

func isOppositePair(a, b rune) bool {
	return (a == '[' && b == ']') || (a == ']' && b == '[') ||
		(a == '{' && b == '}') || (a == '}' && b == '{') ||
		(a == '(' && b == ')') || (a == ')' && b == '(')
}
