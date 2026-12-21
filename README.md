# `ansi_engine`

`ansi_engine` is a Go library and CLI tool with zero external dependencies. It parses, composes, renders, and sends ANSI (`.ans`), CP437, SAUCE 00.5, and ASCII (`.asc`, `.nfo`, `.diz`) art to Slack and Mattermost. It also builds BBS bulletins and interactive CRT menus.

The engine uses only the Go standard library. It embeds IBM VGA (`8x16`, `8x8`, and 9-pixel LGE), Amiga Topaz 2+, and FIGlet v2 fonts. It requires no CGO and no ImageMagick.

---

## Visual Gallery

`ansi-engine` renders every image and animation below using its embedded bitmap and FIGlet fonts.

| 2x IBM VGA PNG (`examples/welcome.ans`) | 4:3 CRT Aspect and Scanlines (`--aspect legacy --scanlines`) |
|---|---|
| ![2x IBM VGA render of welcome.ans](docs/images/welcome.png) | ![4:3 CRT scanline render of welcome.ans](docs/images/welcome_crt.png) |

| 2-Frame VGA Blink GIF (`--animate blink`) | 14,400 bps Dial-Up Draw-In GIF (`--animate baud`) |
|---|---|
| ![Animated 2-frame VGA blink GIF of welcome.ans](docs/images/welcome_blink.gif) | ![Animated 14,400 bps dial-up draw-in GIF of welcome.ans](docs/images/welcome_baud.gif) |

| 2x iCE-Color Art (`examples/ice_cyber.ans`) | Composed BBS Bulletin (`ansi-engine compose`) |
|---|---|
| ![2x iCE-color PNG of ice_cyber.ans](docs/images/ice_cyber.png) | ![Composed BBS bulletin PNG with FIGlet banner and drop shadow](docs/images/bulletin.png) |

### Interactive CRT BBS Menu (`ansi-engine menu` and `serve-menu`)

![Interactive CYBERNET BBS CRT main menu PNG with lightbar highlight](docs/images/menu_main.png)

---

## ASCII and Text-Only BBS Examples

`ansi_engine` converts monochrome CP437 and ISO-8859-1 ASCII art into bitmap PNGs or UTF-8 text blocks.

### Rendered ASCII PNGs

| 45x10 CP437 `FILE_ID.DIZ` (`examples/file_id.diz`) | 72x23 Amiga Topaz 2+ (`examples/amiga_banner.asc`) |
|---|---|
| ![2x IBM VGA PNG of file_id.diz](docs/images/file_id_diz.png) | ![2x Amiga Topaz 2+ PNG of amiga_banner.asc](docs/images/amiga_banner.png) |

#### 74x38 CP437 `.nfo` Release Card (`examples/bbs_nfo.nfo`)

![2x IBM VGA PNG of bbs_nfo.nfo](docs/images/bbs_nfo.png)

### Verbatim Unicode Text Output (`--format text`)

Use `--format text` for UTF-8 art inside Slack `rich_text_preformatted` blocks or Mattermost ```` ```ascii ```` fences.

Convert `examples/file_id.diz` to UTF-8 text.

```bash
./ansi-engine render examples/file_id.diz --format text
```

```text
╔═══▓▒░ ANSI_ENGINE v0.1.0 // GO CLI ░▒▓════╗
║   Zero-Dep CP437 / ANSI / SAUCE Engine    ║
╠═══════════════════════════════════════════╣
║ » 2x Crisp IBM VGA & Amiga Topaz PNGs     ║
║ » 2-Frame Blink & Dial-Up Baud-Rate GIFs  ║
║ » Slack Block Kit & Mattermost BBS Cards  ║
║ » Interactive CRT BBS Menu HTTP Server    ║
║ » 16-Color VGA Emoji Mosaic Generator     ║
╠═══════════════════════════════════════════╣
╚══[ ANSI_ENGINE ]═══[ 45x10 CP437 DIZ ]════╝
```

Compose a 44-column BBS bulletin with a drop shadow in UTF-8 text. This width fits mobile screens without wrapping.

```bash
./ansi-engine compose \
  --title "ANSI_ENGINE // NODE 01" \
  --banner "BBS" \
  --banner-font small \
  --frame double \
  --shadow \
  --width 44 \
  --body "Mobile-safe 44-col CP437 card for Slack & Mattermost webhooks." \
  --field "Mode=BBS Text Card" \
  --field "Charset=CP437 Unicode" \
  --footer "28800 BPS · CP437" \
  --format text
```

```text
╔══[ ANSI_ENGINE // NODE 01 ]════════════╗
║              ___ ___ ___               ║▒▒
║             | _ ) _ ) __|              ║▒▒
║             | _ \ _ \__ \              ║▒▒
║             |___/___/___/              ║▒▒
╠════════════════════════════════════════╣▒▒
║ Mobile-safe 44-col CP437 card for      ║▒▒
║ Slack & Mattermost webhooks.           ║▒▒
║                                        ║▒▒
╠════════════════════════════════════════╣▒▒
║ Mode    : BBS Text Card                ║▒▒
║ Charset : CP437 Unicode                ║▒▒
╚═════════[ 28800 BPS · CP437 ]══════════╝▒▒
  ▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒
```

---

## Slack and Mattermost Capabilities

Slack and Mattermost do not parse raw ANSI escape codes (`\x1b[...m`). Raw codes appear as broken text such as `[1;36m`. Both clients also render code blocks with `1.47x` to `1.5x` line height. That spacing splits CP437 block and box characters (`░▒▓█▄▀╔═╗║`) into horizontal stripes.

`ansi_engine` selects an output format from each file's color, blink flags, and width. It enforces platform limits before sending.

| Feature | Slack | Mattermost | `ansi_engine` Behavior |
|---|---|---|---|
| **Static Color `.ans` and 80-Col Art** | Inline previews support `< 25,000 px` per side and `< 45 MP` total | `SingleImageView` shows `700x350` inline and opens a 1:1 lightbox on click. PNGs `<= 1920 px` wide stay lossless | Renders a 2x nearest-neighbor indexed PNG on a `#000000` bezel so bright VGA colors stay visible in Light Mode |
| **VGA Blink and Dial-Up Draw-In** | Inline GIFs autoplay across desktop, web, and mobile. Browsers clamp delays `< 20 ms` to `100 ms` | Serves animated GIFs inline up to `w * h * frames <= 33,177,600` (`MaxImageResolution`) | Builds 2-frame blink GIFs for non-iCE blink cells. Builds baud-rate GIFs with `>= 2 cs` delays inside the `33,177,600` budget |
| **WebP and SVG** | `slack_file` image blocks accept PNG, JPG, and GIF only | Static WebP converts to lossy JPEG. Animated WebP degrades to a download link. SVG is off by default | Emits lossless PNG and budget-checked GIF only. Rejects WebP before upload to Mattermost |
| **File Upload API** | Slack retired `files.upload` in Nov 2025. `initial_comment` drops `blocks`. Bots must join the target channel | `POST /api/v4/files` (multipart) followed by `POST /api/v4/posts` (`file_ids: [id]`) | Runs Slack's 3-step external upload flow, omits `initial_comment` when `blocks` exist, and supports `--auto-join` and `--snippet` (`<= 1 MiB`) |
| **Unicode Text and BBS Cards** | Mobile wraps past ~44 columns and thread panes wrap past ~60 columns. `mrkdwn` needs HTML escaping and breaks on triple backticks | Safe post cap is `16,383` runes. Bare ```` ``` ```` wraps and triggers Markdown checks. ```` ```text ```` adds line numbers | Slack uses `rich_text_preformatted` (`<= 3,000` chars/block) plus VGA-colored `attachments[].color` and `tag` pills. Mattermost uses ```` ```ascii ```` and splits on line breaks |
| **Colored Text Banners** | Block Kit has no text color property. Emoji mosaics use Unicode squares or 16 custom VGA emojis | Opt-in KaTeX uses ```` ```latex ```` when `ServiceSettings.EnableLatex=true`. Mobile RaTeX clips to 2 lines | Provides `--format mosaic` (`unicode` or `vga-emoji`), `emoji-pack` (16 VGA PNGs), and opt-in Mattermost `--mode katex` |
| **Interactive BBS Menus** | Block Kit `image` and `actions` buttons (`<= 25` per row) plus `ModalView` (`<= 24`-char title, `<= 100` blocks) | Attachment `image_url` and `actions` with in-place redraw (`{"update":{"props":{"attachments":[...]}}}`) | `ansi-engine menu` and `serve-menu` support Full-Screen CRT PNG and Hybrid modes on both platforms |

Read [Slack Setup](docs/slack-setup.md), [Mattermost Setup](docs/mattermost-setup.md), and [Interactive BBS Menus](docs/interactive-menus.md) for setup steps. Primary source notes live in [docs/research/slack.md](docs/research/slack.md), [docs/research/mattermost.md](docs/research/mattermost.md), and [docs/research/ansi-formats.md](docs/research/ansi-formats.md).

---

## Install, Build, and Test

Build the CLI binary with Go 1.22 or later.

```bash
go build ./cmd/ansi-engine
```

Run static checks and tests with the race detector.

```bash
go vet ./...
go test -race -count=1 ./...
```

---

## Quickstart Examples

File commands accept `-` as `<file>` to read from `stdin`. Pass flags before or after `<file>`. Commands exit `0` on success or non-zero with error details on `stderr`.

### 1. `inspect`: Read SAUCE Metadata, Palette, and Mode Recommendations

```bash
./ansi-engine inspect examples/welcome.ans
./ansi-engine inspect examples/ice_cyber.ans --json
./ansi-engine inspect examples/file_id.diz
```

`inspect` prints SAUCE 00.5 metadata (`Title`, `Author`, `Group`, `Date`, `Font`, `Flags`, and `COMNT`). It shows cell and pixel sizes, detected encoding (`cp437`, `utf-8`, or `latin1`), and color depth (`16-color VGA`, `256-color xterm`, or `24-bit TrueColor`). It also reports blink or iCE flags, dominant VGA hex color, recommended platform modes, and viewport warnings.

### 2. `render`: Convert `.ans`, `.ascii`, `.asc`, `.nfo`, and `.diz` Files

```bash
# 2x IBM VGA PNG (optional 9-pixel LGE, 4:3 CRT aspect, and scanlines)
./ansi-engine render examples/welcome.ans --format png --scale 2 --out /tmp/welcome.png
./ansi-engine render examples/ice_cyber.ans --format png --9px --aspect legacy --scanlines --out /tmp/ice_crt.png

# 2-frame VGA blink GIF (auto-detected on non-iCE blinking art)
./ansi-engine render examples/welcome.ans --format gif --animate auto --blink-ms 450 --out /tmp/welcome_blink.gif

# Simulated 14,400 bps dial-up draw-in GIF (fits Mattermost and Slack limits)
./ansi-engine render examples/ice_cyber.ans --format gif --animate baud --baud 14400 --hold-cs 350 --out /tmp/ice_baud.gif

# CP437 to UTF-8 Unicode text (raw ANSI stripped)
./ansi-engine render examples/file_id.diz --format text

# Colored emoji mosaics (9 Unicode squares or 16 custom :vga_0:..:vga_15: shortcodes)
./ansi-engine render examples/ice_cyber.ans --format mosaic --mosaic-mode unicode --max-cols 14
./ansi-engine render examples/ice_cyber.ans --format mosaic --mosaic-mode vga-emoji --max-cols 16 --emoji-prefix vga_

# Slack Block Kit or DryRun JSON (optional --media-out saves the PNG or GIF)
./ansi-engine render examples/welcome.ans --format slack --mode auto --channel C0123456789 --media-out /tmp/slack_welcome.gif
./ansi-engine render examples/file_id.diz --format slack --mode card

# Mattermost Post, KaTeX, or DryRun JSON
./ansi-engine render examples/ice_cyber.ans --format mattermost --mode image --channel ch_id --media-out /tmp/mm_ice.png
./ansi-engine render examples/file_id.diz --format mattermost --mode card
./ansi-engine render examples/file_id.diz --format mattermost --mode katex
```

### 3. `compose`: Build BBS Bulletins

`compose` parses Mystic/Renegade pipe codes (`|00` to `|31`), PCBoard codes (`@X<bg><fg>`), and Synchronet Ctrl-A codes.

```bash
# Framed bulletin with FIGlet banner, drop shadow, metadata fields, and PNG output
./ansi-engine compose \
  --title "SYSOP BULLETIN // NODE 01" \
  --banner "NOTICE" \
  --banner-font small \
  --body "|14Scheduled maintenance|07 tonight at |1102:00 UTC|07. All FidoNet echoes resync automatically." \
  --field "Node=01 (14400 bps v.32bis)" \
  --field "SysOp=Alice" \
  --frame double \
  --shadow \
  --theme classic-bbs \
  --width 60 \
  --footer "CYBERNET BBS · EST. 1995" \
  --author "Alice" \
  --group "CYBERNET" \
  --format png \
  --out /tmp/bulletin.png

# Read body from stdin and render a 9,600 bps dial-up GIF
echo "@X0EAlert:@X07 New ANSI art pack uploaded to File Area #1!" | \
  ./ansi-engine compose --title "NEW RELEASE" --body - --theme cyber --shadow --format gif --animate baud --baud 9600 --out /tmp/release.gif

# Themes: classic-bbs | amber | green-crt | ice-blue | cyber
# Frames: single | double | mixed-h | mixed-v | block | none
# Output formats: ans | png | gif | text | mosaic | slack | mattermost
```

### 4. `menu`: Build Interactive BBS CRT Menus

```bash
# Render one screen from a multi-screen menu spec to PNG
./ansi-engine menu --spec examples/bbs_menu.json --screen main --selected 0 --format png --out /tmp/menu_main.png

# Build a Slack Block Kit menu or ModalView (--modal)
./ansi-engine menu --spec examples/bbs_menu.json --screen main \
  --image-url "https://bbs.example.com/menu.png?screen=main&selected=0" \
  --format slack
./ansi-engine menu --spec examples/bbs_menu.json --screen doors --mode hybrid --modal --format slack

# Build a Mattermost menu post or in-place ActionUpdateResponse (--action-update)
./ansi-engine menu --spec examples/bbs_menu.json --screen sysop \
  --image-url "https://bbs.example.com/menu.png?screen=sysop&selected=0" \
  --integration-url "https://bbs.example.com/mattermost/actions" \
  --action-update --format mattermost

# Build an ad-hoc menu directly from CLI flags
./ansi-engine menu \
  --title "QUICK TERMINAL" \
  --subtitle "|14NODE 01 |08· |10ONLINE" \
  --item "M:Messages:Read echoes" \
  --item "F:Files:Browse archives" \
  --item "G:Good-Bye:Disconnect" \
  --columns 1 --theme green-crt --frame single --shadow --format png --out /tmp/quick_menu.png
```

### 5. `serve-menu`: Run the Local Interactive Menu Server

Start a local HTTP server with a dark-mode CRT browser demo. The browser demo supports button clicks, hotkeys, arrow keys, and a webhook JSON viewer.

```bash
./ansi-engine serve-menu \
  --addr :8080 \
  --spec examples/bbs_menu.json \
  --base-url http://localhost:8080 \
  --scale 2 \
  --scanlines
```

| Endpoint | Purpose |
|---|---|
| `GET /` | Serves the local CRT browser demo |
| `GET /menu.png?screen=<id>&selected=<idx>` | Renders the menu PNG with `ETag` and `304 Not Modified` caching. Add `&banner=1` for hybrid banners |
| `GET /api/menu?screen=<id>&selected=<idx>` | Returns JSON state for the active screen and lightbar index |
| `POST /slack/actions` | Handles Slack `block_actions` form (`payload={...}`) or JSON and returns the updated `MessagePayload` JSON |
| `POST /mattermost/actions` | Handles Mattermost action JSON (`{context: {screen, selected, target}}`) and returns `{"update": {"props": {"attachments": [...]}}}` |

### 6. `emoji-pack`: Generate the 16 IBM VGA Custom Emoji PNGs

```bash
./ansi-engine emoji-pack --out /tmp/vga_emojis --size 128 --prefix vga_
```

This command writes `vga_0.png` through `vga_15.png` using the 6-bit DAC IBM VGA palette, including `#AA5500` brown at `vga_6.png`. The files match `--format mosaic --mosaic-mode vga-emoji` shortcodes (`:vga_0:` to `:vga_15:`).

### 7. `send`: Preview Dry-Run Plans and Send to Slack or Mattermost

```bash
# Inspect exact HTTP steps and JSON payloads offline
./ansi-engine send examples/welcome.ans \
  --platform slack --channel C0123456789 --mode auto --snippet --auto-join \
  --media-out /tmp/preview.gif --dry-run

./ansi-engine send examples/ice_cyber.ans \
  --platform mattermost --channel ch_abc123 --mode image \
  --media-out /tmp/preview.png --dry-run

# Upload to Slack (3-step external upload plus SAUCE metadata card)
export SLACK_BOT_TOKEN="xoxb-..."
./ansi-engine send examples/welcome.ans --platform slack --channel C0123456789 --auto-join --snippet

# Upload to Mattermost (POST /api/v4/files plus POST /api/v4/posts)
export MATTERMOST_URL="https://mattermost.example.com"
export MATTERMOST_TOKEN="..."
./ansi-engine send examples/ice_cyber.ans --platform mattermost --channel ch_abc123 --mode image
```

---

## Environment Variables

| Variable | Platform | Purpose |
|---|---|---|
| `SLACK_BOT_TOKEN` | Slack | Bot OAuth token (`xoxb-...`). Required for PNG, GIF, and snippet uploads (`files:write`), auto-join (`channels:join`), and `chat.postMessage` (`chat:write`). Add `chat:write.customize` for `--username`, `--icon-emoji`, or `--icon-url`. |
| `SLACK_WEBHOOK_URL` | Slack | Incoming Webhook URL for `--mode card` and `--mode text`. Cannot upload binary files. |
| `SLACK_API_BASE_URL` | Slack | Optional Web API base URL override. Defaults to `https://slack.com/api`. |
| `MATTERMOST_URL` | Mattermost | Base server URL such as `https://mattermost.example.com`. Used with `MATTERMOST_TOKEN`. |
| `MATTERMOST_TOKEN` | Mattermost | Bot or Personal Access Token (`Bearer`). Required for `/api/v4/files` uploads and `/api/v4/posts`. |
| `MATTERMOST_WEBHOOK_URL` | Mattermost | Incoming Webhook URL for `--mode card`, `--mode text`, and `--mode katex`. Cannot upload binary files. |

---

## Example Files (`examples/`)

| File | Description |
|---|---|
| [examples/welcome.ans](examples/welcome.ans) | 80x25 CP437 BBS welcome screen with half-block and shaded art, a 16-color VGA strip (`#AA5500` brown), non-iCE blinking `[ LIVE ]` cells, and a 128-byte `SAUCE00` record with `COMNT`. |
| [examples/ice_cyber.ans](examples/ice_cyber.ans) | 80x25 CP437 iCE-color (`SAUCE NonBlink=true`) horizon piece using all 8 bright backgrounds (`BG 8-15`) with no blinking cells. |
| [examples/file_id.diz](examples/file_id.diz) | 45x10 OEM CP437 BBS `FILE_ID.DIZ` archive card. |
| [examples/bbs_nfo.nfo](examples/bbs_nfo.nfo) | 74x38 monochrome OEM CP437 `.nfo` release card with shaded headers, double-line frames, and a `SAUCE00` record (`IBM VGA`). |
| [examples/amiga_banner.asc](examples/amiga_banner.asc) | 72x23 ISO-8859-1 Amiga ASCII banner with a `SAUCE00` record (`Amiga Topaz 2+`). |
| [examples/bbs_menu.json](examples/bbs_menu.json) | 5-screen interactive menu tree (`main`, `messages`, `files`, `doors`, `sysop`) covering all 5 built-in VGA themes. |

---

## Package Layout

```text
cmd/ansi-engine/    CLI entrypoint, subcommands, and interactive BBS menu HTTP server
pkg/cp437/          IBM CP437 & Amiga ISO-8859-1 tables, reverse encoding, auto-detection
pkg/sauce/          SAUCE 00.5 & COMNT metadata reader, stripper, and writer
pkg/ansi/           Streaming VT100/ANSI/BBS CSI/SGR/iCE/TrueColor parser, Canvas model & serializer
pkg/font/           Embedded raw bitmap fonts (IBM VGA 8x16/8x8 w/ 9px LGE, Amiga Topaz 2+)
pkg/figlet/         Zero-dep FIGfont v2 parser & kerning/smushing renderer (standard/small/slant/banner)
pkg/bbs/            Classic BBS inline markup parsers, themes, CP437 frames/shadows, bulletin & menu composers
pkg/render/         Unicode text, palette/TrueColor PNG, 2-frame blink & baud-rate GIF, emoji mosaic & VGA pack
pkg/slack/          Slack Block Kit, ModalView, DryRunPlan, 3-step external upload & Webhook client
pkg/mattermost/     Mattermost ```ascii/card/media/KaTeX/interactive menu builders, DryRunPlan & REST/Webhook client
```

---

## Documentation and Project Files

- Guides: [Slack Setup](docs/slack-setup.md), [Mattermost Setup](docs/mattermost-setup.md), [Interactive BBS Menus](docs/interactive-menus.md)
- Research: [Slack Platform Research](docs/research/slack.md), [Mattermost Platform Research](docs/research/mattermost.md), [ANSI and CP437 Format Notes](docs/research/ansi-formats.md)
- Project: [Contributing](CONTRIBUTING.md), [Security Policy](SECURITY.md), [Changelog](CHANGELOG.md), [Apache-2.0 License](LICENSE), [Notice](NOTICE), [Third-Party Font Licenses](THIRD_PARTY_LICENSES.md)
