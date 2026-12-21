package mattermost

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/sauce"
)

func boolPtr(v bool) *bool { return &v }

func makeTestCanvasWithSAUCE() *ansi.Canvas {
	c := ansi.NewCanvas(80, 25)
	c.ICEColors = true
	c.NinePixel = true
	c.FontName = "IBM VGA"
	c.Sauce = &sauce.Record{
		Version:  sauce.Version00,
		Title:    "CYBERNET BBS :: 1994",
		Author:   "Rad Man",
		Group:    "ACiD Productions",
		Date:     "19940512",
		DataType: sauce.DataTypeCharacter,
		FileType: sauce.FileTypeANSi,
		TInfo1:   80,
		TInfo2:   25,
		TFlags:   sauce.NewANSiFlags(true, sauce.LetterSpacing9px, sauce.AspectRatioLegacy),
		TInfoS:   "IBM VGA",
	}
	// Draw bright cyan header cells so DominantColorHex is deterministically #55FFFF.
	msg := "╔══ CYBERNET BBS ══╗"
	for i, r := range []rune(msg) {
		c.Set(i, 0, ansi.Cell{
			Glyph: byte(r & 0xFF),
			Rune:  r,
			FG:    ansi.VGA(ansi.VGABrightCyan),
			BG:    ansi.VGA(ansi.VGABlack),
		})
	}
	return c
}

func TestConstants(t *testing.T) {
	if MaxPostRunes != 16383 {
		t.Fatalf("MaxPostRunes = %d, want 16383", MaxPostRunes)
	}
	if MaxImageResolution != 33_177_600 {
		t.Fatalf("MaxImageResolution = %d, want 33177600", MaxImageResolution)
	}
	if MaxUntouchedWidth != 1920 {
		t.Fatalf("MaxUntouchedWidth = %d, want 1920", MaxUntouchedWidth)
	}
	if CodeFenceTag != "ascii" {
		t.Fatalf("CodeFenceTag = %q, want %q", CodeFenceTag, "ascii")
	}
	if LatexFenceTag != "latex" {
		t.Fatalf("LatexFenceTag = %q, want %q", LatexFenceTag, "latex")
	}
}

func TestStripANSI(t *testing.T) {
	input := "\x1b[0;1;36m╔══\x1b[38;2;255;85;85mBBS\x1b[0m══╗\x1b]0;Window Title\x07\x1b]8;;https://example.com\x1b\\OK\x1b7\x1b"
	got := StripANSI(input)
	want := "╔══BBS══╗OK"
	if got != want {
		t.Fatalf("StripANSI() = %q, want %q", got, want)
	}
}

func TestBuildTextPosts_BasicAndFenceInvariants(t *testing.T) {
	art := "╔══════════╗\r\n║ HELLO!   ║\r\n╚══════════╝\r\n"
	posts, warnings, err := BuildTextPosts(nil, art, PostOptions{
		ChannelID:        "chan1",
		RootID:           "root1",
		OverrideUsername: "SYSOP",
	})
	if err != nil {
		t.Fatalf("BuildTextPosts error: %v", err)
	}
	if len(posts) != 1 {
		t.Fatalf("got %d posts, want 1", len(posts))
	}
	p := posts[0]
	if p.ChannelID != "chan1" || p.RootID != "root1" {
		t.Fatalf("unexpected channel/root: %+v", p)
	}
	if p.Props == nil || p.Props.OverrideUsername != "SYSOP" {
		t.Fatalf("expected OverrideUsername SYSOP, got %+v", p.Props)
	}

	// Verify exact ```ascii fence (NEVER bare ``` or ```text).
	if !strings.HasPrefix(p.Message, "```ascii\n") {
		t.Fatalf("post must open with ```ascii\\n, got %q", p.Message)
	}
	if !strings.HasSuffix(p.Message, "\n```") {
		t.Fatalf("post must close with \\n```, got %q", p.Message)
	}
	if strings.HasPrefix(p.Message, "```\n") || strings.HasPrefix(p.Message, "```text") {
		t.Fatalf("forbidden bare or text fence: %q", p.Message)
	}
	if strings.Contains(p.Message, "\r") {
		t.Fatalf("CRLF was not normalized")
	}

	// CP437 box chars should trigger line-height advisory.
	foundLineHeight := false
	for _, w := range warnings {
		if strings.Contains(w, "line-height") {
			foundLineHeight = true
		}
	}
	if !foundLineHeight {
		t.Fatalf("expected line-height advisory for CP437 box chars, got %v", warnings)
	}
}

func TestBuildTextPosts_FromCanvasAndANSIStripping(t *testing.T) {
	c := makeTestCanvasWithSAUCE()
	posts, _, err := BuildTextPosts(c, "", PostOptions{ChannelID: "ch"})
	if err != nil {
		t.Fatalf("BuildTextPosts(canvas) error: %v", err)
	}
	if len(posts) != 1 || !strings.Contains(posts[0].Message, "CYBERNET BBS") {
		t.Fatalf("expected canvas unicode text, got %+v", posts)
	}

	// Raw ANSI in text and companion message must be stripped with warnings.
	posts, warnings, err := BuildTextPosts(nil, "\x1b[1;31mALERT\x1b[0m", PostOptions{
		Message: "\x1b[32mHeader\x1b[0m",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(posts[0].Message, "\x1b") {
		t.Fatalf("raw ESC leaked into post: %q", posts[0].Message)
	}
	if !strings.HasPrefix(posts[0].Message, "Header\n\n```ascii\nALERT\n```") {
		t.Fatalf("unexpected formatted message: %q", posts[0].Message)
	}
	if len(warnings) < 2 {
		t.Fatalf("expected warnings for stripped ANSI, got %v", warnings)
	}

	// Empty text + nil canvas must error.
	if _, _, err := BuildTextPosts(nil, "", PostOptions{}); !errors.Is(err, ErrEmptyContent) {
		t.Fatalf("expected ErrEmptyContent, got %v", err)
	}
}

func TestBuildTextPosts_EscapeEmbeddedTripleBackticks(t *testing.T) {
	input := "single ` double `` triple ``` quad ```` five ````` six `````` end"
	posts, warnings, err := BuildTextPosts(nil, input, PostOptions{ChannelID: "ch"})
	if err != nil {
		t.Fatalf("BuildTextPosts error: %v", err)
	}
	msg := posts[0].Message
	inner := strings.TrimPrefix(msg, "```ascii\n")
	inner = strings.TrimSuffix(inner, "\n```")
	if strings.Contains(inner, "```") {
		t.Fatalf("embedded triple backticks were not escaped: %q", inner)
	}
	if !strings.Contains(inner, "single ` double ``") {
		t.Fatalf("single/double backticks should remain untouched: %q", inner)
	}
	foundWarn := false
	for _, w := range warnings {
		if strings.Contains(w, "triple backticks") {
			foundWarn = true
		}
	}
	if !foundWarn {
		t.Fatalf("expected warning about escaped triple backticks, got %v", warnings)
	}
}

func TestBuildTextPosts_RuneCountAndMultiPostSplit(t *testing.T) {
	// 1) 10,000 CP437 runes = 30,000 UTF-8 bytes -> must fit in 1 post!
	line80 := strings.Repeat("█", 80) // 80 runes, 240 bytes
	lines120 := make([]string, 120)
	for i := range lines120 {
		lines120[i] = line80
	}
	art10k := strings.Join(lines120, "\n") // 120*80 + 119 = 9,719 runes (29,000+ bytes)
	posts, warnings, err := BuildTextPosts(nil, art10k, PostOptions{ChannelID: "ch"})
	if err != nil {
		t.Fatalf("BuildTextPosts(10k runes) error: %v", err)
	}
	if len(posts) != 1 {
		t.Fatalf("expected 1 post for 9,719 runes (even though >29KB UTF-8), got %d", len(posts))
	}
	if gotRunes := utf8.RuneCountInString(posts[0].Message); gotRunes > MaxPostRunes {
		t.Fatalf("post rune count %d > %d", gotRunes, MaxPostRunes)
	}
	// Verify >30 lines web collapse & >4 lines mobile clip advisories.
	hasCollapse, hasMobile := false, false
	for _, w := range warnings {
		if strings.Contains(w, "600px") || strings.Contains(w, "Show more") {
			hasCollapse = true
		}
		if strings.Contains(w, "Mobile") && strings.Contains(w, "4 lines") {
			hasMobile = true
		}
	}
	if !hasCollapse || !hasMobile {
		t.Fatalf("expected web collapse and mobile clip advisories, got %v", warnings)
	}

	// 2) 300 lines x 80 CP437 runes = ~24,299 runes -> must split cleanly across 2 posts!
	lines300 := make([]string, 300)
	for i := range lines300 {
		lines300[i] = line80
	}
	art24k := strings.Join(lines300, "\n")
	posts, warnings, err = BuildTextPosts(nil, art24k, PostOptions{
		ChannelID: "ch",
		Message:   "BBS ART DROP",
	})
	if err != nil {
		t.Fatalf("BuildTextPosts(24k runes) error: %v", err)
	}
	if len(posts) != 2 {
		t.Fatalf("expected 2 posts for ~24.3k runes, got %d", len(posts))
	}
	var reconstructed []string
	for i, p := range posts {
		rc := utf8.RuneCountInString(p.Message)
		if rc > MaxPostRunes {
			t.Fatalf("post %d rune count %d > %d", i, rc, MaxPostRunes)
		}
		body := p.Message
		if i == 0 {
			if !strings.HasPrefix(body, "BBS ART DROP\n\n```ascii\n") {
				t.Fatalf("post 0 missing header + ascii fence: %q", body[:40])
			}
			body = strings.TrimPrefix(body, "BBS ART DROP\n\n```ascii\n")
		} else {
			if !strings.HasPrefix(body, "```ascii\n") {
				t.Fatalf("post %d missing ascii fence", i)
			}
			body = strings.TrimPrefix(body, "```ascii\n")
		}
		if !strings.HasSuffix(body, "\n```") {
			t.Fatalf("post %d missing closing fence", i)
		}
		body = strings.TrimSuffix(body, "\n```")
		reconstructed = append(reconstructed, body)
	}
	if strings.Join(reconstructed, "\n") != art24k {
		t.Fatalf("reconstructed split art did not match original")
	}

	// 3) Single pathological 20,000-rune line without newlines.
	hugeLine := strings.Repeat("═", 20000)
	posts, _, err = BuildTextPosts(nil, hugeLine, PostOptions{ChannelID: "ch"})
	if err != nil {
		t.Fatalf("BuildTextPosts(hugeLine) error: %v", err)
	}
	if len(posts) != 2 {
		t.Fatalf("expected 2 posts for 20,000-rune single line, got %d", len(posts))
	}
	var joined string
	for i, p := range posts {
		if !utf8.ValidString(p.Message) {
			t.Fatalf("post %d produced invalid UTF-8", i)
		}
		if rc := utf8.RuneCountInString(p.Message); rc > MaxPostRunes {
			t.Fatalf("post %d exceeded MaxPostRunes: %d", i, rc)
		}
		inner := strings.TrimSuffix(strings.TrimPrefix(p.Message, "```ascii\n"), "\n```")
		joined += inner
	}
	if joined != hugeLine {
		t.Fatalf("huge single line reconstruction mismatch: len %d vs %d", len(joined), len(hugeLine))
	}

	// 4) Companion message leaving zero room must return ErrPostTooLong.
	_, _, err = BuildTextPosts(nil, "hi", PostOptions{
		Message: strings.Repeat("a", MaxPostRunes),
	})
	if !errors.Is(err, ErrPostTooLong) {
		t.Fatalf("expected ErrPostTooLong, got %v", err)
	}
}

func TestBuildCardPost(t *testing.T) {
	c := makeTestCanvasWithSAUCE()
	post, warnings, err := BuildCardPost(c, "╔═══╗\n║BBS║\n╚═══╝", PostOptions{
		ChannelID: "chan-bbs",
		Footer:    "ANSI Engine • CP437",
	})
	if err != nil {
		t.Fatalf("BuildCardPost error: %v", err)
	}
	if post.Props == nil || len(post.Props.Attachments) != 1 {
		t.Fatalf("expected 1 attachment, got %+v", post.Props)
	}
	att := post.Props.Attachments[0]
	if att.Color != c.DominantColorHex() || att.Color != "#55FFFF" {
		t.Fatalf("att.Color = %q, want %q", att.Color, c.DominantColorHex())
	}
	if att.Title != "CYBERNET BBS :: 1994" {
		t.Fatalf("att.Title = %q, want SAUCE title", att.Title)
	}
	if att.Footer != "ANSI Engine • CP437" {
		t.Fatalf("att.Footer = %q", att.Footer)
	}
	if !strings.HasPrefix(att.Text, "```ascii\n") || !strings.HasSuffix(att.Text, "\n```") {
		t.Fatalf("att.Text must be ```ascii fenced: %q", att.Text)
	}

	wantFields := map[string]string{
		"Author":     "Rad Man",
		"Group":      "ACiD Productions",
		"Font":       "IBM VGA",
		"Date":       "1994-05-12",
		"Dimensions": "80x25 (iCE, 9px)",
	}
	if len(att.Fields) != len(wantFields) {
		t.Fatalf("got %d fields (%+v), want %d", len(att.Fields), att.Fields, len(wantFields))
	}
	for _, f := range att.Fields {
		if want, ok := wantFields[f.Title]; !ok || f.Value != want {
			t.Fatalf("field %q = %q, want %q", f.Title, f.Value, want)
		}
		if !f.Short {
			t.Fatalf("field %q expected Short=true", f.Title)
		}
	}
	if len(warnings) == 0 {
		t.Fatalf("expected CP437 line-height warning")
	}

	// Verify explicit Color/Title override and IncludeSAUCE=false.
	post2, _, err := BuildCardPost(c, "plain", PostOptions{
		Color:        "#FF5555",
		Title:        "OVERRIDE",
		IncludeSAUCE: boolPtr(false),
	})
	if err != nil {
		t.Fatalf("BuildCardPost override error: %v", err)
	}
	att2 := post2.Props.Attachments[0]
	if att2.Color != "#FF5555" || att2.Title != "OVERRIDE" || len(att2.Fields) != 0 {
		t.Fatalf("unexpected override attachment: %+v", att2)
	}

	// Companion message > MaxPostRunes must fail.
	_, _, err = BuildCardPost(c, "ok", PostOptions{
		Message: strings.Repeat("x", MaxPostRunes+1),
	})
	if !errors.Is(err, ErrPostTooLong) {
		t.Fatalf("expected ErrPostTooLong, got %v", err)
	}
}

func TestValidateMedia_And_GIFBudget(t *testing.T) {
	if got := MaxGIFFrames(640, 400); got != 129 {
		t.Fatalf("MaxGIFFrames(640,400) = %d, want 129", got)
	}
	if got := MaxGIFFrames(640, 800); got != 64 {
		t.Fatalf("MaxGIFFrames(640,800) = %d, want 64", got)
	}
	if got := MaxGIFFrames(0, 400); got != 0 {
		t.Fatalf("MaxGIFFrames(0,400) = %d, want 0", got)
	}

	// Exact boundary passes.
	if pf, err := CheckGIFBudget(7680, 4320, 1); err != nil || pf != MaxImageResolution {
		t.Fatalf("CheckGIFBudget exact limit failed: pf=%d err=%v", pf, err)
	}
	if _, err := CheckGIFBudget(640, 400, 129); err != nil {
		t.Fatalf("640x400x129 should pass: %v", err)
	}
	if _, err := CheckGIFBudget(640, 400, 130); !errors.Is(err, ErrResolutionExceeded) {
		t.Fatalf("640x400x130 should fail with ErrResolutionExceeded, got %v", err)
	}

	// WebP hard error by default, warning when AllowWebP=true.
	if _, err := ValidateMedia(MediaInfo{Format: "webp", Width: 640, Height: 400}, false); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("expected ErrUnsupportedFormat for WebP, got %v", err)
	}
	if _, err := ValidateMedia(MediaInfo{Filename: "banner.WEBP", Width: 640, Height: 400}, false); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("expected ErrUnsupportedFormat for .WEBP filename, got %v", err)
	}
	warnings, err := ValidateMedia(MediaInfo{Format: "image/webp", Width: 640, Height: 300}, true)
	if err != nil || len(warnings) == 0 {
		t.Fatalf("expected warning with allowWebP=true, got warnings=%v err=%v", warnings, err)
	}

	// Width <= 1920 has NO 1920px resize warning; Width == 1921 DOES.
	w1920, err := ValidateMedia(MediaInfo{Format: "png", Width: 1920, Height: 400}, false)
	if err != nil {
		t.Fatalf("1920px PNG failed: %v", err)
	}
	for _, w := range w1920 {
		if strings.Contains(w, "1920px") {
			t.Fatalf("1920px PNG should not warn about >1920px: %v", w1920)
		}
	}
	w1921, err := ValidateMedia(MediaInfo{Format: "png", Width: 1921, Height: 400}, false)
	if err != nil {
		t.Fatalf("1921px PNG failed: %v", err)
	}
	foundWidthWarn := false
	for _, w := range w1921 {
		if strings.Contains(w, "1920px") {
			foundWidthWarn = true
		}
	}
	if !foundWidthWarn {
		t.Fatalf("expected 1920px untouched-width advisory for 1921px PNG, got %v", w1921)
	}

	// Disproportionate height, SVG, near-budget GIF, and >100 MiB file warnings.
	wTall, err := ValidateMedia(MediaInfo{
		Format:   "svg",
		Width:    100,
		Height:   3000,
		ByteSize: DefaultMaxUploadBytes + 1,
	}, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(wTall) < 4 {
		t.Fatalf("expected SVG, SingleImageView, disproportionate, and 100MiB advisories, got %v", wTall)
	}

	wNearGIF, err := ValidateMedia(MediaInfo{Format: "gif", Width: 640, Height: 400, Frames: 125}, false)
	if err != nil {
		t.Fatalf("near-budget GIF should pass: %v", err)
	}
	foundNear := false
	for _, w := range wNearGIF {
		if strings.Contains(w, "close to Mattermost") {
			foundNear = true
		}
	}
	if !foundNear {
		t.Fatalf("expected near-budget GIF warning, got %v", wNearGIF)
	}
}

func TestBuildMediaPost(t *testing.T) {
	c := makeTestCanvasWithSAUCE()
	info := MediaInfo{Format: "png", Width: 640, Height: 350, Frames: 1}

	// Bare single-image post (SingleImageView).
	post, warnings, err := BuildMediaPost(c, "file26charsid0000000000000", info, PostOptions{
		ChannelID: "ch1",
	})
	if err != nil {
		t.Fatalf("BuildMediaPost error: %v", err)
	}
	if len(post.FileIDs) != 1 || post.FileIDs[0] != "file26charsid0000000000000" {
		t.Fatalf("expected single file_id, got %v", post.FileIDs)
	}
	if post.Props != nil {
		t.Fatalf("expected nil Props for bare media post, got %+v", post.Props)
	}
	if len(warnings) != 0 {
		t.Fatalf("640x350 PNG should have zero warnings, got %v", warnings)
	}

	// Single-image post + SAUCE BBS attachment card.
	postCard, _, err := BuildMediaPost(c, "fileid999", info, PostOptions{
		ChannelID:   "ch1",
		IncludeCard: true,
		Footer:      "Click image for 1:1 zoom",
	})
	if err != nil {
		t.Fatalf("BuildMediaPost(card) error: %v", err)
	}
	if postCard.Props == nil || len(postCard.Props.Attachments) != 1 {
		t.Fatalf("expected 1 SAUCE card attachment")
	}
	att := postCard.Props.Attachments[0]
	if att.Color != "#55FFFF" || att.Title != "CYBERNET BBS :: 1994" || len(att.Fields) != 5 {
		t.Fatalf("unexpected SAUCE card: %+v", att)
	}

	// Error cases: empty fileID, over-budget GIF, WebP.
	if _, _, err := BuildMediaPost(c, "", info, PostOptions{}); !errors.Is(err, ErrEmptyFileID) {
		t.Fatalf("expected ErrEmptyFileID, got %v", err)
	}
	if _, _, err := BuildMediaPost(c, "fid", MediaInfo{Format: "gif", Width: 640, Height: 800, Frames: 100}, PostOptions{}); !errors.Is(err, ErrResolutionExceeded) {
		t.Fatalf("expected ErrResolutionExceeded, got %v", err)
	}
	if _, _, err := BuildMediaPost(c, "fid", MediaInfo{Format: "webp", Width: 640, Height: 400}, PostOptions{}); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("expected ErrUnsupportedFormat, got %v", err)
	}
}

func TestBuildKaTeXPost(t *testing.T) {
	c := ansi.NewCanvas(40, 3)
	// Row 0: CP437 box border in cyan + title in yellow
	row0 := "╔══ $100% #1_BBS & {A^~} `ok` ══╗"
	for x, r := range []rune(row0) {
		fg := ansi.VGA(ansi.VGABrightCyan)
		if x >= 4 && x <= 28 {
			fg = ansi.VGA(ansi.VGAYellow)
		}
		c.Set(x, 0, ansi.Cell{Rune: r, FG: fg, BG: ansi.VGA(ansi.VGABlack)})
	}
	// Row 1: CP437 shade/block glyphs
	for x, r := range []rune("█▓▒░▄▀║") {
		c.Set(x, 1, ansi.Cell{Rune: r, FG: ansi.VGA(ansi.VGABrightMagenta), BG: ansi.VGA(ansi.VGABlack)})
	}
	// Row 2: ASCII status line
	for x, r := range []rune("NODE 01 ONLINE") {
		c.Set(x, 2, ansi.Cell{Rune: r, FG: ansi.VGA(ansi.VGABrightGreen), BG: ansi.VGA(ansi.VGABlack)})
	}

	post, warnings, err := BuildKaTeXPost(c, PostOptions{
		ChannelID:       "ch-katex",
		KaTeXBackground: "#0000AA",
		KaTeXRowSpacing: "-0.15em",
	})
	if err != nil {
		t.Fatalf("BuildKaTeXPost error: %v", err)
	}

	// Must use ```latex fence and NEVER $$...$$.
	if !strings.HasPrefix(post.Message, "```latex\n") || !strings.HasSuffix(post.Message, "\n```") {
		t.Fatalf("KaTeX post must use ```latex fence: %q", post.Message)
	}
	if strings.Contains(post.Message, "$$") {
		t.Fatalf("KaTeX post MUST NEVER contain $$ delimiters: %q", post.Message)
	}
	if !strings.Contains(post.Message, `\textcolor{#55FFFF}{\texttt{`) {
		t.Fatalf("expected cyan \\textcolor span: %s", post.Message)
	}
	if !strings.Contains(post.Message, `\textcolor{#FFFF55}{\texttt{`) {
		t.Fatalf("expected yellow \\textcolor span: %s", post.Message)
	}
	if !strings.Contains(post.Message, `\colorbox{#0000AA}{`) {
		t.Fatalf("expected \\colorbox wrapper: %s", post.Message)
	}
	if !strings.Contains(post.Message, `\\[-0.15em]`) {
		t.Fatalf("expected \\\\ line breaks: %s", post.Message)
	}
	// Verify TeX metacharacter escaping & CP437 replacement.
	for _, want := range []string{`\$100\%`, `\#1\_BBS`, `\&`, `\{A\textasciicircum{}\textasciitilde{}\} `, "`{}ok`{}", `\#@\%.\_\textasciicircum{}|`} {
		trimmed := strings.TrimSpace(want)
		if !strings.Contains(post.Message, trimmed) {
			t.Fatalf("expected escaped token %q in KaTeX output:\n%s", trimmed, post.Message)
		}
	}
	// Verify CP437 glyphs were replaced (no ╔ or █ remaining).
	if strings.ContainsAny(post.Message, "╔═╗║█▓▒░▄▀") {
		t.Fatalf("CP437 glyphs should have been replaced by default:\n%s", post.Message)
	}

	// Verify warnings: EnableLatex, Mobile RaTeX 2-line clip, 3pt colorbox, CP437 replacement.
	var hasEnableLatex, hasMobile, hasColorbox, hasReplaced bool
	for _, w := range warnings {
		if strings.Contains(w, "EnableLatex") {
			hasEnableLatex = true
		}
		if strings.Contains(w, "RaTeX") && strings.Contains(w, "2 lines") {
			hasMobile = true
		}
		if strings.Contains(w, "3pt") {
			hasColorbox = true
		}
		if strings.Contains(w, "KaTeX_Typewriter") && strings.Contains(w, "replaced") {
			hasReplaced = true
		}
	}
	if !hasEnableLatex || !hasMobile || !hasColorbox || !hasReplaced {
		t.Fatalf("missing expected KaTeX warnings: %v", warnings)
	}

	// With KaTeXReplaceGlyphs = false, CP437 glyphs stay with warning.
	postRaw, warningsRaw, err := BuildKaTeXPost(c, PostOptions{
		KaTeXReplaceGlyphs: boolPtr(false),
	})
	if err != nil {
		t.Fatalf("BuildKaTeXPost(replace=false) error: %v", err)
	}
	if !strings.Contains(postRaw.Message, "╔") {
		t.Fatalf("expected raw CP437 glyph when KaTeXReplaceGlyphs=false")
	}
	foundMisalign := false
	for _, w := range warningsRaw {
		if strings.Contains(w, "misalign") {
			foundMisalign = true
		}
	}
	if !foundMisalign {
		t.Fatalf("expected misalignment warning, got %v", warningsRaw)
	}

	// Dense multicolored canvas exceeding 16,383 runes MUST return ErrPostTooLong.
	dense := ansi.NewCanvas(80, 20)
	for y := 0; y < 20; y++ {
		for x := 0; x < 80; x++ {
			dense.Set(x, y, ansi.Cell{
				Rune: 'A' + rune((x+y)%26),
				FG:   ansi.VGA(uint8((x + y) % 16)),
				BG:   ansi.VGA(ansi.VGABlack),
			})
		}
	}
	if _, _, err := BuildKaTeXPost(dense, PostOptions{}); !errors.Is(err, ErrPostTooLong) {
		t.Fatalf("expected ErrPostTooLong for dense 80x20 alternating-color KaTeX canvas, got %v", err)
	}

	// Nil canvas returns ErrNilCanvas.
	if _, _, err := BuildKaTeXPost(nil, PostOptions{}); !errors.Is(err, ErrNilCanvas) {
		t.Fatalf("expected ErrNilCanvas, got %v", err)
	}
}

func TestBuildMenuPost_FullImageAndHybrid(t *testing.T) {
	baseCtx := map[string]any{"board": "cybernet", "screen": "main"}
	itemCtx := map[string]any{"sub": "files"}
	items := []MenuItem{
		{Key: "M", Label: "Message Bases", ActionID: "menu_msg", Value: "messages"},
		{Key: "F", Label: "File Areas", ActionID: "menu_files", Value: "files", Context: itemCtx},
		{Key: "G", Label: "[G] Goodbye", Value: "quit", Style: ActionStyleDanger},
	}

	// 1) Full-Screen Menu PNG mode
	fullPost, err := BuildMenuPost(MenuOptions{
		ChannelID:   "ch-menu",
		Mode:        MenuModeFullImage,
		Title:       "CYBERNET BBS // MAIN MENU",
		Color:       "#55FFFF",
		ImageURL:    "https://bbs.example.com/menus/main.png",
		Items:       items,
		SelectedKey: "F",
		CallbackURL: "https://bbs.example.com/api/mm/action",
		BaseContext: baseCtx,
		Footer:      "Select a hotkey button below",
	})
	if err != nil {
		t.Fatalf("BuildMenuPost(full-image) error: %v", err)
	}
	att := fullPost.Props.Attachments[0]
	if att.ImageURL != "https://bbs.example.com/menus/main.png" {
		t.Fatalf("att.ImageURL = %q", att.ImageURL)
	}
	if att.Text != "" {
		t.Fatalf("full-image mode should have empty att.Text, got %q", att.Text)
	}
	if len(att.Actions) != 3 {
		t.Fatalf("expected 3 action buttons, got %d", len(att.Actions))
	}
	if att.Actions[0].Name != "[M] Message Bases" || att.Actions[0].ID != "menumsg" || att.Actions[0].Type != "button" {
		t.Fatalf("unexpected action[0]: %+v", att.Actions[0])
	}
	if att.Actions[1].Name != "[F] File Areas" || att.Actions[1].Style != ActionStylePrimary {
		t.Fatalf("selected item should have primary style: %+v", att.Actions[1])
	}
	if att.Actions[2].Name != "[G] Goodbye" || att.Actions[2].Style != ActionStyleDanger {
		t.Fatalf("existing [G] prefix should not duplicate & explicit style preserved: %+v", att.Actions[2])
	}
	if att.Actions[1].Integration == nil || att.Actions[1].Integration.URL != "https://bbs.example.com/api/mm/action" {
		t.Fatalf("unexpected integration: %+v", att.Actions[1].Integration)
	}
	if att.Actions[1].Integration.Context["board"] != "cybernet" ||
		att.Actions[1].Integration.Context["sub"] != "files" ||
		att.Actions[1].Integration.Context["action_id"] != "menu_files" ||
		att.Actions[1].Integration.Context["value"] != "files" {
		t.Fatalf("unexpected integration context: %+v", att.Actions[1].Integration.Context)
	}
	// Ensure caller maps were not mutated.
	if len(baseCtx) != 2 || len(itemCtx) != 1 {
		t.Fatalf("caller context maps were mutated: base=%v item=%v", baseCtx, itemCtx)
	}

	// 2) Hybrid Mode (banner image_url + ```ascii body + actions)
	hybridPost, err := BuildMenuPost(MenuOptions{
		ChannelID:   "ch-menu",
		Mode:        MenuModeHybrid,
		Title:       "MAIN MENU",
		ImageURL:    "https://bbs.example.com/menus/banner.png",
		Body:        "╔═══════════════════╗\n║ [M] Messages      ║\n╚═══════════════════╝",
		Items:       items,
		CallbackURL: "https://bbs.example.com/api/mm/action",
	})
	if err != nil {
		t.Fatalf("BuildMenuPost(hybrid) error: %v", err)
	}
	hAtt := hybridPost.Props.Attachments[0]
	if hAtt.ImageURL != "https://bbs.example.com/menus/banner.png" {
		t.Fatalf("hybrid banner image_url missing")
	}
	if !strings.HasPrefix(hAtt.Text, "```ascii\n") || !strings.HasSuffix(hAtt.Text, "\n```") {
		t.Fatalf("hybrid ASCII body must be ```ascii fenced: %q", hAtt.Text)
	}
	if len(hAtt.Actions) != 3 {
		t.Fatalf("expected 3 hybrid actions")
	}

	// 3) Hybrid Mode with Markdown body
	mdPost, err := BuildMenuPost(MenuOptions{
		Mode:           MenuModeHybrid,
		Body:           "| Key | Area |\n|---|---|\n| `M` | Messages |",
		BodyIsMarkdown: true,
		Items:          items[:1],
		CallbackURL:    "https://bbs.example.com/cb",
	})
	if err != nil {
		t.Fatalf("BuildMenuPost(hybrid markdown) error: %v", err)
	}
	if strings.HasPrefix(mdPost.Props.Attachments[0].Text, "```ascii") {
		t.Fatalf("BodyIsMarkdown should not wrap in ```ascii")
	}

	// 4) Hybrid Mode with synthesized body from items
	synthPost, err := BuildMenuPost(MenuOptions{
		Mode: MenuModeHybrid,
		Items: []MenuItem{
			{Key: "1", Label: "Doors", Description: "Play LORD & TradeWars", Selected: true},
			{Key: "1", Label: "Duplicate ID Check"},
		},
		CallbackURL: "https://bbs.example.com/cb",
	})
	if err != nil {
		t.Fatalf("BuildMenuPost(synth) error: %v", err)
	}
	sAtt := synthPost.Props.Attachments[0]
	if !strings.Contains(sAtt.Text, "> [1] Doors - Play LORD & TradeWars") {
		t.Fatalf("expected synthesized menu body, got %q", sAtt.Text)
	}
	if sAtt.Actions[0].ID == sAtt.Actions[1].ID {
		t.Fatalf("duplicate action IDs were not deduplicated: %q", sAtt.Actions[0].ID)
	}

	// Error cases
	if _, err := BuildMenuPost(MenuOptions{}); !errors.Is(err, ErrEmptyMenu) {
		t.Fatalf("expected ErrEmptyMenu, got %v", err)
	}
	if _, err := BuildMenuPost(MenuOptions{Mode: MenuModeFullImage}); !errors.Is(err, ErrEmptyMenu) {
		t.Fatalf("expected ErrEmptyMenu for full-image without ImageURL, got %v", err)
	}
	if _, err := BuildMenuPost(MenuOptions{Mode: "bogus"}); !errors.Is(err, ErrInvalidMenuMode) {
		t.Fatalf("expected ErrInvalidMenuMode, got %v", err)
	}
	if _, err := BuildMenuPost(MenuOptions{Items: []MenuItem{{Key: "M", Label: "Msg"}}}); !errors.Is(err, ErrMissingCallbackURL) {
		t.Fatalf("expected ErrMissingCallbackURL, got %v", err)
	}
	if _, err := BuildMenuPost(MenuOptions{Items: []MenuItem{{}}, CallbackURL: "https://x"}); !errors.Is(err, ErrInvalidMenuItem) {
		t.Fatalf("expected ErrInvalidMenuItem, got %v", err)
	}
}

func TestBuildActionUpdateResponse_JSONShape(t *testing.T) {
	resp, err := BuildActionUpdateResponse(MenuOptions{
		Mode:        MenuModeFullImage,
		Title:       "FILE AREAS",
		ImageURL:    "https://bbs.example.com/menus/files_selected.png",
		CallbackURL: "https://bbs.example.com/api/mm/action",
		SelectedKey: "F",
		Items: []MenuItem{
			{Key: "M", Label: "Messages", Value: "msg"},
			{Key: "F", Label: "Files", Value: "files"},
		},
		EphemeralText: "Switched to File Areas",
	})
	if err != nil {
		t.Fatalf("BuildActionUpdateResponse error: %v", err)
	}

	raw, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("json.Marshal error: %v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal error: %v", err)
	}
	if decoded["ephemeral_text"] != "Switched to File Areas" {
		t.Fatalf("unexpected ephemeral_text: %v", decoded["ephemeral_text"])
	}
	upd, ok := decoded["update"].(map[string]any)
	if !ok {
		t.Fatalf("missing top-level update object: %s", string(raw))
	}
	props, ok := upd["props"].(map[string]any)
	if !ok {
		t.Fatalf("missing update.props object: %s", string(raw))
	}
	atts, ok := props["attachments"].([]any)
	if !ok || len(atts) != 1 {
		t.Fatalf("missing update.props.attachments array: %s", string(raw))
	}
	firstAtt := atts[0].(map[string]any)
	if firstAtt["image_url"] != "https://bbs.example.com/menus/files_selected.png" {
		t.Fatalf("unexpected attachment image_url: %v", firstAtt["image_url"])
	}
	acts, ok := firstAtt["actions"].([]any)
	if !ok || len(acts) != 2 {
		t.Fatalf("expected 2 actions in update response: %s", string(raw))
	}
}

func TestBuildWebhookPayload(t *testing.T) {
	c := makeTestCanvasWithSAUCE()
	card, _, err := BuildCardPost(c, "HELLO BBS", PostOptions{
		OverrideUsername:  "SYSOP",
		OverrideIconEmoji: "pager",
	})
	if err != nil {
		t.Fatalf("BuildCardPost error: %v", err)
	}
	card.FileIDs = []string{"file123"} // should produce webhook warning

	wp, warnings, err := BuildWebhookPayload(card, "town-square")
	if err != nil {
		t.Fatalf("BuildWebhookPayload error: %v", err)
	}
	if wp.Channel != "town-square" || wp.Username != "SYSOP" || wp.IconEmoji != "pager" || len(wp.Attachments) != 1 {
		t.Fatalf("unexpected webhook payload: %+v", wp)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "file_ids") {
		t.Fatalf("expected file_ids warning, got %v", warnings)
	}

	if _, _, err := BuildWebhookPayload(nil, ""); !errors.Is(err, ErrNilPayload) {
		t.Fatalf("expected ErrNilPayload, got %v", err)
	}
	if _, _, err := BuildWebhookPayload(&PostPayload{Message: strings.Repeat("a", MaxPostRunes+1)}, ""); !errors.Is(err, ErrPostTooLong) {
		t.Fatalf("expected ErrPostTooLong, got %v", err)
	}
}

func TestEdgeCases_PropsLimitKaTeXGlyphsAndAutoMenu(t *testing.T) {
	// 1) Oversized props rejected in BuildCardPost (> MaxPostPropsRunes).
	_, _, err := BuildCardPost(nil, strings.Repeat("A", MaxPostPropsRunes+100), PostOptions{})
	if !errors.Is(err, ErrPropsTooLong) {
		t.Fatalf("expected ErrPropsTooLong for giant card text, got %v", err)
	}

	// Nil canvas card uses DefaultAccentColor and escapes trailing triple backticks.
	card, warnings, err := BuildCardPost(nil, "end with ```", PostOptions{})
	if err != nil {
		t.Fatalf("BuildCardPost(nil) error: %v", err)
	}
	if card.Props.Attachments[0].Color != DefaultAccentColor {
		t.Fatalf("Color = %q, want %q", card.Props.Attachments[0].Color, DefaultAccentColor)
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(card.Props.Attachments[0].Text, "```ascii\n"), "\n```")
	if strings.Contains(inner, "```") || len(warnings) == 0 {
		t.Fatalf("trailing triple backticks not escaped: inner=%q warnings=%v", inner, warnings)
	}

	// 2) KaTeX: non-black cell BG advisory, blank interior line, backslash, and full CP437 table.
	c := ansi.NewCanvas(30, 3)
	glyphs := []rune(`─│▌•«»→←↑↓±×÷°☺♥\Ω`)
	for x, r := range glyphs {
		c.Set(x, 0, ansi.Cell{Rune: r, FG: ansi.VGA(ansi.VGABrightCyan), BG: ansi.VGA(ansi.VGABlue)})
	}
	// Row 1 intentionally left blank; Row 2 has text so Row 1 stays as interior blank line.
	c.Set(0, 2, ansi.Cell{Rune: 'X', FG: ansi.VGA(ansi.VGAWhite), BG: ansi.VGA(ansi.VGABlack)})
	kp, kw, err := BuildKaTeXPost(c, PostOptions{Message: "BANNER"})
	if err != nil {
		t.Fatalf("BuildKaTeXPost error: %v", err)
	}
	if !strings.Contains(kp.Message, `\textbackslash{}`) || !strings.Contains(kp.Message, `\texttt{\ }`) {
		t.Fatalf("expected backslash escape and blank line spacer:\n%s", kp.Message)
	}
	foundBGWarn := false
	for _, w := range kw {
		if strings.Contains(w, "per-cell background") {
			foundBGWarn = true
		}
	}
	if !foundBGWarn {
		t.Fatalf("expected per-cell background warning, got %v", kw)
	}

	// 3) MenuModeAuto resolves FullImage (image only) and Hybrid (key-only + label-only buttons).
	autoFull, err := BuildMenuPost(MenuOptions{
		ImageURL:    "https://bbs.example.com/screen.png",
		CallbackURL: "https://bbs.example.com/cb",
		Items:       []MenuItem{{Key: "Q"}, {Label: "Help"}},
	})
	if err != nil {
		t.Fatalf("BuildMenuPost(auto full) error: %v", err)
	}
	if autoFull.Props.Attachments[0].Text != "" || autoFull.Props.Attachments[0].Actions[0].Name != "[Q]" || autoFull.Props.Attachments[0].Actions[1].Name != "Help" {
		t.Fatalf("unexpected auto full menu: %+v", autoFull.Props.Attachments[0])
	}

	// 4) APIError formatting variants.
	var nilErr *APIError
	if nilErr.Error() != "<nil>" {
		t.Fatalf("nil APIError.Error() = %q", nilErr.Error())
	}
	for _, tc := range []*APIError{
		{StatusCode: 400, ID: "err.id", Message: "bad req"},
		{StatusCode: 403, Message: "forbidden"},
		{StatusCode: 502, RawBody: "bad gateway"},
		{StatusCode: 500},
	} {
		if tc.Error() == "" {
			t.Fatalf("empty APIError.Error() for %+v", tc)
		}
	}

	// 5) Nil DryRunPlan JSON error & zero MediaInfo PixelFrames.
	var nilPlan *DryRunPlan
	if _, err := nilPlan.JSON(); !errors.Is(err, ErrNilPayload) {
		t.Fatalf("expected ErrNilPayload for nil DryRunPlan.JSON(), got %v", err)
	}
	if (MediaInfo{Width: 0, Height: 100}).PixelFrames() != 0 {
		t.Fatalf("expected 0 PixelFrames for zero width")
	}
}
