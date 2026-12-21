// Package bbs provides classic BBS inline color markup parsers (Mystic/Renegade
// pipe codes, PCBoard @X codes, Synchronet Ctrl-A codes), CP437 box-drawing
// frame primitives with optional DOS drop shadows, retro VGA color themes, and
// composers for BBS bulletins, compact hybrid header banners, and interactive
// lightbar menus.
package bbs

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
)

// ErrUnknownTheme is returned when an explicit Theme name does not match any
// built-in preset.
var ErrUnknownTheme = errors.New("bbs: unknown theme")

// Theme defines the 16-color VGA palette roles used by BBS frames, bulletins,
// banners, and interactive menus.
type Theme struct {
	Name string

	// Panel & frame colors.
	PanelBG      ansi.Color
	BorderFG     ansi.Color
	BorderAccent ansi.Color
	DividerFG    ansi.Color
	ShadowFG     ansi.Color
	ShadowBG     ansi.Color

	// Header, title, banner, and footer colors.
	TitleFG      ansi.Color
	TitleBG      ansi.Color
	SubtitleFG   ansi.Color
	BannerFG     ansi.Color
	BannerAccent ansi.Color
	FooterFG     ansi.Color
	FooterBG     ansi.Color

	// Body and metadata key-value colors.
	BodyFG     ansi.Color
	FieldKeyFG ansi.Color
	FieldValFG ansi.Color
	MutedFG    ansi.Color

	// Interactive menu and lightbar selection colors.
	KeyFG         ansi.Color
	KeyBracketFG  ansi.Color
	ItemFG        ansi.Color
	ItemDescFG    ansi.Color
	SelectedFG    ansi.Color
	SelectedBG    ansi.Color
	SelectedKeyFG ansi.Color
	PromptFG      ansi.Color
	PromptAccent  ansi.Color
}

var (
	// ThemeClassicBBS is the iconic 90s Mystic/Renegade/PCBoard palette:
	// bright cyan frames, yellow titles/hotkeys, and classic blue highlight bars.
	ThemeClassicBBS = Theme{
		Name:          "classic-bbs",
		PanelBG:       ansi.VGA(ansi.VGABlack),
		BorderFG:      ansi.VGA(ansi.VGABrightCyan),
		BorderAccent:  ansi.VGA(ansi.VGACyan),
		DividerFG:     ansi.VGA(ansi.VGABrightBlue),
		ShadowFG:      ansi.VGA(ansi.VGADarkGray),
		ShadowBG:      ansi.VGA(ansi.VGABlack),
		TitleFG:       ansi.VGA(ansi.VGAYellow),
		TitleBG:       ansi.VGA(ansi.VGABlue),
		SubtitleFG:    ansi.VGA(ansi.VGABrightCyan),
		BannerFG:      ansi.VGA(ansi.VGABrightCyan),
		BannerAccent:  ansi.VGA(ansi.VGABrightBlue),
		FooterFG:      ansi.VGA(ansi.VGAWhite),
		FooterBG:      ansi.VGA(ansi.VGABlue),
		BodyFG:        ansi.VGA(ansi.VGALightGray),
		FieldKeyFG:    ansi.VGA(ansi.VGAYellow),
		FieldValFG:    ansi.VGA(ansi.VGAWhite),
		MutedFG:       ansi.VGA(ansi.VGADarkGray),
		KeyFG:         ansi.VGA(ansi.VGAYellow),
		KeyBracketFG:  ansi.VGA(ansi.VGABrightCyan),
		ItemFG:        ansi.VGA(ansi.VGAWhite),
		ItemDescFG:    ansi.VGA(ansi.VGALightGray),
		SelectedFG:    ansi.VGA(ansi.VGAWhite),
		SelectedBG:    ansi.VGA(ansi.VGABlue),
		SelectedKeyFG: ansi.VGA(ansi.VGAYellow),
		PromptFG:      ansi.VGA(ansi.VGABrightCyan),
		PromptAccent:  ansi.VGA(ansi.VGAYellow),
	}

	// ThemeAmber emulates a vintage amber-phosphor monochrome CRT terminal.
	ThemeAmber = Theme{
		Name:          "amber",
		PanelBG:       ansi.VGA(ansi.VGABlack),
		BorderFG:      ansi.VGA(ansi.VGABrown),
		BorderAccent:  ansi.VGA(ansi.VGAYellow),
		DividerFG:     ansi.VGA(ansi.VGABrown),
		ShadowFG:      ansi.VGA(ansi.VGADarkGray),
		ShadowBG:      ansi.VGA(ansi.VGABlack),
		TitleFG:       ansi.VGA(ansi.VGABlack),
		TitleBG:       ansi.VGA(ansi.VGABrown),
		SubtitleFG:    ansi.VGA(ansi.VGAYellow),
		BannerFG:      ansi.VGA(ansi.VGAYellow),
		BannerAccent:  ansi.VGA(ansi.VGABrown),
		FooterFG:      ansi.VGA(ansi.VGAYellow),
		FooterBG:      ansi.VGA(ansi.VGABlack),
		BodyFG:        ansi.VGA(ansi.VGAYellow),
		FieldKeyFG:    ansi.VGA(ansi.VGAWhite),
		FieldValFG:    ansi.VGA(ansi.VGAYellow),
		MutedFG:       ansi.VGA(ansi.VGABrown),
		KeyFG:         ansi.VGA(ansi.VGAWhite),
		KeyBracketFG:  ansi.VGA(ansi.VGABrown),
		ItemFG:        ansi.VGA(ansi.VGAYellow),
		ItemDescFG:    ansi.VGA(ansi.VGABrown),
		SelectedFG:    ansi.VGA(ansi.VGABlack),
		SelectedBG:    ansi.VGA(ansi.VGABrown),
		SelectedKeyFG: ansi.VGA(ansi.VGAWhite),
		PromptFG:      ansi.VGA(ansi.VGAYellow),
		PromptAccent:  ansi.VGA(ansi.VGAWhite),
	}

	// ThemeGreenCRT emulates a classic IBM 5151 / P31 green-phosphor CRT.
	ThemeGreenCRT = Theme{
		Name:          "green-crt",
		PanelBG:       ansi.VGA(ansi.VGABlack),
		BorderFG:      ansi.VGA(ansi.VGAGreen),
		BorderAccent:  ansi.VGA(ansi.VGABrightGreen),
		DividerFG:     ansi.VGA(ansi.VGAGreen),
		ShadowFG:      ansi.VGA(ansi.VGADarkGray),
		ShadowBG:      ansi.VGA(ansi.VGABlack),
		TitleFG:       ansi.VGA(ansi.VGABlack),
		TitleBG:       ansi.VGA(ansi.VGAGreen),
		SubtitleFG:    ansi.VGA(ansi.VGABrightGreen),
		BannerFG:      ansi.VGA(ansi.VGABrightGreen),
		BannerAccent:  ansi.VGA(ansi.VGAGreen),
		FooterFG:      ansi.VGA(ansi.VGABrightGreen),
		FooterBG:      ansi.VGA(ansi.VGABlack),
		BodyFG:        ansi.VGA(ansi.VGABrightGreen),
		FieldKeyFG:    ansi.VGA(ansi.VGAWhite),
		FieldValFG:    ansi.VGA(ansi.VGABrightGreen),
		MutedFG:       ansi.VGA(ansi.VGAGreen),
		KeyFG:         ansi.VGA(ansi.VGAWhite),
		KeyBracketFG:  ansi.VGA(ansi.VGAGreen),
		ItemFG:        ansi.VGA(ansi.VGABrightGreen),
		ItemDescFG:    ansi.VGA(ansi.VGAGreen),
		SelectedFG:    ansi.VGA(ansi.VGABlack),
		SelectedBG:    ansi.VGA(ansi.VGAGreen),
		SelectedKeyFG: ansi.VGA(ansi.VGAWhite),
		PromptFG:      ansi.VGA(ansi.VGABrightGreen),
		PromptAccent:  ansi.VGA(ansi.VGAWhite),
	}

	// ThemeIceBlue evokes classic DOS Norton Commander / QBasic / iCE blue
	// dialog panels with bright cyan borders and inverted cyan lightbars.
	ThemeIceBlue = Theme{
		Name:          "ice-blue",
		PanelBG:       ansi.VGA(ansi.VGABlue),
		BorderFG:      ansi.VGA(ansi.VGABrightCyan),
		BorderAccent:  ansi.VGA(ansi.VGAWhite),
		DividerFG:     ansi.VGA(ansi.VGACyan),
		ShadowFG:      ansi.VGA(ansi.VGADarkGray),
		ShadowBG:      ansi.VGA(ansi.VGABlack),
		TitleFG:       ansi.VGA(ansi.VGABlack),
		TitleBG:       ansi.VGA(ansi.VGACyan),
		SubtitleFG:    ansi.VGA(ansi.VGAYellow),
		BannerFG:      ansi.VGA(ansi.VGAWhite),
		BannerAccent:  ansi.VGA(ansi.VGABrightCyan),
		FooterFG:      ansi.VGA(ansi.VGABlack),
		FooterBG:      ansi.VGA(ansi.VGACyan),
		BodyFG:        ansi.VGA(ansi.VGAWhite),
		FieldKeyFG:    ansi.VGA(ansi.VGAYellow),
		FieldValFG:    ansi.VGA(ansi.VGAWhite),
		MutedFG:       ansi.VGA(ansi.VGACyan),
		KeyFG:         ansi.VGA(ansi.VGAYellow),
		KeyBracketFG:  ansi.VGA(ansi.VGABrightCyan),
		ItemFG:        ansi.VGA(ansi.VGAWhite),
		ItemDescFG:    ansi.VGA(ansi.VGALightGray),
		SelectedFG:    ansi.VGA(ansi.VGABlack),
		SelectedBG:    ansi.VGA(ansi.VGACyan),
		SelectedKeyFG: ansi.VGA(ansi.VGAYellow),
		PromptFG:      ansi.VGA(ansi.VGAYellow),
		PromptAccent:  ansi.VGA(ansi.VGAWhite),
	}

	// ThemeCyber pairs neon bright magenta and bright cyan on pure black.
	ThemeCyber = Theme{
		Name:          "cyber",
		PanelBG:       ansi.VGA(ansi.VGABlack),
		BorderFG:      ansi.VGA(ansi.VGABrightMagenta),
		BorderAccent:  ansi.VGA(ansi.VGABrightCyan),
		DividerFG:     ansi.VGA(ansi.VGAMagenta),
		ShadowFG:      ansi.VGA(ansi.VGADarkGray),
		ShadowBG:      ansi.VGA(ansi.VGABlack),
		TitleFG:       ansi.VGA(ansi.VGABrightCyan),
		TitleBG:       ansi.VGA(ansi.VGAMagenta),
		SubtitleFG:    ansi.VGA(ansi.VGABrightMagenta),
		BannerFG:      ansi.VGA(ansi.VGABrightMagenta),
		BannerAccent:  ansi.VGA(ansi.VGABrightCyan),
		FooterFG:      ansi.VGA(ansi.VGAYellow),
		FooterBG:      ansi.VGA(ansi.VGAMagenta),
		BodyFG:        ansi.VGA(ansi.VGALightGray),
		FieldKeyFG:    ansi.VGA(ansi.VGABrightCyan),
		FieldValFG:    ansi.VGA(ansi.VGAWhite),
		MutedFG:       ansi.VGA(ansi.VGADarkGray),
		KeyFG:         ansi.VGA(ansi.VGABrightCyan),
		KeyBracketFG:  ansi.VGA(ansi.VGABrightMagenta),
		ItemFG:        ansi.VGA(ansi.VGAWhite),
		ItemDescFG:    ansi.VGA(ansi.VGALightGray),
		SelectedFG:    ansi.VGA(ansi.VGAWhite),
		SelectedBG:    ansi.VGA(ansi.VGAMagenta),
		SelectedKeyFG: ansi.VGA(ansi.VGAYellow),
		PromptFG:      ansi.VGA(ansi.VGABrightMagenta),
		PromptAccent:  ansi.VGA(ansi.VGABrightCyan),
	}
)

var canonicalThemeOrder = []string{
	"classic-bbs",
	"amber",
	"green-crt",
	"ice-blue",
	"cyber",
}

// DefaultTheme returns the default BBS theme ("classic-bbs").
func DefaultTheme() Theme {
	return ThemeClassicBBS
}

// ListThemes returns the canonical names of all built-in BBS themes.
func ListThemes() []string {
	out := make([]string, len(canonicalThemeOrder))
	copy(out, canonicalThemeOrder)
	return out
}

// LookupTheme resolves a built-in theme preset by name (case-insensitive,
// accepting common aliases such as "classic", "green", "ice", and "neon").
func LookupTheme(name string) (Theme, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "classic-bbs", "classic", "bbs", "default":
		return ThemeClassicBBS, true
	case "amber", "amber-crt":
		return ThemeAmber, true
	case "green-crt", "green", "crt", "phosphor":
		return ThemeGreenCRT, true
	case "ice-blue", "ice", "blue", "norton":
		return ThemeIceBlue, true
	case "cyber", "cyberpunk", "neon", "synthwave":
		return ThemeCyber, true
	default:
		return Theme{}, false
	}
}

// ResolveTheme returns the named built-in theme, or DefaultTheme() if name is
// empty or unrecognized.
func ResolveTheme(name string) Theme {
	if t, ok := LookupTheme(name); ok {
		return t
	}
	return DefaultTheme()
}

// ThemeNamed returns the named built-in theme or an error if unknown.
// An empty name returns DefaultTheme().
func ThemeNamed(name string) (Theme, error) {
	if strings.TrimSpace(name) == "" {
		return DefaultTheme(), nil
	}
	t, ok := LookupTheme(name)
	if !ok {
		return Theme{}, fmt.Errorf("%w %q (available: %s)", ErrUnknownTheme, name, strings.Join(canonicalThemeOrder, ", "))
	}
	return t, nil
}

// normalizeTheme resolves a Theme passed in an options struct:
//   - Completely zero Theme -> DefaultTheme().
//   - Name set with all color fields zero -> LookupTheme(t.Name) (errors if unknown).
//   - Any color field set -> returns t as-is (custom theme), filling only
//     critical unset accent colors if completely blank.
func normalizeTheme(t Theme) (Theme, error) {
	zeroColors := t.colorsAreZero()
	if zeroColors {
		if strings.TrimSpace(t.Name) == "" {
			return DefaultTheme(), nil
		}
		return ThemeNamed(t.Name)
	}
	return t, nil
}

func (t Theme) colorsAreZero() bool {
	var z ansi.Color
	return t.PanelBG == z &&
		t.BorderFG == z &&
		t.BorderAccent == z &&
		t.DividerFG == z &&
		t.ShadowFG == z &&
		t.ShadowBG == z &&
		t.TitleFG == z &&
		t.TitleBG == z &&
		t.SubtitleFG == z &&
		t.BannerFG == z &&
		t.BannerAccent == z &&
		t.FooterFG == z &&
		t.FooterBG == z &&
		t.BodyFG == z &&
		t.FieldKeyFG == z &&
		t.FieldValFG == z &&
		t.MutedFG == z &&
		t.KeyFG == z &&
		t.KeyBracketFG == z &&
		t.ItemFG == z &&
		t.ItemDescFG == z &&
		t.SelectedFG == z &&
		t.SelectedBG == z &&
		t.SelectedKeyFG == z &&
		t.PromptFG == z &&
		t.PromptAccent == z
}
