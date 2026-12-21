package ansi

import (
	"fmt"

	"github.com/jstillwa/ansi_engine/pkg/cp437"
	"github.com/jstillwa/ansi_engine/pkg/sauce"
)

// Cell represents a single character cell on an ANSI/ASCII canvas.
// FG and BG hold the resolved visual colors (with bold, iCE bright background,
// reverse video, and conceal already applied). Blink is true only when the
// cell actually blinks (i.e. SGR blink was set while iCE colors were disabled).
type Cell struct {
	Glyph     byte  // CP437 or Latin-1 glyph code for bitmap font rendering
	Rune      rune  // Exact Unicode rune for text rendering
	FG        Color // Resolved foreground color
	BG        Color // Resolved background color
	Bold      bool
	Blink     bool
	Reverse   bool
	Underline bool
}

// DefaultCell returns an untouched blank cell (light gray #AAAAAA on black #000000).
func DefaultCell() Cell {
	return Cell{
		Glyph: ' ',
		Rune:  ' ',
		FG:    VGA(VGALightGray),
		BG:    VGA(VGABlack),
	}
}

// IsBlank reports whether the cell carries no visible foreground glyph.
func (c Cell) IsBlank() bool {
	return (c.Glyph == 0x00 || c.Glyph == 0x20 || c.Glyph == 0xFF) &&
		(c.Rune == 0 || c.Rune == ' ' || c.Rune == '\u00A0')
}

// Rect represents a half-open cell rectangle [MinX, MaxX) x [MinY, MaxY).
type Rect struct {
	MinX, MinY int
	MaxX, MaxY int
}

// Empty reports whether the rectangle contains no cells.
func (r Rect) Empty() bool {
	return r.MinX >= r.MaxX || r.MinY >= r.MaxY
}

// Width returns the horizontal cell span of the rectangle (0 if empty).
func (r Rect) Width() int {
	if r.Empty() {
		return 0
	}
	return r.MaxX - r.MinX
}

// Height returns the vertical cell span of the rectangle (0 if empty).
func (r Rect) Height() int {
	if r.Empty() {
		return 0
	}
	return r.MaxY - r.MinY
}

// Union returns the smallest Rect enclosing both r and other.
func (r Rect) Union(other Rect) Rect {
	if r.Empty() {
		return other
	}
	if other.Empty() {
		return r
	}
	if other.MinX < r.MinX {
		r.MinX = other.MinX
	}
	if other.MinY < r.MinY {
		r.MinY = other.MinY
	}
	if other.MaxX > r.MaxX {
		r.MaxX = other.MaxX
	}
	if other.MaxY > r.MaxY {
		r.MaxY = other.MaxY
	}
	return r
}

// AddPoint returns the smallest Rect enclosing r and cell coordinate (x, y).
func (r Rect) AddPoint(x, y int) Rect {
	return r.Union(Rect{MinX: x, MinY: y, MaxX: x + 1, MaxY: y + 1})
}

// Canvas holds a parsed or composed 2D character grid and its rendering metadata.
// Cells are stored flat in row-major order: Cells[y*Width + x].
type Canvas struct {
	Width     int
	Height    int
	Cells     []Cell
	Sauce     *sauce.Record
	Encoding  cp437.Encoding
	ICEColors bool
	NinePixel bool
	Aspect    string // "none", "legacy", "square"
	FontName  string
	Format    string // "ans", "ice", "ascii", "asc", "nfo", "diz", "txt"
}

// NewCanvas allocates a width x height Canvas filled with DefaultCell().
// If width <= 0, width defaults to 80. If height < 0, height is clamped to 0.
func NewCanvas(width, height int) *Canvas {
	if width <= 0 {
		width = 80
	}
	if height < 0 {
		height = 0
	}
	c := &Canvas{
		Width:    width,
		Height:   height,
		Encoding: cp437.CP437,
		Aspect:   "none",
		Format:   "ans",
	}
	if height > 0 {
		c.Cells = make([]Cell, width*height)
		def := DefaultCell()
		for i := range c.Cells {
			c.Cells[i] = def
		}
	}
	return c
}

// At returns the Cell at (x, y), or DefaultCell() if out of bounds.
func (c *Canvas) At(x, y int) Cell {
	if c == nil || x < 0 || x >= c.Width || y < 0 || y >= c.Height {
		return DefaultCell()
	}
	return c.Cells[y*c.Width+x]
}

// Set writes cell at (x, y). If y >= c.Height, the canvas grows dynamically
// with blank rows up to y+1. Out-of-bounds x or negative y are ignored.
func (c *Canvas) Set(x, y int, cell Cell) {
	if c == nil || x < 0 || x >= c.Width || y < 0 {
		return
	}
	if y >= c.Height {
		c.EnsureHeight(y + 1)
	}
	c.Cells[y*c.Width+x] = cell
}

// Row returns the slice of cells for row y, or nil if y is out of bounds.
func (c *Canvas) Row(y int) []Cell {
	if c == nil || y < 0 || y >= c.Height {
		return nil
	}
	start := y * c.Width
	return c.Cells[start : start+c.Width]
}

// EnsureHeight expands the canvas to at least h rows, initializing newly added
// rows with DefaultCell().
func (c *Canvas) EnsureHeight(h int) {
	if c == nil || h <= c.Height {
		return
	}
	needed := h * c.Width
	oldLen := len(c.Cells)
	if cap(c.Cells) >= needed {
		c.Cells = c.Cells[:needed]
	} else {
		newCap := cap(c.Cells) * 2
		if newCap < needed {
			newCap = needed
		}
		grown := make([]Cell, needed, newCap)
		copy(grown, c.Cells)
		c.Cells = grown
	}
	def := DefaultCell()
	for i := oldLen; i < needed; i++ {
		c.Cells[i] = def
	}
	c.Height = h
}

// Clone returns a deep copy of the Canvas (including a copy of Cells and Sauce).
func (c *Canvas) Clone() *Canvas {
	if c == nil {
		return nil
	}
	cp := *c
	if len(c.Cells) > 0 {
		cp.Cells = make([]Cell, len(c.Cells))
		copy(cp.Cells, c.Cells)
	}
	if c.Sauce != nil {
		sc := *c.Sauce
		if len(c.Sauce.Comments) > 0 {
			sc.Comments = append([]string(nil), c.Sauce.Comments...)
		}
		cp.Sauce = &sc
	}
	return &cp
}

// HasBlinkingCells reports whether at least one cell on the canvas will
// visibly blink (Blink == true, non-blank glyph, and FG != BG).
func (c *Canvas) HasBlinkingCells() bool {
	if c == nil {
		return false
	}
	for i := range c.Cells {
		cell := c.Cells[i]
		if cell.Blink && !cell.IsBlank() && !cell.FG.EqualRGB(cell.BG) {
			return true
		}
	}
	return false
}

// HasTrueColor reports whether any cell uses a 24-bit RGB Color.
func (c *Canvas) HasTrueColor() bool {
	if c == nil {
		return false
	}
	for i := range c.Cells {
		cell := c.Cells[i]
		if cell.FG.Kind == ColorRGB || cell.BG.Kind == ColorRGB {
			return true
		}
	}
	return false
}

// Has256Color reports whether any cell uses an xterm 256-color Color.
func (c *Canvas) Has256Color() bool {
	if c == nil {
		return false
	}
	for i := range c.Cells {
		cell := c.Cells[i]
		if cell.FG.Kind == ColorIndexed256 || cell.BG.Kind == ColorIndexed256 {
			return true
		}
	}
	return false
}

// UsedPalette returns the deduplicated list of RGB triples visibly used on the
// canvas in deterministic order (background color of every cell, plus
// foreground color of non-blank or underlined cells).
func (c *Canvas) UsedPalette() [][3]uint8 {
	if c == nil || len(c.Cells) == 0 {
		return nil
	}
	seen := make(map[[3]uint8]struct{}, 16)
	var out [][3]uint8
	add := func(rgb [3]uint8) {
		if _, ok := seen[rgb]; !ok {
			seen[rgb] = struct{}{}
			out = append(out, rgb)
		}
	}
	for i := range c.Cells {
		cell := c.Cells[i]
		add(cell.BG.RGBArray())
		if !cell.IsBlank() || cell.Underline {
			add(cell.FG.RGBArray())
		}
	}
	return out
}

// DominantColorHex returns the most prominent visual color on the canvas as
// uppercase "#RRGGBB" (ideal for Slack/Mattermost attachment accent borders).
// Chromatic colors (non-grayscale) are preferred over grays/white/black; if the
// canvas is monochrome, the most frequent non-black color is returned, or
// "#000000" if the canvas is empty or solid black.
func (c *Canvas) DominantColorHex() string {
	if c == nil || len(c.Cells) == 0 {
		return "#000000"
	}
	counts := make(map[[3]uint8]int, 16)
	black := [3]uint8{0, 0, 0}

	for i := range c.Cells {
		cell := c.Cells[i]
		if !cell.IsBlank() {
			fg := cell.FG.RGBArray()
			if fg != black {
				counts[fg]++
			}
		}
		bg := cell.BG.RGBArray()
		if bg != black {
			counts[bg]++
		}
	}

	if len(counts) == 0 {
		return "#000000"
	}

	var bestChromatic, bestMono [3]uint8
	bestChromaticCount, bestMonoCount := 0, 0

	better := func(rgb [3]uint8, count int, curRGB [3]uint8, curCount int) bool {
		if count != curCount {
			return count > curCount
		}
		// Deterministic tie-break: higher luminance, then higher RGB value.
		lum := int(rgb[0]) + int(rgb[1]) + int(rgb[2])
		curLum := int(curRGB[0]) + int(curRGB[1]) + int(curRGB[2])
		if lum != curLum {
			return lum > curLum
		}
		return (uint32(rgb[0])<<16 | uint32(rgb[1])<<8 | uint32(rgb[2])) >
			(uint32(curRGB[0])<<16 | uint32(curRGB[1])<<8 | uint32(curRGB[2]))
	}

	for rgb, count := range counts {
		isChromatic := !(rgb[0] == rgb[1] && rgb[1] == rgb[2])
		if isChromatic {
			if better(rgb, count, bestChromatic, bestChromaticCount) {
				bestChromatic = rgb
				bestChromaticCount = count
			}
		} else {
			if better(rgb, count, bestMono, bestMonoCount) {
				bestMono = rgb
				bestMonoCount = count
			}
		}
	}

	winner := bestMono
	if bestChromaticCount > 0 {
		winner = bestChromatic
	}
	return fmt.Sprintf("#%02X%02X%02X", winner[0], winner[1], winner[2])
}
