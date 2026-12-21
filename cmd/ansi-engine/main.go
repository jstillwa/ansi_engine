package main

import (
	"fmt"
	"io"
	"os"
	"strings"
)

const cliVersion = "0.1.0"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printMainUsage(stderr)
		return exitUsage
	}

	sub := strings.ToLower(strings.TrimSpace(args[0]))
	switch sub {
	case "-h", "--help", "help":
		if len(args) > 1 {
			return run([]string{args[1], "--help"}, stdin, stdout, stderr)
		}
		printMainUsage(stdout)
		return exitOK
	case "-v", "--version", "version":
		fmt.Fprintf(stdout, "ansi-engine %s\n", cliVersion)
		return exitOK
	case "inspect":
		return cmdInspect(args[1:], stdin, stdout, stderr)
	case "render":
		return cmdRender(args[1:], stdin, stdout, stderr)
	case "compose":
		return cmdCompose(args[1:], stdin, stdout, stderr)
	case "menu":
		return cmdMenu(args[1:], stdin, stdout, stderr)
	case "serve-menu":
		return cmdServeMenu(args[1:], stdin, stdout, stderr)
	case "emoji-pack":
		return cmdEmojiPack(args[1:], stdin, stdout, stderr)
	case "send":
		return cmdSend(args[1:], stdin, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "error: unknown command %q\n\n", args[0])
		printMainUsage(stderr)
		return exitUsage
	}
}

func printMainUsage(w io.Writer) {
	fmt.Fprint(w, `ansi-engine — Zero-dependency ANSI/CP437/BBS art engine for Slack & Mattermost

Usage:
  ansi-engine <command> [flags] [args]

Commands:
  inspect <file>     Inspect SAUCE metadata, dimensions, palette, blink/iCE, and platform recommendations
  render <file>      Translate .ans/.ascii/.asc/.nfo/.diz to PNG, GIF, Unicode text, emoji mosaic, or Slack/Mattermost JSON
  compose            Compose styled BBS bulletins with FIGlet banners, color markup, frames, themes, and shadows
  menu               Build interactive CRT BBS menus (ANSI, PNG, text, Slack Block Kit/Modal, Mattermost Post/Update)
  serve-menu         Run a local interactive BBS CRT menu HTTP server (browser demo + Slack & Mattermost webhooks)
  emoji-pack         Generate the 16 crisp IBM VGA custom emoji PNGs (vga_0.png..vga_15.png)
  send <file>        Deliver rendered ANSI art to Slack or Mattermost (supports --dry-run offline plans)
  version            Print ansi-engine version

Run 'ansi-engine <command> --help' for subcommand flags and examples.
`)
}
