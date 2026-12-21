# Mattermost Setup Guide

This guide shows how to connect `ansi_engine` to Mattermost with a Bot Token, Personal Access Token, or Incoming Webhook. It lists the Mattermost limits that `ansi_engine` enforces and shows how to turn on `--mode katex`.

---

## Incoming Webhook vs. Bot or Personal Access Token

`ansi-engine send --platform mattermost` supports both Incoming Webhooks and `/api/v4` Bearer tokens. Pick the method that matches your delivery modes.

| Capability | Incoming Webhook (`MATTERMOST_WEBHOOK_URL`) | Bot or Personal Access Token (`MATTERMOST_URL` + `MATTERMOST_TOKEN`) |
|---|---|---|
| `--mode card` (Attachment with VGA sidebar and SAUCE fields) | Supported | Supported (`POST /api/v4/posts`) |
| `--mode text` (```` ```ascii ```` fenced code block) | Supported | Supported (`POST /api/v4/posts`) |
| `--mode katex` (Opt-in ```` ```latex ```` colored banner) | Supported | Supported (`POST /api/v4/posts`) |
| `--mode image` (Lossless PNG upload and `SingleImageView`) | Not supported | Supported (`POST /api/v4/files` + `POST /api/v4/posts`) |
| `--mode gif` (Blink or baud-rate GIF upload) | Not supported | Supported (`POST /api/v4/files` + `POST /api/v4/posts`) |
| `--root-id` (Reply in a thread) | Not supported | Supported (`root_id`) |
| `--channel` override | Optional channel name if server allows | Required 26-character Mattermost Channel ID |
| `--username`, `--icon-emoji`, `--icon-url` | Works when server allows overrides | Works via `props.override_*` when server allows overrides |
| Interactive Menus (`menu` and `serve-menu`) | Posts initial menu attachment only | Full support with `POST /api/v4/posts` and `POST /mattermost/actions` |

Use a Bot Token (`MATTERMOST_URL` and `MATTERMOST_TOKEN`) for lossless PNGs, animated GIFs, and thread replies. Use an Incoming Webhook only for text, card, or KaTeX posts.

---

## Option 1: Bot Account or Personal Access Token

### Create a Bot Account

1. Open **System Console**, go to **Integrations**, select **Bot Accounts**, and set **Enable Bot Account Creation** to `true`.
2. Open a team, click **Main Menu**, go to **Integrations**, select **Bot Accounts**, and click **Add Bot Account**.
3. Enter a username such as `ansi-engine`, save the bot, and copy the **Access Token**.
4. Add the bot to every channel where it posts or uploads files.

Admins can also turn on **Personal Access Tokens** under **System Console** > **Integrations** > **Integration Management**. Users then create tokens under **Profile** > **Security** > **Personal Access Tokens**.

### Export Credentials and Find Channel IDs

Export the server URL and token in your shell. Never commit tokens to files or Git.

```bash
export MATTERMOST_URL="https://mattermost.example.com"
export MATTERMOST_TOKEN="your-bot-or-personal-access-token"
```

Find a channel's 26-character ID inside Mattermost.

1. Open the target channel.
2. Click the channel name at the top and select **View Info**.
3. Copy the ID shown at the bottom of the dialog.

---

## Option 2: Incoming Webhook (Text, Cards, and KaTeX Only)

1. Click **Main Menu**, go to **Integrations**, select **Incoming Webhooks**, and click **Add Incoming Webhook**.
2. Pick the default channel, save the webhook, and copy its URL.
3. Export the URL in your shell.

```bash
export MATTERMOST_WEBHOOK_URL="https://mattermost.example.com/hooks/your-webhook-id"
```

Mattermost Incoming Webhooks cannot upload binary files. Running `--mode image` or `--mode gif` with only `MATTERMOST_WEBHOOK_URL` set returns an error.

---

## Live Delivery Examples

### 1. Preview Offline with `--dry-run`

Inspect the exact `/api/v4/files` and `/api/v4/posts` requests, pixel-frame counts, and warnings before sending.

```bash
./ansi-engine send examples/ice_cyber.ans \
  --platform mattermost \
  --channel your_26char_channel_id \
  --mode image \
  --media-out /tmp/mm_preview.png \
  --dry-run
```

### 2. Upload a 2x IBM VGA PNG (`--mode image`)

```bash
./ansi-engine send examples/ice_cyber.ans \
  --platform mattermost \
  --channel your_26char_channel_id \
  --mode image \
  --scale 2
```

`ansi_engine` attaches one file (`file_ids: [id]`) with a SAUCE card in `props.attachments`. Mattermost then renders the art in `SingleImageView` (`700x350` max inline) and opens a 1:1 lightbox on click.

### 3. Upload a Blink or Baud-Rate GIF (`--mode gif`)

```bash
# 2-frame VGA blink GIF (auto-selected by --mode auto for welcome.ans)
./ansi-engine send examples/welcome.ans \
  --platform mattermost \
  --channel your_26char_channel_id \
  --mode auto

# Simulated 14,400 bps dial-up GIF posted as a thread reply
./ansi-engine send examples/ice_cyber.ans \
  --platform mattermost \
  --channel your_26char_channel_id \
  --root-id parent_post_id_here \
  --mode gif \
  --animate baud \
  --baud 14400 \
  --hold-cs 350
```

### 4. Send a BBS Card or Unicode Text Post (`--mode card` and `--mode text`)

Run these commands with either a Bot Token or `MATTERMOST_WEBHOOK_URL`.

```bash
./ansi-engine send examples/file_id.diz \
  --platform mattermost \
  --channel your_26char_channel_id \
  --mode card

./ansi-engine send examples/file_id.diz \
  --platform mattermost \
  --channel your_26char_channel_id \
  --mode text
```

---

## Mattermost Guardrails Enforced by `ansi_engine`

`pkg/mattermost` enforces five platform limits for Mattermost servers and clients.

### 1. Uses ```` ```ascii ```` Code Fences

Mattermost renders fenced code blocks differently based on the fence tag.

- **Bare ```` ``` ````** turns on `.post-code--wrap` (`white-space: pre-wrap`) and breaks 80-column art in narrow panes. It also runs `isLikelyMarkdown()`, which mistakes ASCII symbols (`#`, `-`, `*`, `>`, `|`) for Markdown.
- **```` ```text ````** stops wrapping, but adds a `36px` line-number gutter and a `Text` badge on blocks up to `5,000` characters.
- **```` ```ascii ````** is an unknown non-empty tag. It enables horizontal scrolling (`white-space: pre`), hides line numbers and badges, and skips Markdown detection.

`ansi_engine` inserts zero-width spaces inside literal triple backticks so embedded backticks never close the fence. It also strips all raw ANSI escape codes (`\x1b[...m`).

### 2. Enforces the `16,383`-Rune Post Limit

Mattermost's safe cross-server limit for `post.message` is `16,383` Unicode runes (`PostMessageMaxRunesV2 = 65535 / 4`). `POST /api/v4/posts` rejects longer messages with `HTTP 400`. Incoming Webhooks split longer text across rune offsets without closing code fences, which breaks the art.

`ansi_engine` counts exact UTF-8 runes. It splits long `--mode text` output on line breaks into multiple ```` ```ascii ```` posts. It also rejects over-limit webhook payloads before sending.

### 3. Blocks WebP Uploads

Mattermost converts static WebP previews to lossy JPEG, which blurs 1-pixel bitmap glyphs. Animated WebP files degrade to a download link with no inline preview. `ansi_engine` outputs only lossless PNG and frame-capped GIF. `pkg/mattermost.ValidateMedia` blocks WebP before upload so no orphan files land on the server.

### 4. Keeps PNG Widths at `<= 1920 px`

Mattermost keeps PNG files up to `1920 px` wide at 1:1 lossless resolution. Mattermost resizes wider images on the server. An 80-column `vga8x16` canvas at 2x scale with a 12 px bezel is `1304 px` wide. When art exceeds `1920 px` wide, `inspect`, `render`, and `send` advise using `--scale 1`.

### 5. Caps GIFs at `33,177,600` Pixel-Frames (`MaxImageResolution`)

Mattermost enforces `MaxImageResolution = 33,177,600` (`7680 * 4320`) across `width * height * frames` for animated GIFs. Exceeding that total breaks server preview generation.

- `pkg/render` scales down baud-rate GIFs or trims frames so `width * height * frames` stays at or under `33,177,600`.
- `pkg/mattermost.Client.UploadAndPost` reads the GIF header and checks `width * height * frames <= 33,177,600` before calling `/api/v4/files`.

---

## Opt-In `--mode katex` Guide (Colored ASCII Banners)

Mattermost can render colored monospace banners with KaTeX inside ```` ```latex ```` blocks. Fresh installs disable KaTeX by default. Use `--mode katex` only when you control the server settings and need short ASCII-only colored headers.

### Enable KaTeX on Your Mattermost Server

Open **System Console**, go to **Site Configuration**, and select **Posts**. You can also set these keys in `config.json`.

```json
{
  "ServiceSettings": {
    "EnableLatex": true,
    "EnableInlineLatex": true
  }
}
```

You can enable the same settings with environment variables.

```bash
MM_SERVICESETTINGS_ENABLELATEX=true
MM_SERVICESETTINGS_ENABLEINLINELATEX=true
```

> **Warning:** Mattermost turns off `EnableLatex` by default on fresh installs. Turn it on only in trusted workspaces. When `EnableLatex` is `false`, users see raw `\textcolor` LaTeX code instead of colored text.

### Render and Send a KaTeX Banner

```bash
# Preview the generated ```latex payload offline
./ansi-engine render examples/file_id.diz --format mattermost --mode katex

# Compose a short colored ASCII notice and send it with --mode katex
./ansi-engine compose \
  --title "NODE 01" \
  --body "|14SYSOP NOTICE:|07 Scheduled backup at |1103:00 UTC|07." \
  --frame none \
  --width 52 \
  --format ans | \
./ansi-engine send - --platform mattermost --channel your_26char_channel_id --mode katex
```

### KaTeX Limits Enforced by `ansi_engine`

- **Uses ```` ```latex ```` only:** Mattermost does not support `$$...$$` display math. `ansi_engine` wraps `\begin{array}{l}...\end{array}` inside a ```` ```latex ```` block.
- **Avoids LaTeX macros:** Mattermost caps KaTeX at `maxExpand: 100`. `ansi_engine` writes literal `\textcolor{#RRGGBB}{\texttt{...}}` spans instead of `\def` or `\newcommand` macros.
- **Maps CP437 glyphs to ASCII:** `KaTeX_Typewriter` lacks CP437 box (`╔═╗║`) and block (`░▒▓█▄▀`) glyphs. `ansi_engine` replaces missing glyphs with ASCII (`=`, `|`, `+`, `#`, `.`) and emits a warning so columns stay aligned.
- **Omits per-cell backgrounds:** KaTeX adds fixed `3pt` padding to `\colorbox` and does not support `\setlength{\fboxsep}{0pt}`. Use `--mode image` (PNG) for full-color `.ans` art.
- **Checks runes and mobile clipping:** Color tags grow fast toward the `16,383`-rune limit. Mattermost Mobile (RaTeX) clips ```` ```latex ```` blocks to `2` lines inline before tap-to-expand. `ansi_engine` enforces the rune limit and warns when a banner exceeds `2` lines.

See [Interactive BBS Menus](interactive-menus.md) for interactive attachments and in-place redraws. See [docs/research/mattermost.md](research/mattermost.md) for primary source details.
