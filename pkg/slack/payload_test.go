package slack

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/sauce"
)

func makeTestCanvas(width, height int, fg ansi.Color, bg ansi.Color, rec *sauce.Record) *ansi.Canvas {
	c := ansi.NewCanvas(width, height)
	c.Sauce = rec
	c.Format = "ans"
	c.FontName = "IBM VGA"
	if rec != nil {
		c.ICEColors = rec.ICEColors()
	}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			ch := 'A' + rune((x+y)%26)
			c.Set(x, y, ansi.Cell{
				Glyph: byte(ch),
				Rune:  ch,
				FG:    fg,
				BG:    bg,
			})
		}
	}
	return c
}

func TestTagColorFromVGAAndRGB(t *testing.T) {
	// Every 16-color VGA index must map to a valid Slack tag color.
	for i := uint8(0); i < 16; i++ {
		got := TagColorFromVGA(i)
		if !IsValidTagColor(got) {
			t.Errorf("VGA index %d mapped to invalid Slack tag color %q", i, got)
		}
	}

	cases := []struct {
		name string
		hex  string
		want string
	}{
		{"vga_black", "#000000", "gray"},
		{"vga_blue", "#0000AA", "indigo"},
		{"vga_green", "#00AA00", "green"},
		{"vga_cyan", "#00AAAA", "blue"},
		{"vga_red", "#AA0000", "red"},
		{"vga_magenta", "#AA00AA", "purple"},
		{"vga_brown", "#AA5500", "brown"},
		{"vga_light_gray", "#AAAAAA", "gray"},
		{"vga_yellow", "#FFFF55", "yellow"},
		{"vga_white", "#FFFFFF", "gray"},
		{"truecolor_orange", "#FF8800", "orange"},
		{"invalid_hex", "not-a-hex", "gray"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := TagColorFromHex(tc.hex)
			if got != tc.want {
				t.Errorf("TagColorFromHex(%q) = %q, want %q", tc.hex, got, tc.want)
			}
			if !IsValidTagColor(got) {
				t.Errorf("TagColorFromHex(%q) returned invalid color %q", tc.hex, got)
			}
		})
	}

	if got := NormalizeTagColor("pink"); got != "gray" {
		t.Errorf("NormalizeTagColor(pink) = %q, want gray", got)
	}
	if got := NormalizeTagColor("  GREEN "); got != "green" {
		t.Errorf("NormalizeTagColor(GREEN) = %q, want green", got)
	}
}

func TestStripANSIAndCanvasToText(t *testing.T) {
	raw := "\x1b[1;36m╔══╗\x1b[0m\r\n\x1b]0;Window Title\x07\x1b[38;2;255;0;0m║<> & ```║\x1b[0m\x1bPignored\x1b\\\x1b7\x00\x07\n╚══╝"
	clean := StripANSI(raw)
	want := "╔══╗\n║<> & ```║\n╚══╝"
	if clean != want {
		t.Fatalf("StripANSI mismatch:\ngot:  %q\nwant: %q", clean, want)
	}

	c := ansi.NewCanvas(5, 3)
	c.Set(0, 0, ansi.Cell{Glyph: 'H', Rune: 'H', FG: ansi.VGA(ansi.VGABrightCyan), BG: ansi.VGA(ansi.VGABlack)})
	c.Set(1, 0, ansi.Cell{Glyph: 'i', Rune: 'i', FG: ansi.VGA(ansi.VGABrightCyan), BG: ansi.VGA(ansi.VGABlack)})
	c.Set(0, 1, ansi.Cell{Glyph: 0xDB, Rune: '█', FG: ansi.VGA(ansi.VGABrightCyan), BG: ansi.VGA(ansi.VGABlack)})
	gotText := CanvasToText(c)
	if gotText != "Hi\n█" {
		t.Errorf("CanvasToText = %q, want %q", gotText, "Hi\n█")
	}
}

func TestChunkPreformattedText(t *testing.T) {
	// Multi-line chunking respects newline boundaries and keeps <= MaxPreformattedChars.
	line := strings.Repeat("█", 100)
	var lines []string
	for i := 0; i < 75; i++ {
		lines = append(lines, line)
	}
	big := strings.Join(lines, "\n")
	chunks := ChunkPreformattedText(big, MaxPreformattedChars)
	if len(chunks) < 3 {
		t.Fatalf("expected >= 3 chunks, got %d", len(chunks))
	}
	for i, ch := range chunks {
		if !utf8.ValidString(ch) {
			t.Errorf("chunk[%d] is invalid UTF-8", i)
		}
		if slackCharLen(ch) > MaxPreformattedChars {
			t.Errorf("chunk[%d] length %d exceeds %d", i, slackCharLen(ch), MaxPreformattedChars)
		}
	}
	rejoined := strings.Join(chunks, "\n")
	if rejoined != big {
		t.Errorf("rejoined chunks do not match original text")
	}

	// Single line exceeding maxChars splits cleanly on rune boundaries.
	longSingle := strings.Repeat("▓", 3500)
	singleChunks := ChunkPreformattedText(longSingle, MaxPreformattedChars)
	if len(singleChunks) != 2 {
		t.Fatalf("expected 2 chunks for 3500-rune single line, got %d", len(singleChunks))
	}
	if slackCharLen(singleChunks[0]) != 3000 || slackCharLen(singleChunks[1]) != 500 {
		t.Errorf("unexpected chunk lengths: %d, %d", slackCharLen(singleChunks[0]), slackCharLen(singleChunks[1]))
	}
}

func TestBuildTextMessageBasicAndLiteralSpecialChars(t *testing.T) {
	raw := "\x1b[1;32m+------------------+\n| <BBS> & ```ART```|\n+------------------+\x1b[0m"
	payload, warnings, err := BuildTextMessage(nil, raw, MessageOptions{
		Channel:   "C12345",
		Username:  "SYSOP",
		IconEmoji: ":computer:",
	})
	if err != nil {
		t.Fatalf("BuildTextMessage unexpected error: %v", err)
	}
	if payload.Channel != "C12345" || payload.Username != "SYSOP" || payload.IconEmoji != ":computer:" {
		t.Errorf("routing/persona fields not preserved: %+v", payload)
	}
	if len(payload.Blocks) != 1 {
		t.Fatalf("expected 1 block, got %d", len(payload.Blocks))
	}

	rt, ok := payload.Blocks[0].(RichTextBlock)
	if !ok {
		t.Fatalf("expected RichTextBlock, got %T", payload.Blocks[0])
	}
	pre, ok := rt.Elements[0].(RichTextPreformatted)
	if !ok {
		t.Fatalf("expected RichTextPreformatted, got %T", rt.Elements[0])
	}
	gotText := pre.Elements[0].Text
	if strings.Contains(gotText, "\x1b") {
		t.Errorf("ANSI escape sequences were not stripped: %q", gotText)
	}
	if !strings.Contains(gotText, "<BBS> & ```ART```") {
		t.Errorf("special characters must remain literal inside rich_text_preformatted, got %q", gotText)
	}
	if strings.Contains(gotText, "&lt;") || strings.Contains(gotText, "&amp;") {
		t.Errorf("mrkdwn HTML entities must NOT be emitted in rich_text_preformatted: %q", gotText)
	}

	// Verify warning about stripped ANSI codes.
	foundANSIWarn := false
	for _, w := range warnings {
		if strings.Contains(w, "ANSI escape") {
			foundANSIWarn = true
		}
	}
	if !foundANSIWarn {
		t.Errorf("expected ANSI-stripped warning, got warnings=%v", warnings)
	}

	// JSON round-trip check.
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	var decoded MessagePayload
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	decRT, ok := decoded.Blocks[0].(RichTextBlock)
	if !ok {
		t.Fatalf("round-trip block[0] expected RichTextBlock, got %T", decoded.Blocks[0])
	}
	decPre, ok := decRT.Elements[0].(RichTextPreformatted)
	if !ok || decPre.Elements[0].Text != gotText {
		t.Fatalf("round-trip preformatted text mismatch")
	}
}

func TestBuildTextMessageWarningsAnd50BlockTruncation(t *testing.T) {
	// 80-col CP437 box art exceeding 50 blocks (> 150,000 chars).
	row := "╔" + strings.Repeat("═", 78) + "╗"
	var rows []string
	for i := 0; i < 2100; i++ { // 2100 * 81 = 170,100 chars -> ~57 blocks
		rows = append(rows, row)
	}
	huge := strings.Join(rows, "\n")

	payload, warnings, err := BuildTextMessage(nil, huge, MessageOptions{})
	if err != nil {
		t.Fatalf("BuildTextMessage unexpected error: %v", err)
	}
	if len(payload.Blocks) != MaxBlocksPerMessage {
		t.Fatalf("expected truncated block count %d, got %d", MaxBlocksPerMessage, len(payload.Blocks))
	}
	for i, b := range payload.Blocks {
		rt := b.(RichTextBlock)
		pre := rt.Elements[0].(RichTextPreformatted)
		if slackCharLen(pre.Elements[0].Text) > MaxPreformattedChars {
			t.Errorf("block[%d] exceeded %d chars", i, MaxPreformattedChars)
		}
	}

	joinedWarn := strings.Join(warnings, " | ")
	for _, wantSub := range []string{"44 cols", "60 cols", "1.47x", "truncated", "40000-char"} {
		if !strings.Contains(joinedWarn, wantSub) {
			t.Errorf("expected warning containing %q, got: %s", wantSub, joinedWarn)
		}
	}

	// Empty input returns ErrEmptyContent.
	if _, _, err := BuildTextMessage(nil, "\x1b[31m   \x1b[0m", MessageOptions{}); !errors.Is(err, ErrEmptyContent) {
		t.Errorf("expected ErrEmptyContent for empty input, got %v", err)
	}
}

func TestBuildCardMessageWithSAUCEAndDominantColor(t *testing.T) {
	rec := &sauce.Record{
		Title:    "CYBER-BBS // NODE 01",
		Author:   "RadMan",
		Group:    "ACiD",
		Date:     "19950704",
		DataType: sauce.DataTypeCharacter,
		FileType: sauce.FileTypeANSi,
		TInfo1:   40,
		TInfo2:   10,
		TFlags:   sauce.NewANSiFlags(true, sauce.LetterSpacing8px, sauce.AspectRatioSquare),
		TInfoS:   "IBM VGA",
		Comments: []string{"Line 1", "Line 2", "Line 3", "Line 4", "Line 5", "Line 6", "Line 7", "Line 8", "Line 9", "Line 10", "Line 11"},
	}
	canvas := makeTestCanvas(40, 10, ansi.VGA(ansi.VGACyan), ansi.VGA(ansi.VGABlack), rec)

	payload, warnings, err := BuildCardMessage(canvas, "", MessageOptions{
		Footer: "CONNECT 14400/ARQ",
	})
	if err != nil {
		t.Fatalf("BuildCardMessage unexpected error: %v", err)
	}
	if len(payload.Blocks) != 0 {
		t.Errorf("expected top-level Blocks empty for card attachment, got %d", len(payload.Blocks))
	}
	if len(payload.Attachments) != 1 {
		t.Fatalf("expected 1 attachment, got %d", len(payload.Attachments))
	}

	att := payload.Attachments[0]
	if att.Color != canvas.DominantColorHex() || att.Color != "#00AAAA" {
		t.Errorf("attachment color = %q, want %q", att.Color, canvas.DominantColorHex())
	}
	if len(att.Blocks) < 3 {
		t.Fatalf("expected header + rich_text + context blocks inside attachment, got %d", len(att.Blocks))
	}

	hdr, ok := att.Blocks[0].(HeaderBlock)
	if !ok || hdr.Text.Text != "CYBER-BBS // NODE 01" {
		t.Errorf("unexpected header block: %#v", att.Blocks[0])
	}

	rt, ok := att.Blocks[1].(RichTextBlock)
	if !ok || len(rt.Elements) < 2 {
		t.Fatalf("expected RichTextBlock with section + preformatted, got %#v", att.Blocks[1])
	}
	sec, ok := rt.Elements[0].(RichTextSection)
	if !ok {
		t.Fatalf("expected RichTextSection in element[0], got %T", rt.Elements[0])
	}

	var tagTexts []string
	hasColorSwatch := false
	for _, in := range sec.Elements {
		if in.Type == InlineTypeTag {
			if !IsValidTagColor(in.Color) {
				t.Errorf("tag %q has invalid Slack tag color %q", in.Text, in.Color)
			}
			tagTexts = append(tagTexts, in.Text)
		}
		if in.Type == InlineTypeColor && in.Value == "#00AAAA" {
			hasColorSwatch = true
		}
	}
	allTags := strings.Join(tagTexts, " | ")
	for _, want := range []string{"ANSi", "CYBER-BBS // NODE 01", "Author: RadMan", "Group: ACiD", "40x10", "IBM VGA", "iCE COLORS"} {
		if !strings.Contains(allTags, want) {
			t.Errorf("expected SAUCE tag containing %q, got tags: %s", want, allTags)
		}
	}
	if !hasColorSwatch {
		t.Errorf("expected dominant color swatch #00AAAA in card tag section")
	}

	pre, ok := rt.Elements[1].(RichTextPreformatted)
	if !ok || pre.Elements[0].Text == "" {
		t.Fatalf("expected non-empty RichTextPreformatted body, got %#v", rt.Elements[1])
	}

	// Context block must be strictly capped at 10 items with a warning emitted.
	ctxBlk, ok := att.Blocks[len(att.Blocks)-1].(ContextBlock)
	if !ok {
		t.Fatalf("expected trailing ContextBlock, got %T", att.Blocks[len(att.Blocks)-1])
	}
	if len(ctxBlk.Elements) != MaxContextElements {
		t.Errorf("expected context elements capped at %d, got %d", MaxContextElements, len(ctxBlk.Elements))
	}
	foundCtxWarn := false
	for _, w := range warnings {
		if strings.Contains(w, "context items truncated") {
			foundCtxWarn = true
		}
	}
	if !foundCtxWarn {
		t.Errorf("expected context truncation warning, got %v", warnings)
	}

	// JSON round-trip check.
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal card payload: %v", err)
	}
	var decoded MessagePayload
	if err := json.Unmarshal(b, &decoded); err != nil {
		t.Fatalf("unmarshal card payload: %v", err)
	}
	if len(decoded.Attachments) != 1 || decoded.Attachments[0].Color != "#00AAAA" || len(decoded.Attachments[0].Blocks) != len(att.Blocks) {
		t.Fatalf("card round-trip mismatch: %+v", decoded)
	}
}

func TestBuildMediaBlocks(t *testing.T) {
	longTitle := strings.Repeat("Z", 180) // exceeds 150-char header limit
	rec := &sauce.Record{
		Title:    longTitle,
		Author:   "SysOp <Admin>",
		Group:    "ACiD & iCE",
		Date:     "19961231",
		DataType: sauce.DataTypeCharacter,
		FileType: sauce.FileTypeANSi,
		TInfoS:   "IBM VGA",
	}
	// Tall 80x140 canvas with blinking cells (non-iCE) to trigger both advisories.
	canvas := makeTestCanvas(80, 140, ansi.VGA(ansi.VGAYellow), ansi.VGA(ansi.VGABlack), rec)
	blinkCell := canvas.At(0, 0)
	blinkCell.Blink = true
	canvas.Set(0, 0, blinkCell)

	// Static PNG with blinking cells emits header, tall-aspect, and blink advisories.
	blocks, warnings := BuildMediaBlocks(canvas, MessageOptions{
		MediaFormat: "PNG",
	})
	if err := ValidateBlocks(blocks, MaxBlocksPerMessage); err != nil {
		t.Fatalf("BuildMediaBlocks produced invalid blocks: %v", err)
	}
	if len(blocks) != 3 {
		t.Fatalf("expected 3 media blocks (header, rich_text, context), got %d", len(blocks))
	}

	hdr := blocks[0].(HeaderBlock)
	if slackCharLen(hdr.Text.Text) > MaxHeaderChars {
		t.Errorf("header exceeded %d chars: %d", MaxHeaderChars, slackCharLen(hdr.Text.Text))
	}

	ctx := blocks[2].(ContextBlock)
	if !strings.Contains(ctx.Elements[0].Text, "&lt;Admin&gt;") || !strings.Contains(ctx.Elements[0].Text, "&amp;") {
		t.Errorf("mrkdwn context metadata was not escaped: %q", ctx.Elements[0].Text)
	}

	warnStr := strings.Join(warnings, " | ")
	for _, want := range []string{"150-char", "tall artwork", "blinking cells"} {
		if !strings.Contains(warnStr, want) {
			t.Errorf("expected warning containing %q, got: %s", want, warnStr)
		}
	}

	// Animated GIF formats suppress the "render as 2-frame animated GIF" blink advisory.
	for _, gifFmt := range []string{"BLINK GIF", "BAUD GIF", "gif"} {
		gifBlocks, gifWarnings := BuildMediaBlocks(canvas, MessageOptions{
			MediaFormat: gifFmt,
		})
		if err := ValidateBlocks(gifBlocks, MaxBlocksPerMessage); err != nil {
			t.Fatalf("BuildMediaBlocks(%q) produced invalid blocks: %v", gifFmt, err)
		}
		gifWarnStr := strings.Join(gifWarnings, " | ")
		if strings.Contains(gifWarnStr, "blinking cells") {
			t.Errorf("MediaFormat=%q should suppress blink-GIF advisory, got warnings: %s", gifFmt, gifWarnStr)
		}
		if !strings.Contains(gifWarnStr, "tall artwork") {
			t.Errorf("MediaFormat=%q should retain tall-artwork advisory, got warnings: %s", gifFmt, gifWarnStr)
		}
	}
}

func TestBuildMenuMessageFullScreenAndButtonChunking(t *testing.T) {
	items := make([]MenuItem, 30)
	for i := range items {
		items[i] = MenuItem{
			Key:      fmt.Sprintf("%d", i+1),
			Label:    fmt.Sprintf("Door Game %d", i+1),
			ActionID: "dup_action", // intentionally duplicate to verify deduplication
		}
	}
	selected := 2
	payload, err := BuildMenuMessage(MenuOptions{
		Mode:          MenuModeFullScreen,
		Title:         "ANSI-BBS // MAIN MENU",
		ImageURL:      "https://example.com/bbs/main-menu.png",
		ImageAltText:  "Full-screen ANSI BBS Main Menu",
		Items:         items,
		SelectedIndex: &selected,
		Footer:        "NODE 01 · 28800 BPS",
	})
	if err != nil {
		t.Fatalf("BuildMenuMessage full-screen error: %v", err)
	}

	// Expect: HeaderBlock + ImageBlock + 2 ActionsBlocks (25 + 5) + ContextBlock = 5 blocks.
	if len(payload.Blocks) != 5 {
		t.Fatalf("expected 5 blocks, got %d", len(payload.Blocks))
	}
	img, ok := payload.Blocks[1].(ImageBlock)
	if !ok || img.ImageURL != "https://example.com/bbs/main-menu.png" || img.SlackFile != nil {
		t.Fatalf("unexpected image block: %#v", payload.Blocks[1])
	}
	act1 := payload.Blocks[2].(ActionsBlock)
	act2 := payload.Blocks[3].(ActionsBlock)
	if len(act1.Elements) != 25 || len(act2.Elements) != 5 {
		t.Fatalf("expected actions chunking 25 + 5, got %d + %d", len(act1.Elements), len(act2.Elements))
	}
	if act1.Elements[0].Text.Text != "[1] Door Game 1" {
		t.Errorf("button label = %q, want %q", act1.Elements[0].Text.Text, "[1] Door Game 1")
	}
	if act1.Elements[2].Style != ButtonStylePrimary {
		t.Errorf("selected item[2] style = %q, want %q", act1.Elements[2].Style, ButtonStylePrimary)
	}
	if act1.Elements[0].Style != "" {
		t.Errorf("unselected item[0] style = %q, want empty", act1.Elements[0].Style)
	}

	// Verify all 30 action_ids are strictly unique.
	seen := make(map[string]bool)
	for _, b := range append(act1.Elements, act2.Elements...) {
		if seen[b.ActionID] {
			t.Errorf("duplicate action_id %q", b.ActionID)
		}
		seen[b.ActionID] = true
	}
}

func TestBuildMenuMessageSlackFileAndHybridMode(t *testing.T) {
	// Full-Screen with slack_file ID.
	fsPayload, err := BuildMenuMessage(MenuOptions{
		Mode:            MenuModeFullScreen,
		SlackFileID:     "F0123ABC",
		ButtonsPerBlock: 3,
		Items: []MenuItem{
			{Key: "M", Label: "Messages"},
			{Key: "F", Label: "Files"},
			{Key: "D", Label: "Doors"},
			{Key: "G", Label: "Goodbye", Style: ButtonStyleDanger},
		},
	})
	if err != nil {
		t.Fatalf("slack_file menu error: %v", err)
	}
	img := fsPayload.Blocks[0].(ImageBlock)
	if img.ImageURL != "" || img.SlackFile == nil || img.SlackFile.ID != "F0123ABC" {
		t.Fatalf("expected slack_file id F0123ABC, got %#v", img)
	}
	if len(fsPayload.Blocks) != 3 { // 1 image + 2 actions blocks (3 + 1)
		t.Fatalf("expected 3 blocks, got %d", len(fsPayload.Blocks))
	}
	lastBtn := fsPayload.Blocks[2].(ActionsBlock).Elements[0]
	if lastBtn.Style != ButtonStyleDanger {
		t.Errorf("expected danger style on Goodbye button, got %q", lastBtn.Style)
	}

	// Hybrid mode with banner image + preformatted body + section + actions + colored sidebar.
	hybrid, err := BuildMenuMessage(MenuOptions{
		Mode:        MenuModeHybrid,
		Title:       "HYBRID BBS MENU",
		AccentColor: "#00AAAA",
		ImageURL:    "https://example.com/banner.png",
		BodyText:    "\x1b[36m+-----------------------+\n| SELECT COMMAND BELOW  |\n+-----------------------+\x1b[0m",
		UseSection:  true,
		Items: []MenuItem{
			{Key: "M", Label: "Messages", Description: "Read & post in message bases"},
			{Key: "F", Label: "Files", Description: "Download ANSI art packs"},
		},
		Footer: "COMMAND [M,F]: _",
	})
	if err != nil {
		t.Fatalf("hybrid menu error: %v", err)
	}
	if len(hybrid.Attachments) != 1 || hybrid.Attachments[0].Color != "#00AAAA" {
		t.Fatalf("expected colored attachment for hybrid menu, got %+v", hybrid.Attachments)
	}
	attBlocks := hybrid.Attachments[0].Blocks
	// Header, Image, RichText(preformatted), Section, Actions, Context = 6 blocks.
	if len(attBlocks) != 6 {
		t.Fatalf("expected 6 hybrid blocks, got %d", len(attBlocks))
	}
	if _, ok := attBlocks[1].(ImageBlock); !ok {
		t.Errorf("expected ImageBlock at index 1, got %T", attBlocks[1])
	}
	rt := attBlocks[2].(RichTextBlock)
	pre := rt.Elements[0].(RichTextPreformatted)
	if strings.Contains(pre.Elements[0].Text, "\x1b") {
		t.Errorf("hybrid BodyText did not strip ANSI codes")
	}
	sec, ok := attBlocks[3].(SectionBlock)
	if !ok || !strings.Contains(sec.Text.Text, "Read &amp; post") {
		t.Errorf("unexpected hybrid section block: %#v", attBlocks[3])
	}
	if _, ok := attBlocks[4].(ActionsBlock); !ok {
		t.Errorf("expected ActionsBlock at index 4, got %T", attBlocks[4])
	}
}

func TestBuildMenuMessageValidationErrors(t *testing.T) {
	cases := []struct {
		name string
		opts MenuOptions
	}{
		{
			name: "mutually_exclusive_url_and_slack_file",
			opts: MenuOptions{
				Mode:        MenuModeFullScreen,
				ImageURL:    "https://example.com/a.png",
				SlackFileID: "F123",
			},
		},
		{
			name: "mutually_exclusive_slack_file_id_and_url",
			opts: MenuOptions{
				Mode:         MenuModeFullScreen,
				SlackFileID:  "F123",
				SlackFileURL: "https://files.slack.com/...",
			},
		},
		{
			name: "fullscreen_missing_image",
			opts: MenuOptions{
				Mode:  MenuModeFullScreen,
				Items: []MenuItem{{Key: "M", Label: "Messages"}},
			},
		},
		{
			name: "invalid_button_style",
			opts: MenuOptions{
				Mode:     MenuModeFullScreen,
				ImageURL: "https://example.com/a.png",
				Items:    []MenuItem{{Key: "M", Label: "Messages", Style: "neon"}},
			},
		},
		{
			name: "invalid_accent_color",
			opts: MenuOptions{
				Mode:        MenuModeFullScreen,
				ImageURL:    "https://example.com/a.png",
				AccentColor: "cyan",
			},
		},
		{
			name: "invalid_mode",
			opts: MenuOptions{
				Mode: "unknown",
			},
		},
		{
			name: "hybrid_completely_empty",
			opts: MenuOptions{
				Mode: MenuModeHybrid,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := BuildMenuMessage(tc.opts); err == nil {
				t.Errorf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestBuildModalView(t *testing.T) {
	longTitle := "THE CYBERNETIC ANSI-BBS MAIN MENU NODE 01" // > 24 chars
	view, err := BuildModalView(MenuOptions{
		Mode:            MenuModeHybrid,
		Title:           longTitle,
		CallbackID:      "bbs_main_menu",
		PrivateMetadata: `{"screen":"main"}`,
		CloseText:       "Disconnect From BBS Node 01", // > 24 chars
		SubmitText:      "Confirm Selected Door Game",  // > 24 chars
		ImageURL:        "https://example.com/banner.png",
		BodyText:        "Welcome caller #1337!",
		Items: []MenuItem{
			{Key: "M", Label: "Message Bases", Selected: true},
			{Key: "G", Label: "Goodbye", Style: ButtonStyleDanger},
		},
	})
	if err != nil {
		t.Fatalf("BuildModalView error: %v", err)
	}
	if view.Type != "modal" {
		t.Errorf("view.Type = %q, want modal", view.Type)
	}
	if slackCharLen(view.Title.Text) > MaxModalTitleChars {
		t.Errorf("modal title exceeded %d chars: %q", MaxModalTitleChars, view.Title.Text)
	}
	if slackCharLen(view.Close.Text) > MaxModalTitleChars {
		t.Errorf("modal close exceeded %d chars: %q", MaxModalTitleChars, view.Close.Text)
	}
	if view.Submit == nil || slackCharLen(view.Submit.Text) > MaxModalTitleChars {
		t.Errorf("modal submit invalid: %#v", view.Submit)
	}
	// Full title should be preserved in an internal HeaderBlock because title was truncated.
	hdr, ok := view.Blocks[0].(HeaderBlock)
	if !ok || hdr.Text.Text != longTitle {
		t.Errorf("expected full title HeaderBlock inside modal when truncated, got %#v", view.Blocks[0])
	}

	// JSON round-trip check.
	data, err := json.Marshal(view)
	if err != nil {
		t.Fatalf("marshal modal view: %v", err)
	}
	var decoded ModalView
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal modal view: %v", err)
	}
	if decoded.Type != "modal" || decoded.CallbackID != "bbs_main_menu" || len(decoded.Blocks) != len(view.Blocks) {
		t.Fatalf("modal round-trip mismatch: %+v", decoded)
	}

	// Modal supports > 50 blocks (up to 100 blocks).
	manyItems := make([]MenuItem, 60)
	for i := range manyItems {
		manyItems[i] = MenuItem{Key: fmt.Sprintf("%d", i+1), Label: "Item"}
	}
	bigModal, err := BuildModalView(MenuOptions{
		Mode:            MenuModeFullScreen,
		Title:           "BIG MODAL",
		ImageURL:        "https://example.com/menu.png",
		ButtonsPerBlock: 1, // 60 actions blocks + 1 image = 61 blocks (>50, <=100)
		Items:           manyItems,
	})
	if err != nil {
		t.Fatalf("expected modal with 61 blocks to succeed (cap=100), got: %v", err)
	}
	if len(bigModal.Blocks) != 61 {
		t.Errorf("expected 61 modal blocks, got %d", len(bigModal.Blocks))
	}
}

func TestValidatorsEnforceHardCaps(t *testing.T) {
	// > 50 blocks in message.
	var tooMany []Block
	for i := 0; i < 51; i++ {
		tooMany = append(tooMany, DividerBlock{})
	}
	if err := ValidateMessagePayload(&MessagePayload{Blocks: tooMany}); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected error for 51 blocks, got %v", err)
	}

	// Header > 150 chars.
	badHdr := HeaderBlock{Text: NewPlainText(strings.Repeat("A", 151), true)}
	if err := ValidateBlocks([]Block{badHdr}, MaxBlocksPerMessage); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected error for 151-char header, got %v", err)
	}

	// Context > 10 elements.
	var ctxElems []ContextElement
	for i := 0; i < 11; i++ {
		ctxElems = append(ctxElems, ContextElement{Type: TextTypeMrkdwn, Text: "x"})
	}
	if err := ValidateBlocks([]Block{ContextBlock{Elements: ctxElems}}, MaxBlocksPerMessage); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected error for 11 context elements, got %v", err)
	}

	// Actions > 25 elements.
	var btns []ButtonElement
	for i := 0; i < 26; i++ {
		btns = append(btns, ButtonElement{Text: NewPlainText("OK", false), ActionID: fmt.Sprintf("a%d", i)})
	}
	if err := ValidateBlocks([]Block{ActionsBlock{Elements: btns}}, MaxBlocksPerMessage); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected error for 26 action buttons, got %v", err)
	}

	// Preformatted > 3000 chars.
	badPre := RichTextBlock{
		Elements: []RichTextElement{
			RichTextPreformatted{
				Elements: []RichTextInline{{Type: InlineTypeText, Text: strings.Repeat("X", 3001)}},
			},
		},
	}
	if err := ValidateBlocks([]Block{badPre}, MaxBlocksPerMessage); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected error for 3001-char preformatted block, got %v", err)
	}

	// Invalid tag color.
	badTag := RichTextBlock{
		Elements: []RichTextElement{
			RichTextSection{
				Elements: []RichTextInline{{Type: InlineTypeTag, Text: "BAD", Color: "magenta"}},
			},
		},
	}
	if err := ValidateBlocks([]Block{badTag}, MaxBlocksPerMessage); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected error for invalid tag color, got %v", err)
	}

	// Modal title > 24 chars.
	badModal := &ModalView{
		Type:   "modal",
		Title:  NewPlainText(strings.Repeat("M", 25), false),
		Blocks: []Block{DividerBlock{}},
	}
	if err := ValidateModalView(badModal); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected error for 25-char modal title, got %v", err)
	}

	// Duplicate block_id & oversized block_id.
	if err := ValidateBlocks([]Block{DividerBlock{BlockID: "dup"}, DividerBlock{BlockID: "dup"}}, MaxBlocksPerMessage); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected duplicate block_id error, got %v", err)
	}
	if err := ValidateBlocks([]Block{DividerBlock{BlockID: strings.Repeat("b", 256)}}, MaxBlocksPerMessage); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected oversized block_id error, got %v", err)
	}

	// ImageBlock mutual exclusivity & missing alt_text.
	if err := ValidateBlocks([]Block{ImageBlock{ImageURL: "https://a.com/1.png", SlackFile: &SlackFile{ID: "F1"}, AltText: "x"}}, MaxBlocksPerMessage); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected mutually exclusive image error, got %v", err)
	}
	if err := ValidateBlocks([]Block{ImageBlock{ImageURL: "https://a.com/1.png"}}, MaxBlocksPerMessage); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected missing alt_text error, got %v", err)
	}

	// SectionBlock caps (>3000 text, >10 fields, empty section).
	if err := ValidateBlocks([]Block{SectionBlock{}}, MaxBlocksPerMessage); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected empty section error, got %v", err)
	}
	if err := ValidateBlocks([]Block{SectionBlock{Text: NewMrkdwn(strings.Repeat("s", 3001))}}, MaxBlocksPerMessage); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected oversized section text error, got %v", err)
	}
	var fields []*TextObject
	for i := 0; i < 11; i++ {
		fields = append(fields, NewMrkdwn("f"))
	}
	if err := ValidateBlocks([]Block{SectionBlock{Fields: fields}}, MaxBlocksPerMessage); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected >10 section fields error, got %v", err)
	}

	// Duplicate action_id across actions blocks.
	if err := ValidateBlocks([]Block{
		ActionsBlock{Elements: []ButtonElement{{Text: NewPlainText("A", false), ActionID: "same"}}},
		ActionsBlock{Elements: []ButtonElement{{Text: NewPlainText("B", false), ActionID: "same"}}},
	}, MaxBlocksPerMessage); !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected duplicate action_id error, got %v", err)
	}

	// Pointer block types validate cleanly when valid.
	validPtrBlocks := []Block{
		&HeaderBlock{Text: NewPlainText("Hdr", true)},
		&SectionBlock{Text: NewMrkdwn("*Sec*")},
		&DividerBlock{},
		&ContextBlock{Elements: []ContextElement{{Type: TextTypeMrkdwn, Text: "ctx"}}},
		&ImageBlock{SlackFile: &SlackFile{ID: "F9"}, AltText: "img"},
		&ActionsBlock{Elements: []ButtonElement{{Text: NewPlainText("[1] Go", true), ActionID: "go_1"}}},
		&RichTextBlock{Elements: []RichTextElement{
			&RichTextSection{Elements: []RichTextInline{{Type: InlineTypeTag, Text: "OK", Color: "green"}}},
			&RichTextPreformatted{Border: intPtr(1), Elements: []RichTextInline{{Type: InlineTypeText, Text: "code"}}},
			&RichTextQuote{Elements: []RichTextInline{{Type: InlineTypeText, Text: "quote"}}},
		}},
	}
	if err := ValidateBlocks(validPtrBlocks, MaxBlocksPerMessage); err != nil {
		t.Fatalf("valid pointer blocks failed validation: %v", err)
	}
}

func TestBlockRoundTripIncludingQuoteAndUnknownBlocks(t *testing.T) {
	rawJSON := `{
		"text": "roundtrip",
		"blocks": [
			{"type": "header", "text": {"type": "plain_text", "text": "Title"}},
			{"type": "section", "text": {"type": "mrkdwn", "text": "*Body*"}},
			{"type": "divider"},
			{"type": "context", "elements": [{"type": "mrkdwn", "text": "footer"}]},
			{"type": "image", "image_url": "https://example.com/a.png", "alt_text": "alt"},
			{"type": "actions", "elements": [{"type": "button", "text": {"type": "plain_text", "text": "Go"}, "action_id": "a1"}]},
			{"type": "rich_text", "elements": [
				{"type": "rich_text_quote", "elements": [{"type": "text", "text": "SysOp says hi"}]},
				{"type": "rich_text_list", "style": "bullet", "elements": []}
			]},
			{"type": "table", "rows": []}
		]
	}`
	var p MessagePayload
	if err := json.Unmarshal([]byte(rawJSON), &p); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if len(p.Blocks) != 8 {
		t.Fatalf("expected 8 blocks, got %d", len(p.Blocks))
	}
	if p.Blocks[7].BlockType() != "table" {
		t.Errorf("unknown block should be preserved as RawBlock with type 'table', got %q", p.Blocks[7].BlockType())
	}
	rt := p.Blocks[6].(RichTextBlock)
	if rt.Elements[0].RichTextElementType() != RichTextTypeQuote {
		t.Errorf("expected rich_text_quote, got %q", rt.Elements[0].RichTextElementType())
	}
	if rt.Elements[1].RichTextElementType() != "rich_text_list" {
		t.Errorf("expected unknown rich_text_list preserved, got %q", rt.Elements[1].RichTextElementType())
	}
	// Re-marshal and check valid JSON.
	out, err := json.Marshal(&p)
	if err != nil {
		t.Fatalf("re-marshal failed: %v", err)
	}
	if !strings.Contains(string(out), `"type":"table"`) || !strings.Contains(string(out), `"type":"rich_text_quote"`) {
		t.Errorf("re-marshaled JSON lost preserved blocks: %s", string(out))
	}
}

func TestBuildCardMessageHugeTruncationAndEmptyCanvas(t *testing.T) {
	// Card body > 50 blocks must cap cleanly to <= 50 blocks including header + context.
	row := strings.Repeat("X", 80)
	var rows []string
	for i := 0; i < 2100; i++ {
		rows = append(rows, row)
	}
	big := strings.Join(rows, "\n")
	payload, warnings, err := BuildCardMessage(nil, big, MessageOptions{
		Title:  "HUGE CARD",
		Footer: "End",
	})
	if err != nil {
		t.Fatalf("BuildCardMessage huge error: %v", err)
	}
	if len(payload.Attachments[0].Blocks) != MaxBlocksPerMessage {
		t.Errorf("expected %d blocks inside attachment, got %d", MaxBlocksPerMessage, len(payload.Attachments[0].Blocks))
	}
	foundTrunc := false
	for _, w := range warnings {
		if strings.Contains(w, "card body truncated") {
			foundTrunc = true
		}
	}
	if !foundTrunc {
		t.Errorf("expected card truncation warning, got %v", warnings)
	}

	// Empty card returns ErrEmptyContent.
	if _, _, err := BuildCardMessage(nil, "   ", MessageOptions{}); !errors.Is(err, ErrEmptyContent) {
		t.Errorf("expected ErrEmptyContent, got %v", err)
	}
}
