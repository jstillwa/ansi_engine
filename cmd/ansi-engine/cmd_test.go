package main

import (
	"bytes"
	"encoding/json"
	"image/color"
	"image/gif"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jstillwa/ansi_engine/pkg/ansi"
	"github.com/jstillwa/ansi_engine/pkg/mattermost"
	"github.com/jstillwa/ansi_engine/pkg/sauce"
	"github.com/jstillwa/ansi_engine/pkg/slack"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func examplePath(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join(repoRoot(t), "examples", name)
}

func runCLI(t *testing.T, stdinData string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(args, strings.NewReader(stdinData), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func runCLIBytes(t *testing.T, stdinData []byte, args ...string) (int, []byte, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(args, bytes.NewReader(stdinData), &stdout, &stderr)
	return code, stdout.Bytes(), stderr.String()
}

func TestMainDispatchAndHelp(t *testing.T) {
	code, _, stderr := runCLI(t, "")
	if code != exitUsage {
		t.Fatalf("expected exit %d with no args, got %d", exitUsage, code)
	}
	if !strings.Contains(stderr, "Usage:") {
		t.Fatalf("expected usage text on stderr, got: %q", stderr)
	}

	code, stdout, _ := runCLI(t, "", "--help")
	if code != exitOK || !strings.Contains(stdout, "serve-menu") {
		t.Fatalf("expected help output, code=%d stdout=%q", code, stdout)
	}

	code, stdout, _ = runCLI(t, "", "version")
	if code != exitOK || !strings.Contains(stdout, "ansi-engine") {
		t.Fatalf("expected version output, code=%d stdout=%q", code, stdout)
	}

	code, _, stderr = runCLI(t, "", "bogus-cmd")
	if code != exitUsage || !strings.Contains(stderr, "unknown command") {
		t.Fatalf("expected unknown command error, code=%d stderr=%q", code, stderr)
	}

	for _, sub := range []string{"inspect", "render", "compose", "menu", "serve-menu", "emoji-pack", "send"} {
		code, _, stderr := runCLI(t, "", sub, "--help")
		if code != exitOK || !strings.Contains(stderr, "Usage:") {
			t.Fatalf("%s --help failed: code=%d stderr=%q", sub, code, stderr)
		}
	}
}

func TestCmdInspectExamples(t *testing.T) {
	// 1. welcome.ans (interspersed positional arg BEFORE --json)
	code, stdout, stderr := runCLI(t, "", "inspect", examplePath(t, "welcome.ans"), "--json")
	if code != exitOK {
		t.Fatalf("inspect welcome.ans failed (%d): %s", code, stderr)
	}
	var rep inspectReport
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("unmarshal inspect JSON: %v\n%s", err, stdout)
	}
	if rep.Width != 80 || rep.Height != 25 {
		t.Errorf("welcome.ans dims = %dx%d, want 80x25", rep.Width, rep.Height)
	}
	if rep.Encoding != "cp437" {
		t.Errorf("encoding = %q, want cp437", rep.Encoding)
	}
	if rep.ICEColors || !rep.HasBlinkingCells {
		t.Errorf("welcome.ans iCE=%v blink=%v, want iCE=false blink=true", rep.ICEColors, rep.HasBlinkingCells)
	}
	if !rep.Sauce.Present || rep.Sauce.Title != "ANSI Engine Welcome Screen" || len(rep.Sauce.Comments) != 2 {
		t.Errorf("unexpected SAUCE report: %+v", rep.Sauce)
	}
	if rep.RecommendedSlack.Mode != "gif" || rep.RecommendedMM.Mode != "gif" {
		t.Errorf("expected gif recommendation for blinking welcome.ans, got slack=%q mm=%q",
			rep.RecommendedSlack.Mode, rep.RecommendedMM.Mode)
	}

	// Human output smoke check
	code, humanOut, stderr := runCLI(t, "", "inspect", examplePath(t, "welcome.ans"))
	if code != exitOK || !strings.Contains(humanOut, "SAUCE 00:") || !strings.Contains(humanOut, "Recommendations:") {
		t.Fatalf("human inspect failed (%d): out=%q err=%q", code, humanOut, stderr)
	}

	// 2. ice_cyber.ans
	code, stdout, stderr = runCLI(t, "", "inspect", "--json", examplePath(t, "ice_cyber.ans"))
	if code != exitOK {
		t.Fatalf("inspect ice_cyber.ans failed (%d): %s", code, stderr)
	}
	var iceRep inspectReport
	if err := json.Unmarshal([]byte(stdout), &iceRep); err != nil {
		t.Fatalf("unmarshal ice JSON: %v", err)
	}
	if !iceRep.ICEColors || iceRep.HasBlinkingCells || !iceRep.Sauce.NonBlinkICE {
		t.Errorf("expected iCE=true blink=false SAUCE NonBlink=true, got %+v", iceRep)
	}
	if iceRep.RecommendedSlack.Mode != "image" || iceRep.RecommendedMM.Mode != "image" {
		t.Errorf("expected image recommendation for iCE art, got slack=%q mm=%q",
			iceRep.RecommendedSlack.Mode, iceRep.RecommendedMM.Mode)
	}

	// 3. file_id.diz
	code, stdout, stderr = runCLI(t, "", "inspect", examplePath(t, "file_id.diz"), "--json")
	if code != exitOK {
		t.Fatalf("inspect file_id.diz failed (%d): %s", code, stderr)
	}
	var dizRep inspectReport
	if err := json.Unmarshal([]byte(stdout), &dizRep); err != nil {
		t.Fatalf("unmarshal diz JSON: %v", err)
	}
	if dizRep.Width != 45 || dizRep.Height != 10 {
		t.Errorf("file_id.diz dims = %dx%d, want 45x10", dizRep.Width, dizRep.Height)
	}
	if dizRep.Sauce.Present {
		t.Errorf("file_id.diz should not have SAUCE")
	}
	if dizRep.RecommendedMM.Mode != "card" {
		t.Errorf("expected mattermost card recommendation for file_id.diz, got %q", dizRep.RecommendedMM.Mode)
	}

	// 4. Error handling
	if code, _, _ := runCLI(t, "", "inspect"); code != exitUsage {
		t.Errorf("expected exitUsage for missing arg, got %d", code)
	}
	if code, _, _ := runCLI(t, "", "inspect", filepath.Join(t.TempDir(), "missing.ans")); code != exitErr {
		t.Errorf("expected exitErr for missing file, got %d", code)
	}
}

func TestCmdRenderAllFormats(t *testing.T) {
	tmp := t.TempDir()
	welcome := examplePath(t, "welcome.ans")
	ice := examplePath(t, "ice_cyber.ans")
	diz := examplePath(t, "file_id.diz")

	// 1. PNG with --padding 0 and --9px and --scale 1
	pngOut := filepath.Join(tmp, "out.png")
	code, _, stderr := runCLI(t, "", "render", welcome,
		"--format", "png", "--font", "vga8x16", "--9px", "--scale", "1", "--padding", "0", "--out", pngOut)
	if code != exitOK {
		t.Fatalf("render png failed (%d): %s", code, stderr)
	}
	pngBytes, err := os.ReadFile(pngOut)
	if err != nil {
		t.Fatalf("read rendered png: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}
	// 80 cols * 9px = 720, 25 rows * 16px = 400, 0 padding!
	if img.Bounds().Dx() != 720 || img.Bounds().Dy() != 400 {
		t.Errorf("PNG size = %dx%d, want 720x400", img.Bounds().Dx(), img.Bounds().Dy())
	}

	// 2. GIF blink (auto on welcome.ans)
	blinkOut := filepath.Join(tmp, "blink.gif")
	code, _, stderr = runCLI(t, "", "render", welcome, "--format", "gif", "--animate", "auto", "--blink-ms", "450", "--out", blinkOut)
	if code != exitOK {
		t.Fatalf("render blink gif failed (%d): %s", code, stderr)
	}
	gifBytes, err := os.ReadFile(blinkOut)
	if err != nil {
		t.Fatalf("read blink gif: %v", err)
	}
	g, err := gif.DecodeAll(bytes.NewReader(gifBytes))
	if err != nil {
		t.Fatalf("decode blink gif: %v", err)
	}
	if len(g.Image) != 2 {
		t.Errorf("blink gif frames = %d, want 2", len(g.Image))
	}

	// 3. GIF baud (on ice_cyber.ans)
	baudOut := filepath.Join(tmp, "baud.gif")
	code, _, stderr = runCLI(t, "", "render", ice,
		"--format", "gif", "--animate", "baud", "--baud", "57600", "--scale", "1",
		"--delay-cs", "4", "--hold-cs", "150", "--max-frames", "20", "--loop", "-1", "--out", baudOut)
	if code != exitOK {
		t.Fatalf("render baud gif failed (%d): %s", code, stderr)
	}
	baudBytes, err := os.ReadFile(baudOut)
	if err != nil {
		t.Fatalf("read baud gif: %v", err)
	}
	bg, err := gif.DecodeAll(bytes.NewReader(baudBytes))
	if err != nil {
		t.Fatalf("decode baud gif: %v", err)
	}
	if len(bg.Image) < 2 || bg.LoopCount != -1 {
		t.Errorf("baud gif frames=%d loop=%d, want >=2 frames & loop=-1", len(bg.Image), bg.LoopCount)
	}

	// 4. Unicode text
	code, textOut, _ := runCLI(t, "", "render", diz, "--format", "text")
	if code != exitOK {
		t.Fatalf("render text failed (%d)", code)
	}
	if strings.ContainsRune(textOut, '\x1b') || !strings.Contains(textOut, "ANSI_ENGINE") || !strings.Contains(textOut, "╔") {
		t.Errorf("unexpected text render output: %q", textOut)
	}

	// 5. Mosaic (unicode + vga-emoji)
	code, mosOut, _ := runCLI(t, "", "render", ice, "--format", "mosaic", "--mosaic-mode", "vga-emoji", "--max-cols", "12", "--emoji-prefix", "dos_", "--no-aspect")
	if code != exitOK || !strings.Contains(mosOut, ":dos_") {
		t.Fatalf("render mosaic vga-emoji failed (%d): %q", code, mosOut)
	}

	// 6. Slack format (image + --media-out, card, text)
	slackMedia := filepath.Join(tmp, "slack_art.png")
	code, slackJSON, _ := runCLI(t, "", "render", ice, "--format", "slack", "--mode", "image", "--channel", "C123", "--media-out", slackMedia)
	if code != exitOK {
		t.Fatalf("render slack image failed (%d)", code)
	}
	var slackPlan slack.DryRunPlan
	if err := json.Unmarshal([]byte(slackJSON), &slackPlan); err != nil {
		t.Fatalf("unmarshal slack plan: %v\n%s", err, slackJSON)
	}
	if slackPlan.Mode != "upload_and_share" || len(slackPlan.Steps) != 3 {
		t.Errorf("unexpected slack upload plan: mode=%q steps=%d", slackPlan.Mode, len(slackPlan.Steps))
	}
	if _, err := os.Stat(slackMedia); err != nil {
		t.Errorf("expected --media-out PNG to be written: %v", err)
	}

	code, cardJSON, _ := runCLI(t, "", "render", diz, "--format", "slack", "--mode", "card", "--channel", "C123")
	if code != exitOK {
		t.Fatalf("render slack card failed (%d)", code)
	}
	var slackCard slack.MessagePayload
	if err := json.Unmarshal([]byte(cardJSON), &slackCard); err != nil {
		t.Fatalf("unmarshal slack card: %v", err)
	}
	if len(slackCard.Attachments) != 1 || slackCard.Attachments[0].Color == "" {
		t.Errorf("expected styled attachment in slack card: %+v", slackCard)
	}

	// 7. Mattermost format (image + --media-out, card, text, katex)
	mmMedia := filepath.Join(tmp, "mm_art.png")
	code, mmJSON, _ := runCLI(t, "", "render", ice, "--format", "mattermost", "--mode", "image", "--channel", "ch1", "--media-out", mmMedia)
	if code != exitOK {
		t.Fatalf("render mattermost image failed (%d)", code)
	}
	var mmPlan mattermost.DryRunPlan
	if err := json.Unmarshal([]byte(mmJSON), &mmPlan); err != nil {
		t.Fatalf("unmarshal mattermost plan: %v", err)
	}
	if len(mmPlan.Steps) != 2 || mmPlan.Media == nil || mmPlan.Media.Format != "png" {
		t.Errorf("unexpected mattermost plan: %+v", mmPlan)
	}
	if _, err := os.Stat(mmMedia); err != nil {
		t.Errorf("expected mattermost --media-out PNG to be written: %v", err)
	}

	code, katexJSON, katexStderr := runCLI(t, "", "render", diz, "--format", "mattermost", "--mode", "katex")
	if code != exitOK {
		t.Fatalf("render mattermost katex failed (%d): %s", code, katexStderr)
	}
	var katexPost mattermost.PostPayload
	if err := json.Unmarshal([]byte(katexJSON), &katexPost); err != nil {
		t.Fatalf("unmarshal katex post: %v", err)
	}
	if !strings.Contains(katexPost.Message, "```latex\n") || !strings.Contains(katexStderr, "EnableLatex") {
		t.Errorf("expected ```latex block & EnableLatex warning; msg=%q stderr=%q", katexPost.Message, katexStderr)
	}

	// 8. Error: katex on slack
	if code, _, _ := runCLI(t, "", "render", diz, "--format", "slack", "--mode", "katex"); code != exitUsage {
		t.Errorf("expected exitUsage for slack --mode katex, got %d", code)
	}
}

func TestCmdCompose(t *testing.T) {
	tmp := t.TempDir()

	// 1. Compose .ans reading --body from stdin with fields, banner, shadow, theme
	ansOut := filepath.Join(tmp, "bulletin.ans")
	code, _, stderr := runCLI(t, "|14Maintenance window|07 tonight at |1102:00 UTC|07.\nPlease log off cleanly.",
		"compose",
		"--title", "SYSOP BULLETIN",
		"--banner", "NOTICE",
		"--banner-font", "small",
		"--body", "-",
		"--field", "Node=01 / 14400 bps",
		"--field", "SysOp=Alice",
		"--frame", "double",
		"--shadow",
		"--theme", "cyber",
		"--width", "60",
		"--footer", "CYBERNET BBS",
		"--author", "Alice",
		"--group", "CYBER",
		"--format", "ans",
		"--out", ansOut,
	)
	if code != exitOK {
		t.Fatalf("compose ans failed (%d): %s", code, stderr)
	}
	raw, err := os.ReadFile(ansOut)
	if err != nil {
		t.Fatalf("read composed ans: %v", err)
	}
	rec, _, err := sauce.Parse(raw)
	if err != nil || rec == nil || rec.Author != "Alice" || rec.Group != "CYBER" || rec.Width() != 60 {
		t.Fatalf("expected valid SAUCE on composed .ans, got rec=%+v err=%v", rec, err)
	}

	// 2. Compose blink GIF via --blink + high-BG pipe code |28
	blinkCode, blinkBytes, blinkErr := runCLIBytes(t, nil,
		"compose",
		"--title", "ALERT",
		"--body", "|28|15[ LIVE ALERT ]|07 System rebooting!",
		"--blink",
		"--theme", "amber",
		"--width", "48",
		"--format", "gif",
		"--animate", "auto",
		"--scale", "1",
	)
	if blinkCode != exitOK {
		t.Fatalf("compose blink gif failed (%d): %s", blinkCode, blinkErr)
	}
	g, err := gif.DecodeAll(bytes.NewReader(blinkBytes))
	if err != nil || len(g.Image) != 2 {
		t.Fatalf("expected 2-frame blink GIF from compose, err=%v frames=%d", err, len(g.Image))
	}

	// 3. Compose baud GIF
	baudCode, baudBytes, baudErr := runCLIBytes(t, nil,
		"compose",
		"--title", "BAUD TEST",
		"--body", "Dialing in at 14400 bps...",
		"--theme", "green-crt",
		"--width", "44",
		"--format", "gif",
		"--animate", "baud",
		"--baud", "28800",
		"--max-frames", "12",
		"--scale", "1",
	)
	if baudCode != exitOK {
		t.Fatalf("compose baud gif failed (%d): %s", baudCode, baudErr)
	}
	if _, err := gif.DecodeAll(bytes.NewReader(baudBytes)); err != nil {
		t.Fatalf("invalid baud gif from compose: %v", err)
	}

	// 4. Compose Slack & Mattermost JSON
	code, mmCardOut, stderr := runCLI(t, "",
		"compose", "--title", "STATUS", "--body", "All nodes online.",
		"--width", "44", "--format", "mattermost", "--mode", "card")
	if code != exitOK || !strings.Contains(mmCardOut, "```ascii") {
		t.Fatalf("compose mattermost card failed (%d): out=%q err=%q", code, mmCardOut, stderr)
	}

	// 5. Invalid --field returns exitUsage
	if code, _, _ := runCLI(t, "", "compose", "--field", "MissingEquals"); code != exitUsage {
		t.Errorf("expected exitUsage for bad --field, got %d", code)
	}
}

func TestCmdMenu(t *testing.T) {
	specPath := examplePath(t, "bbs_menu.json")

	// 1. Slack full-screen menu from spec
	code, slackOut, stderr := runCLI(t, "",
		"menu", "--spec", specPath, "--screen", "main", "--selected", "1",
		"--image-url", "https://bbs.example.com/menu.png?screen=main&selected=1",
		"--format", "slack",
	)
	if code != exitOK {
		t.Fatalf("menu slack failed (%d): %s", code, stderr)
	}
	var msg slack.MessagePayload
	if err := json.Unmarshal([]byte(slackOut), &msg); err != nil {
		t.Fatalf("unmarshal slack menu: %v", err)
	}
	if err := slack.ValidateMessagePayload(&msg); err != nil {
		t.Fatalf("invalid slack menu payload: %v", err)
	}

	// 2. Slack ModalView via --modal
	code, modalOut, stderr := runCLI(t, "",
		"menu", "--spec", specPath, "--screen", "doors", "--mode", "hybrid", "--modal", "--format", "slack",
	)
	if code != exitOK {
		t.Fatalf("menu slack --modal failed (%d): %s", code, stderr)
	}
	var mv slack.ModalView
	if err := json.Unmarshal([]byte(modalOut), &mv); err != nil {
		t.Fatalf("unmarshal modal view: %v\n%s", err, modalOut)
	}
	if err := slack.ValidateModalView(&mv); err != nil {
		t.Fatalf("invalid slack modal view: %v", err)
	}

	// 3. Mattermost ActionUpdateResponse via --action-update
	code, mmUpdOut, stderr := runCLI(t, "",
		"menu", "--spec", specPath, "--screen", "sysop",
		"--image-url", "https://bbs.example.com/menu.png?screen=sysop&selected=0",
		"--integration-url", "https://bbs.example.com/mattermost/actions",
		"--action-update", "--format", "mattermost",
	)
	if code != exitOK {
		t.Fatalf("menu mattermost --action-update failed (%d): %s", code, stderr)
	}
	var upd mattermost.ActionUpdateResponse
	if err := json.Unmarshal([]byte(mmUpdOut), &upd); err != nil {
		t.Fatalf("unmarshal ActionUpdateResponse: %v", err)
	}
	if upd.Update == nil || upd.Update.Props == nil || len(upd.Update.Props.Attachments) != 1 {
		t.Fatalf("expected update.props.attachments[0], got %+v", upd)
	}
	if len(upd.Update.Props.Attachments[0].Actions) != 5 {
		t.Errorf("sysop actions = %d, want 5", len(upd.Update.Props.Attachments[0].Actions))
	}

	// 4. Flag-driven menu rendered to PNG
	pngCode, pngBytes, pngErr := runCLIBytes(t, nil,
		"menu",
		"--title", "QUICK BBS",
		"--subtitle", "|14FAST CLI MENU",
		"--item", "M:Messages:Read echoes",
		"--item", "F:Files:Browse archives",
		"--selected", "0",
		"--columns", "1",
		"--width", "54",
		"--theme", "green-crt",
		"--frame", "single",
		"--shadow",
		"--format", "png",
		"--scale", "1",
	)
	if pngCode != exitOK {
		t.Fatalf("flag menu png failed (%d): %s", pngCode, pngErr)
	}
	if _, err := png.Decode(bytes.NewReader(pngBytes)); err != nil {
		t.Fatalf("decode flag menu png: %v", err)
	}

	// 5. All 5 showcase screens render full unclipped labels & descriptions
	tree, err := loadMenuTree(specPath)
	if err != nil {
		t.Fatalf("load bbs_menu.json: %v", err)
	}
	for _, sid := range tree.screenIDs() {
		_, scr, err := tree.resolveScreen(sid)
		if err != nil {
			t.Fatalf("resolveScreen(%q): %v", sid, err)
		}
		code, txtOut, stderr := runCLI(t, "", "menu", "--spec", specPath, "--screen", sid, "--format", "text")
		if code != exitOK {
			t.Fatalf("menu text screen %q failed (%d): %s", sid, code, stderr)
		}
		for _, it := range scr.Items {
			if !strings.Contains(txtOut, it.Label) {
				t.Errorf("screen %q clipped item label %q:\n%s", sid, it.Label, txtOut)
			}
			if it.Description != "" && !strings.Contains(txtOut, it.Description) {
				t.Errorf("screen %q clipped item description %q:\n%s", sid, it.Description, txtOut)
			}
		}
	}

	// 6. Missing spec and flags -> exitUsage
	if code, _, _ := runCLI(t, "", "menu"); code != exitUsage {
		t.Errorf("expected exitUsage for empty menu args, got %d", code)
	}
}

func TestCmdEmojiPack(t *testing.T) {
	outDir := filepath.Join(t.TempDir(), "vga_pack")
	code, stdout, stderr := runCLI(t, "", "emoji-pack", "--out", outDir, "--size", "64", "--prefix", "bbs_")
	if code != exitOK {
		t.Fatalf("emoji-pack failed (%d): %s", code, stderr)
	}
	if !strings.Contains(stdout, ":bbs_6:") || !strings.Contains(stdout, "#AA5500") {
		t.Errorf("expected summary listing :bbs_6: #AA5500, got:\n%s", stdout)
	}

	for i := 0; i < 16; i++ {
		p := filepath.Join(outDir, filepath.FromSlash("bbs_"+strconvItoa(i)+".png"))
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("missing %s: %v", p, err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("decode %s: %v", p, err)
		}
		if img.Bounds().Dx() != 64 || img.Bounds().Dy() != 64 {
			t.Errorf("%s dims = %dx%d, want 64x64", p, img.Bounds().Dx(), img.Bounds().Dy())
		}
		got := color.RGBAModel.Convert(img.At(0, 0)).(color.RGBA)
		want := ansi.VGAPalette[i]
		if got.R != want[0] || got.G != want[1] || got.B != want[2] || got.A != 0xFF {
			t.Errorf("%s color = %+v, want %v", p, got, want)
		}
	}

	if code, _, _ := runCLI(t, "", "emoji-pack"); code != exitUsage {
		t.Errorf("expected exitUsage without --out, got %d", code)
	}
}

func strconvItoa(i int) string {
	return string(bytes.TrimSpace(mustMarshalInt(i)))
}

func mustMarshalInt(i int) []byte {
	b, _ := json.Marshal(i)
	return b
}

func TestCmdSendDryRunAndLiveMocks(t *testing.T) {
	tmp := t.TempDir()
	welcome := examplePath(t, "welcome.ans")
	diz := examplePath(t, "file_id.diz")

	// Clear env vars to guarantee deterministic dry-run tests.
	t.Setenv("SLACK_BOT_TOKEN", "")
	t.Setenv("SLACK_WEBHOOK_URL", "")
	t.Setenv("SLACK_API_BASE_URL", "")
	t.Setenv("MATTERMOST_URL", "")
	t.Setenv("MATTERMOST_TOKEN", "")
	t.Setenv("MATTERMOST_WEBHOOK_URL", "")

	// 1. Slack dry-run (blink GIF + companion --snippet + --media-out + --auto-join)
	gifOut := filepath.Join(tmp, "dry_welcome.gif")
	code, stdout, stderr := runCLI(t, "",
		"send", welcome,
		"--platform", "slack",
		"--channel", "C999",
		"--mode", "auto",
		"--snippet",
		"--auto-join",
		"--media-out", gifOut,
		"--dry-run",
	)
	if code != exitOK {
		t.Fatalf("slack dry-run failed (%d): %s", code, stderr)
	}
	var slackPlan slack.DryRunPlan
	if err := json.Unmarshal([]byte(stdout), &slackPlan); err != nil {
		t.Fatalf("unmarshal slack dry-run plan: %v\n%s", err, stdout)
	}
	// Primary GIF (2 steps) + companion snippet (2 steps) + completeUploadExternal (1 step) = 5 steps
	if slackPlan.Mode != "upload_and_share" || len(slackPlan.Steps) != 5 {
		t.Errorf("expected 5 steps with companion snippet, got mode=%q steps=%d", slackPlan.Mode, len(slackPlan.Steps))
	}
	if _, err := os.Stat(gifOut); err != nil {
		t.Errorf("expected --media-out GIF to exist: %v", err)
	}

	// 2. Mattermost dry-run (image + --media-out)
	mmOut := filepath.Join(tmp, "dry_mm.png")
	code, stdout, stderr = runCLI(t, "",
		"send", welcome,
		"--platform", "mattermost",
		"--channel", "ch999",
		"--mode", "image",
		"--media-out", mmOut,
		"--dry-run",
	)
	if code != exitOK {
		t.Fatalf("mattermost dry-run failed (%d): %s", code, stderr)
	}
	var mmPlan mattermost.DryRunPlan
	if err := json.Unmarshal([]byte(stdout), &mmPlan); err != nil {
		t.Fatalf("unmarshal mm dry-run plan: %v", err)
	}
	if len(mmPlan.Steps) != 2 || mmPlan.TotalPosts != 1 {
		t.Errorf("expected 2 steps & 1 post in mm media plan, got %+v", mmPlan)
	}

	// 3. Live Slack 3-step upload with not_in_channel + --auto-join mock
	var completeAttempts atomic.Int32
	var joined atomic.Bool
	var mockSlack *httptest.Server
	mockSlack = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/files.getUploadURLExternal":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"upload_url":"` + mockSlack.URL + `/upload-bin","file_id":"F12345"}`))
		case "/upload-bin":
			_, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("OK"))
		case "/conversations.join":
			joined.Store(true)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/files.completeUploadExternal":
			body, _ := io.ReadAll(r.Body)
			if strings.Contains(string(body), `"initial_comment"`) {
				t.Errorf("Slack invariant violated: initial_comment sent alongside blocks: %s", body)
			}
			if completeAttempts.Add(1) == 1 {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"ok":false,"error":"not_in_channel"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"files":[{"id":"F12345","title":"ANSI Engine Welcome Screen"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockSlack.Close()

	t.Setenv("SLACK_BOT_TOKEN", "xoxb-test-token")
	t.Setenv("SLACK_API_BASE_URL", mockSlack.URL)

	code, stdout, stderr = runCLI(t, "",
		"send", welcome, "--platform", "slack", "--channel", "C123",
		"--mode", "image", "--scale", "1", "--auto-join",
	)
	if code != exitOK {
		t.Fatalf("live slack upload failed (%d): %s", code, stderr)
	}
	if !joined.Load() {
		t.Errorf("expected conversations.join to be called on not_in_channel")
	}
	if !strings.Contains(stdout, `"file_id": "F12345"`) {
		t.Errorf("unexpected Slack UploadResult output: %s", stdout)
	}

	// 4. Live Mattermost UploadAndPost mock
	var uploadedFile atomic.Bool
	var createdPost atomic.Bool
	mockMM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v4/files":
			uploadedFile.Store(true)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"file_infos":[{"id":"mmfile1","name":"file_id.png"}]}`))
		case "/api/v4/posts":
			createdPost.Store(true)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"mmpost1","channel_id":"ch1","file_ids":["mmfile1"]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockMM.Close()

	t.Setenv("MATTERMOST_URL", mockMM.URL)
	t.Setenv("MATTERMOST_TOKEN", "mm-test-token")

	code, stdout, stderr = runCLI(t, "",
		"send", diz, "--platform", "mattermost", "--channel", "ch1",
		"--mode", "image", "--scale", "1",
	)
	if code != exitOK {
		t.Fatalf("live mattermost upload failed (%d): %s", code, stderr)
	}
	if !uploadedFile.Load() || !createdPost.Load() || !strings.Contains(stdout, `"id": "mmpost1"`) {
		t.Fatalf("unexpected mattermost live result: uploaded=%v posted=%v out=%s", uploadedFile.Load(), createdPost.Load(), stdout)
	}

	// 5. Live Slack & Mattermost Incoming Webhook delivery mocks
	var slackWHHit atomic.Bool
	slackWH := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slackWHHit.Store(true)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer slackWH.Close()

	t.Setenv("SLACK_BOT_TOKEN", "")
	t.Setenv("SLACK_WEBHOOK_URL", slackWH.URL)
	code, stdout, stderr = runCLI(t, "", "send", diz, "--platform", "slack", "--mode", "card")
	if code != exitOK || !slackWHHit.Load() || !strings.Contains(stdout, `"webhook"`) {
		t.Fatalf("slack webhook send failed (%d): hit=%v out=%s err=%s", code, slackWHHit.Load(), stdout, stderr)
	}
	// Image mode with webhook-only returns helpful error
	if code, _, stderr := runCLI(t, "", "send", diz, "--platform", "slack", "--mode", "image"); code != exitErr || !strings.Contains(stderr, "SLACK_BOT_TOKEN") {
		t.Errorf("expected SLACK_BOT_TOKEN guidance on webhook image upload, code=%d err=%q", code, stderr)
	}

	var mmWHHit atomic.Bool
	mmWH := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mmWHHit.Store(true)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer mmWH.Close()

	t.Setenv("MATTERMOST_URL", "")
	t.Setenv("MATTERMOST_TOKEN", "")
	t.Setenv("MATTERMOST_WEBHOOK_URL", mmWH.URL)
	code, stdout, stderr = runCLI(t, "", "send", diz, "--platform", "mattermost", "--mode", "katex")
	if code != exitOK || !mmWHHit.Load() || !strings.Contains(stdout, `"webhook"`) {
		t.Fatalf("mattermost webhook katex send failed (%d): hit=%v out=%s err=%s", code, mmWHHit.Load(), stdout, stderr)
	}

	// 6. Stdin '-' support on inspect and render
	code, stdout, stderr = runCLI(t, "\x1b[1;36mHELLO\x1b[0m\r\n", "inspect", "-", "--json")
	if code != exitOK || !strings.Contains(stdout, `"file": "stdin"`) {
		t.Fatalf("inspect stdin failed (%d): out=%q err=%q", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI(t, "\x1b[1;36mHELLO\x1b[0m\r\n", "render", "-", "--format", "text")
	if code != exitOK || strings.TrimSpace(stdout) != "HELLO" {
		t.Fatalf("render stdin failed (%d): out=%q err=%q", code, stdout, stderr)
	}

	// 7. Validation errors
	if code, _, _ := runCLI(t, "", "send", diz); code != exitUsage {
		t.Errorf("expected exitUsage when --platform omitted, got %d", code)
	}
	if code, _, _ := runCLI(t, "", "send", diz, "--platform", "slack", "--mode", "gif", "--animate", "none", "--dry-run"); code != exitUsage {
		t.Errorf("expected exitUsage for --mode gif + --animate none, got %d", code)
	}
}
