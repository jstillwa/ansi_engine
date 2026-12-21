package bbs

import (
	"errors"
	"strings"
	"testing"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/figlet"
	"github.com/jstillwa/ansi_engine/pkg/sauce"
)

func sampleMenuItems() []MenuItem {
	return []MenuItem{
		{Key: "M", Label: "Message Bases", Description: "Public & EchoMail boards", ActionID: "nav_msg", Value: "messages"},
		{Key: "F", Label: "File Areas", Description: "ANSI packs & shareware", ActionID: "nav_files", Value: "files"},
		{Key: "D", Label: "Door Games", Description: "LORD, TradeWars 2002", ActionID: "nav_doors", Value: "doors"},
		{Key: "W", Label: "Who's Online", Description: "Active node list", ActionID: "nav_who", Value: "who"},
		{Key: "?", Label: "Help & Commands", Description: "SysOp guide", ActionID: "nav_help", Value: "help"},
		{Key: "G", Label: "Goodbye", Description: "Logoff system", ActionID: "nav_bye", Value: "bye"},
	}
}

func TestComposeMenuSingleColumnWithLightbar(t *testing.T) {
	items := sampleMenuItems()
	prompt := DefaultPrompt(items)
	if prompt != "COMMAND [M,F,D,W,?,G]: _" {
		t.Fatalf("DefaultPrompt = %q, want %q", prompt, "COMMAND [M,F,D,W,?,G]: _")
	}

	c, err := ComposeMenu(MenuSpec{
		Title:         "MAIN MENU",
		Subtitle:      "SysOp: |14DarkStar|11  Node #1  28800 BPS",
		Banner:        "NIGHT",
		BannerFont:    "small",
		Items:         items,
		SelectedIndex: 2, // Door Games
		Columns:       1,
		Width:         72,
		Frame:         FrameDouble,
		Shadow:        true,
		Theme:         ThemeClassicBBS,
		Prompt:        prompt,
		Footer:        "28800 BPS | CP437 | ANSI-BBS",
		Author:        "DarkStar",
		Group:         "Nightfall",
		Date:          "19960704",
	})
	if err != nil {
		t.Fatalf("ComposeMenu failed: %v", err)
	}

	// Verify compact CRT menu geometry (60-80 cols x 14-24 rows).
	if c.Width != 72 {
		t.Errorf("width = %d, want 72", c.Width)
	}
	if c.Height < 14 || c.Height > 24 {
		t.Errorf("height = %d, expected compact 14..24 rows:\n%s", c.Height, canvasText(c))
	}

	// Verify SAUCE metadata.
	if c.Sauce == nil || c.Sauce.Title != "MAIN MENU" || c.Sauce.Author != "DarkStar" ||
		c.Sauce.DataType != sauce.DataTypeCharacter || c.Sauce.FileType != sauce.FileTypeANSi ||
		c.Sauce.Width() != c.Width || c.Sauce.Height() != c.Height {
		t.Errorf("unexpected menu SAUCE: %+v", c.Sauce)
	}

	// Locate the selected row ("Door Games") and verify resolved VGA lightbar colors
	// and Cell.Reverse metadata (per canonical Cell contract).
	selectedRow := -1
	unselectedRow := -1
	for y := 0; y < c.Height; y++ {
		r := canvasRowString(c, y)
		if strings.Contains(r, "[D] Door Games") {
			selectedRow = y
		}
		if strings.Contains(r, "[M] Message Bases") {
			unselectedRow = y
		}
	}
	if selectedRow < 0 || unselectedRow < 0 {
		t.Fatalf("failed to find expected menu rows:\n%s", canvasText(c))
	}

	selStr := canvasRowString(c, selectedRow)
	if !strings.Contains(selStr, "► [D] Door Games") {
		t.Errorf("selected row should have '►' pointer: %q", selStr)
	}
	// Check lightbar highlight cells across the item slot (x=3..66 for panelW=70, pad=2).
	ptrCol := strings.Index(selStr, "►")
	// Convert byte index to rune col.
	ptrRuneCol := len([]rune(selStr[:ptrCol]))
	ptrCell := c.At(ptrRuneCol, selectedRow)
	if ptrCell.Glyph != 0x10 || ptrCell.BG != ThemeClassicBBS.SelectedBG || ptrCell.FG != ThemeClassicBBS.SelectedKeyFG || !ptrCell.Reverse {
		t.Errorf("selected pointer cell unexpected: %+v", ptrCell)
	}

	// Check 'D' hotkey cell inside lightbar.
	dCol := ptrRuneCol + 3
	dCell := c.At(dCol, selectedRow)
	if dCell.Rune != 'D' || dCell.BG != ThemeClassicBBS.SelectedBG || dCell.FG != ThemeClassicBBS.SelectedKeyFG || !dCell.Reverse {
		t.Errorf("selected hotkey cell unexpected: %+v", dCell)
	}

	// Check unselected row does NOT have Reverse or SelectedBG, and hotkey 'M' uses Theme.KeyFG.
	unselStr := canvasRowString(c, unselectedRow)
	mIdx := strings.Index(unselStr, "[M]")
	mRuneCol := len([]rune(unselStr[:mIdx])) + 1
	mCell := c.At(mRuneCol, unselectedRow)
	if mCell.Rune != 'M' || mCell.FG != ThemeClassicBBS.KeyFG || mCell.BG != ThemeClassicBBS.PanelBG || mCell.Reverse {
		t.Errorf("unselected hotkey cell unexpected: %+v", mCell)
	}

	// Verify prompt row styling: trailing '_' uses PromptAccent.
	promptFound := false
	for y := 0; y < c.Height; y++ {
		r := canvasRowString(c, y)
		if idx := strings.Index(r, "COMMAND [M,F,D,W,?,G]: _"); idx >= 0 {
			promptFound = true
			cursorCol := len([]rune(r[:idx])) + len("COMMAND [M,F,D,W,?,G]: ")
			if cell := c.At(cursorCol, y); cell.Rune != '_' || cell.FG != ThemeClassicBBS.PromptAccent {
				t.Errorf("prompt cursor cell unexpected: %+v", cell)
			}
		}
	}
	if !promptFound {
		t.Errorf("prompt missing from menu:\n%s", canvasText(c))
	}
}

func TestComposeMenuTwoColumnAndNoSelection(t *testing.T) {
	items := sampleMenuItems()

	// 2-column layout with SelectedIndex: 1 (right column on row 0).
	c, err := ComposeMenu(MenuSpec{
		Title:         "MAIN MENU",
		Items:         items,
		SelectedIndex: 1, // [F] File Areas (right column!)
		Columns:       2,
		Width:         68,
		Frame:         FrameMixedH,
		Shadow:        true,
		Theme:         ThemeIceBlue,
		Prompt:        DefaultPrompt(items),
		Footer:        "NODE 1 | ONLINE",
	})
	if err != nil {
		t.Fatalf("ComposeMenu 2-col failed: %v", err)
	}

	if c.Width != 68 {
		t.Errorf("width = %d, want 68", c.Width)
	}

	// Verify [M] and [F] share the same row in 2-column mode, and ONLY the right
	// column slot ([F]) is highlighted while [M] stays on PanelBG.
	pairRow := -1
	for y := 0; y < c.Height; y++ {
		r := canvasRowString(c, y)
		if strings.Contains(r, "[M] Message Bases") && strings.Contains(r, "► [F] File Areas") {
			pairRow = y
			break
		}
	}
	if pairRow < 0 {
		t.Fatalf("expected [M] and ► [F] on same row in 2-column layout:\n%s", canvasText(c))
	}

	rowStr := canvasRowString(c, pairRow)
	mRuneCol := len([]rune(rowStr[:strings.Index(rowStr, "[M]")]))
	fRuneCol := len([]rune(rowStr[:strings.Index(rowStr, "[F]")]))
	if c.At(mRuneCol, pairRow).BG != ThemeIceBlue.PanelBG || c.At(mRuneCol, pairRow).Reverse {
		t.Errorf("left unselected column should stay PanelBG/non-Reverse: %+v", c.At(mRuneCol, pairRow))
	}
	if c.At(fRuneCol, pairRow).BG != ThemeIceBlue.SelectedBG || !c.At(fRuneCol, pairRow).Reverse {
		t.Errorf("right selected column should use SelectedBG/Reverse: %+v", c.At(fRuneCol, pairRow))
	}

	// SelectedIndex: -1 renders NO lightbar / Reverse cells anywhere.
	noneSel, err := ComposeMenu(MenuSpec{
		Title:         "MAIN MENU",
		Items:         items,
		SelectedIndex: -1,
		Columns:       2,
		Theme:         ThemeCyber,
	})
	if err != nil {
		t.Fatalf("ComposeMenu SelectedIndex=-1 failed: %v", err)
	}
	for i := range noneSel.Cells {
		if noneSel.Cells[i].Reverse {
			t.Fatalf("expected zero Reverse cells when SelectedIndex=-1, found cell %+v", noneSel.Cells[i])
		}
	}
	if strings.Contains(canvasText(noneSel), "►") {
		t.Errorf("expected no '►' selection pointer when SelectedIndex=-1")
	}

	// Verify EncodeANSI -> ansi.Parse round-trip on 2-column menu.
	raw := ansi.EncodeANSI(c)
	reparsed, err := ansi.Parse(raw, ansi.Options{})
	if err != nil {
		t.Fatalf("menu ANSI round-trip parse failed: %v", err)
	}
	if reparsed.Width != c.Width || reparsed.Height != c.Height {
		t.Errorf("reparsed menu dims %dx%d != %dx%d", reparsed.Width, reparsed.Height, c.Width, c.Height)
	}
}

func TestComposeMenuEdgeCasesAndErrors(t *testing.T) {
	// Empty items, no prompt, no banner, custom markup prompt, FrameNone.
	empty, err := ComposeMenu(MenuSpec{
		Title:         "EMPTY",
		SelectedIndex: -1,
		Frame:         FrameNone,
		Prompt:        "|14SELECT |11> |15_",
		Footer:        "FOOTER",
	})
	if err != nil {
		t.Fatalf("empty menu failed: %v", err)
	}
	if empty.Width != DefaultMenuWidth {
		t.Errorf("default menu width = %d, want %d", empty.Width, DefaultMenuWidth)
	}
	if DefaultPrompt(nil) != "COMMAND: _" {
		t.Errorf("DefaultPrompt(nil) = %q, want %q", DefaultPrompt(nil), "COMMAND: _")
	}

	// Narrow 2-column request degrades cleanly to 1-column with multi-char and empty keys.
	narrow, err := ComposeMenu(MenuSpec{
		Title: "NARROW",
		Items: []MenuItem{
			{Key: "F1", Label: "Very Long Menu Option Label", Description: "Long description text"},
			{Key: "", Label: "Keyless Option"},
		},
		SelectedIndex: 0,
		Columns:       2,
		Width:         28,
		Theme:         ThemeAmber,
	})
	if err != nil {
		t.Fatalf("narrow menu failed: %v", err)
	}
	if narrow.Width != 28 {
		t.Errorf("narrow menu width = %d, want 28", narrow.Width)
	}
	if !strings.Contains(canvasText(narrow), "► [F1]") {
		t.Errorf("expected selected multi-char hotkey in narrow menu:\n%s", canvasText(narrow))
	}

	// Error validations.
	if _, err := ComposeMenu(MenuSpec{Width: -5}); !errors.Is(err, ErrInvalidWidth) {
		t.Errorf("expected ErrInvalidWidth, got %v", err)
	}
	if _, err := ComposeMenu(MenuSpec{Frame: "nope"}); !errors.Is(err, ErrUnknownFrameStyle) {
		t.Errorf("expected ErrUnknownFrameStyle, got %v", err)
	}
	if _, err := ComposeMenu(MenuSpec{Theme: Theme{Name: "nope"}}); !errors.Is(err, ErrUnknownTheme) {
		t.Errorf("expected ErrUnknownTheme, got %v", err)
	}
	if _, err := ComposeMenu(MenuSpec{Banner: "BBS", BannerFont: "missing"}); !errors.Is(err, figlet.ErrUnknownFont) {
		t.Errorf("expected figlet.ErrUnknownFont, got %v", err)
	}
}
