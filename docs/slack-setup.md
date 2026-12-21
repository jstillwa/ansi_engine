# Slack Setup Guide

This guide shows how to connect `ansi_engine` to Slack with a Bot Token or an Incoming Webhook. It lists required OAuth scopes, live send commands, and Slack layout limits.

---

## Incoming Webhook vs. Bot Token (`xoxb-`)

`ansi-engine send --platform slack` supports two auth methods. Pick a method based on the output modes you need.

| Capability | Incoming Webhook (`SLACK_WEBHOOK_URL`) | Bot Token (`SLACK_BOT_TOKEN`, `xoxb-...`) |
|---|---|---|
| `--mode card` (BBS card with VGA sidebar) | Supported | Supported (`chat.postMessage`) |
| `--mode text` (`rich_text_preformatted` block) | Supported | Supported (`chat.postMessage`) |
| `--mode image` (2x IBM VGA PNG upload) | Not supported | Supported (3-step upload) |
| `--mode gif` (Blink or baud-rate GIF upload) | Not supported | Supported (3-step upload) |
| `--snippet` (Raw CP437 text snippet, `<= 1 MiB`) | Not supported | Supported (`snippet_type=text`) |
| `--auto-join` (Join public channel on `not_in_channel`) | Not applicable | Supported (`conversations.join`) |
| `--channel` override | Locked to webhook channel | Any channel ID the bot belongs to (`C...` or `G...`) |
| `--thread` (Reply in a thread) | Not reliable on app webhooks | Supported (`thread_ts`) |
| `--username`, `--icon-emoji`, `--icon-url` | Ignored on app webhooks | Supported with `chat:write.customize` |
| Interactive Menus (`menu` and `serve-menu`) | Posts initial menu only | Full support (`POST /slack/actions` and `ModalView`) |

Use a Bot Token (`xoxb-...`) for color `.ans` PNGs, animated GIFs, and raw text snippets. Use an Incoming Webhook only for `--mode card` or `--mode text` messages in one fixed channel.

---

## Option 1: Slack App with Bot Token

### Step 1: Create the Slack App

1. Open [api.slack.com/apps](https://api.slack.com/apps).
2. Click **Create New App** and select **From scratch**.
3. Enter an app name such as `ANSI Engine` and pick your workspace.

### Step 2: Add Bot Token OAuth Scopes

Open **OAuth & Permissions**, scroll to **Bot Token Scopes**, and add the scopes you need.

| OAuth Scope | Required | Purpose in `ansi_engine` |
|---|---|---|
| `files:write` | Required for PNG, GIF, and snippets | Uploads files via `files.getUploadURLExternal` and `files.completeUploadExternal` |
| `chat:write` | Required for text, cards, and menus | Posts messages via `chat.postMessage` |
| `channels:join` | Optional (required for `--auto-join`) | Calls `conversations.join` and retries after `not_in_channel` on public channels |
| `chat:write.customize` | Optional | Enables `--username`, `--icon-emoji`, and `--icon-url` on `chat.postMessage` |
| `files:read` | Optional | Lets `image` blocks reference uploaded files via `--slack-file-id` |

Slack retired legacy `files.upload` in November 2025. `ansi_engine` uses only the 3-step external upload flow (`files.getUploadURLExternal`, binary `POST`, and `files.completeUploadExternal`).

### Step 3: Install the App and Export Credentials

1. Click **Install to Workspace** and approve the permissions. Reinstall after adding new scopes.
2. Copy the **Bot User OAuth Token** starting with `xoxb-`.
3. Export the token in your shell. Never commit tokens to files or Git.

```bash
export SLACK_BOT_TOKEN="xoxb-your-bot-token"
```

Set `SLACK_API_BASE_URL` if you route traffic through a proxy or local mock server.

```bash
export SLACK_API_BASE_URL="https://slack.com/api"
```

### Step 4: Find the Channel ID and Invite the Bot

Slack file uploads require a Channel ID such as `C0123456789`, not `#channel-name`.

1. Right-click the channel in Slack and select **View channel details**.
2. Copy the **Channel ID** at the bottom of the dialog.
3. For private channels, run `/invite @ANSI Engine` inside the channel.
4. For public channels, invite the bot or pass `--auto-join` with the `channels:join` scope.

---

## Option 2: Incoming Webhook (Text and Cards Only)

1. Open **Incoming Webhooks** in your Slack App settings and turn the toggle on.
2. Click **Add New Webhook to Workspace**, pick the target channel, and copy the webhook URL.
3. Export the URL in your shell.

```bash
export SLACK_WEBHOOK_URL="https://hooks.slack.com/services/T.../B.../..."
```

Slack Incoming Webhooks cannot upload binary files. If you run `--mode image`, `--mode gif`, or `--snippet` with only `SLACK_WEBHOOK_URL` set, `ansi-engine send` exits with an error.

---

## Live Delivery Examples

### 1. Preview Offline with `--dry-run`

Preview the exact HTTP steps, JSON payloads, and viewport warnings before sending to a live channel.

```bash
./ansi-engine send examples/welcome.ans \
  --platform slack \
  --channel C0123456789 \
  --mode auto \
  --snippet \
  --auto-join \
  --media-out /tmp/preview.gif \
  --dry-run
```

`--dry-run` prints the JSON `DryRunPlan` to `stdout`. It writes any rendered PNG or GIF to `--media-out` and prints warnings to `stderr` without making network calls.

### 2. Send a BBS Card (`--mode card`)

Use `--mode card` with either `SLACK_WEBHOOK_URL` or `SLACK_BOT_TOKEN`.

```bash
# Send a 45-column FILE_ID.DIZ card
./ansi-engine send examples/file_id.diz \
  --platform slack \
  --channel C0123456789 \
  --mode card

# Compose a mobile-safe 44-column bulletin and pipe it to Slack
./ansi-engine compose \
  --title "NODE 01 // STATUS" \
  --banner "BBS" \
  --banner-font small \
  --width 44 \
  --frame double \
  --shadow \
  --theme classic-bbs \
  --body "|14System online.|07 All FidoNet echoes synced." \
  --field "Baud=14400 bps" \
  --footer "CYBERNET BBS" \
  --format ans | \
./ansi-engine send - --platform slack --channel C0123456789 --mode card
```

### 3. Upload a 2x IBM VGA PNG (`--mode image`)

Export `SLACK_BOT_TOKEN` with the `files:write` scope, then run `send` with `--mode image`.

```bash
./ansi-engine send examples/ice_cyber.ans \
  --platform slack \
  --channel C0123456789 \
  --mode image \
  --scale 2 \
  --auto-join
```

Add `--aspect legacy --scanlines` for 4:3 CRT scaling and scanlines. Add `--9px` for 9-pixel VGA line graphics (`0xC0` to `0xDF`).

### 4. Upload a Blink or Baud-Rate GIF (`--mode gif`)

`--mode auto` picks a 2-frame blink GIF when the file contains non-iCE blink cells, as in `examples/welcome.ans`. Pass `--animate baud` for a dial-up draw-in animation.

```bash
# 2-frame VGA blink GIF with raw text snippet and auto-join
./ansi-engine send examples/welcome.ans \
  --platform slack \
  --channel C0123456789 \
  --mode gif \
  --animate blink \
  --blink-ms 450 \
  --snippet \
  --auto-join

# Simulated 14,400 bps dial-up GIF posted in a thread
./ansi-engine send examples/ice_cyber.ans \
  --platform slack \
  --channel C0123456789 \
  --thread 1734739200.123456 \
  --mode gif \
  --animate baud \
  --baud 14400 \
  --hold-cs 350
```

### 5. Upload a Standalone Raw Text Snippet (`--mode text --snippet`)

Use a text snippet for long `.nfo` or `.asc` files that need horizontal scroll instead of line wrapping.

```bash
./ansi-engine send examples/file_id.diz \
  --platform slack \
  --channel C0123456789 \
  --mode text \
  --snippet
```

### 6. Set a Custom BBS Persona (`chat:write.customize`)

Override the display name and icon on `--mode card` or `--mode text` messages when your bot has `chat:write.customize`.

```bash
./ansi-engine send examples/file_id.diz \
  --platform slack \
  --channel C0123456789 \
  --mode card \
  --username "SYSOP [NODE 01]" \
  --icon-emoji ":pager:"
```

---

## Slack Constraints Enforced by `ansi_engine`

`pkg/slack` checks Slack limits before sending so payloads avoid silent drops and `invalid_blocks` errors.

### Mobile and Thread Width Limits

Slack wraps or clips monospace text past ~44 columns on mobile and ~60 columns in desktop thread panes. `ansi_engine` prints warnings to `stderr` when text or card output exceeds `44` or `60` columns. Use `--width 44` in `compose` for mobile text cards, or use `--mode image` or `--mode gif` for 80-column art.

### Code Block Line-Height Gaps

Slack renders monospace blocks with `~1.47x` line height. That gap breaks CP437 box (`╔═╗║`) and block (`░▒▓█▄▀`) glyphs into stripes. `ansi_engine` warns you when text modes contain box or block glyphs. PNG and GIF modes draw connected bitmap pixels with zero gaps.

### `rich_text_preformatted` Blocks

Text and card modes emit `rich_text_preformatted` blocks and strip all raw ANSI escape codes. Each block holds up to `3,000` characters, and each message holds up to `50` blocks. Unlike `mrkdwn` code fences, `rich_text_preformatted` keeps literal UTF-8 without HTML escaping or backtick breakouts.

### `blocks` Without `initial_comment`

In `files.completeUploadExternal`, Slack drops `blocks` when a request also sets `initial_comment`. `ansi_engine` sends SAUCE header, tag pill, and context blocks alone and never sets `initial_comment` alongside `blocks`.

### Snippet Cap, Image Previews, and Rate Limits

- Slack caps `snippet_type=text` uploads at `1 MiB` (`1,048,576` bytes). `ansi_engine` checks snippet size before asking Slack for an upload URL.
- Inline image previews work under `25,000 px` per side and `45,000,000` total pixels. Every PNG and GIF includes an opaque `#000000` bezel so bright VGA colors stay readable in Light Mode.
- `pkg/slack.Client` retries `HTTP 429` responses and honors Slack's `Retry-After` header.

See [Interactive BBS Menus](interactive-menus.md) for Block Kit menus and modals. See [docs/research/slack.md](research/slack.md) for primary source details.
