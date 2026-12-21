# Slack Capabilities & Constraints Research for `ansi_engine`

This document details Slack's messaging, Block Kit, file/media delivery, and visual rendering constraints for translating `.ans` (ANSI/CP437/SAUCE) and `.ascii`/`.asc`/`.nfo`/`.diz` files into Slack messages while preserving authentic BBS aesthetics.

---

## Executive Summary

- **No native ANSI color rendering in Slack text.** Slack does **not** interpret raw ANSI/VT100 escape sequences (`\x1b[...m`, cursor moves, SGR colors) in plain text, `mrkdwn`, or standard Block Kit text blocks (unlike Discord's ```` ```ansi ````). Raw escape codes render as literal garbage (`[31m`) and must be stripped for any text output.
- **No arbitrary text coloring in Block Kit.** Neither `mrkdwn` nor `rich_text` supports custom foreground/background text colors. The `rich_text` `color` element renders only a tiny hex **swatch square** next to a hex value, and the `tag` element renders a **colored pill** from a fixed 10-color palette.
- **CP437 block/box art breaks in Slack monospace text.** Slack styles code blocks (`.c-mrkdwn__pre`) with `line-height: ~1.47–1.5`, creating prominent horizontal seams between rows of CP437 box-drawing (`╔═╗║╚╝│─`) and block/shade (`░▒▓█▄▀`) characters. Worse, 80-column BBS art wraps or clips horizontally on narrow panes (~48–68 cols with Threads open) and mobile (~34–46 cols).
- **Best overall strategy for `.ans` and 80-col art:** Render pixel-perfect **2× nearest-neighbor indexed-palette PNG** (for static art) or **animated GIF** (for 2-frame VGA blink or simulated baud-rate draw-in) on an explicit `#000000` dark background, delivered via the modern 3-step upload API (`files.getUploadURLExternal` → binary `POST` → `files.completeUploadExternal`, since `files.upload` was retired on **November 12, 2025**) and wrapped in a **Block Kit BBS Card** (with optional legacy `attachments[].color` VGA-colored left sidebar and SAUCE `tag` badges).
- **Best strategy for BBS-feel text messages & narrow banners:** Use `rich_text` (`rich_text_preformatted` + `tag`/`color` metadata) inside a colored legacy `attachment`, capped at **≤ 44 cols** (mobile-safe) or **≤ 60 cols** (desktop/thread-safe), preferring pure ASCII frames (`+ - |`) over Unicode box-drawing when seam-free rendering matters.

---

## 1. Plain Text, `mrkdwn`, and Block Kit Capabilities & Hard Limits

### 1.1 Exact Payload, Block, and Character Limits

| Surface / Block / Element | Hard Limit | Notes & Gotchas |
|---|---|---|
| Message top-level `text` (`chat.postMessage`) | **40,000 chars** | Truncated with `message_truncated` warning above 40k. Always supply concise fallback `text` for notifications/screen readers when using `blocks`. |
| Top-level `blocks` per message | **50 blocks** | (100 blocks in modals / App Home tabs). |
| Legacy `attachments` per message | **100 attachments** | Exceeding returns `too_many_attachments`. Slack recommends far fewer (1–20) for performance. |
| `header` block (`plain_text`) | **150 chars** | Bold display heading; supports emoji shortcodes, no `mrkdwn`. |
| `section` block (`text`) | **3,000 chars** (min 1) | Supports `mrkdwn` or `plain_text`. |
| `section` block (`fields`) | **10 fields**, **2,000 chars** each | Renders as a 2-column grid on desktop, 1-column on mobile. |
| `context` block (`elements`) | **10 elements** | Muted small text (`mrkdwn`/`plain_text`) + inline `image` elements; ideal for SAUCE footers. |
| `image` block | `image_url` **3,000 chars**, `alt_text` **2,000 chars**, `title` **2,000 chars** | Accepts mutually exclusive `image_url` OR `slack_file` (`png`/`jpg`/`jpeg`/`gif`). |
| `markdown` block (cumulative) | **12,000 chars** across all `markdown` blocks in a message | Accepts standard Markdown (not Slack `mrkdwn`); `block_id` ignored. Designed primarily for LLM/agent output. |
| `table` block | **1 table per message**, **100 rows**, **20 cols/row**, **10,000 chars** total across all cells | `column_settings` (max 20) supports `align` (`left`/`center`/`right`) and `is_wrapped` (`true`/`false`). Cell types: `raw_text`, `raw_number`, `rich_text`. (`data_table` variant allows 201 rows / 20,000 chars.) |
| `rich_text` block (`rich_text_section`, `rich_text_preformatted`, `rich_text_quote`, `rich_text_list`) | Bounded by 50-block & ~40k message payload limits | Keep individual `rich_text_preformatted` text nodes safely **≤ 3,000–4,000 chars** (chunking long text across multiple `rich_text` blocks if needed) to avoid client truncation or `invalid_blocks`. |
| `block_id` | **255 chars** | Unique per message. |

### 1.2 `rich_text` Elements Relevant to `ansi_engine`

Slack's `rich_text` block uses a structured JSON AST instead of flat `mrkdwn` strings:

- **`rich_text_preformatted`**:
  - Fields: `type: "rich_text_preformatted"`, `elements: [{ type: "text", text: "..." }]`, optional `border: 0 | 1` (toggles visual border/accent), optional `language: string` (syntax highlighting powered by Shiki under the hood, e.g., `"json"`, `"python"`, `"bash"`).
  - **Major advantage over `mrkdwn` ```` ``` ```` blocks:** In `mrkdwn`, `&`, `<`, and `>` **must** be manually escaped to `&amp;`, `&lt;`, `&gt;` *even inside triple-backtick code blocks*, and literal ```` ``` ```` sequences inside ASCII art break out of the code fence. `rich_text_preformatted` treats JSON strings as **literal UTF-8 text**—no HTML entity escaping and no fence-breakout bugs.
- **`rich_text_section` inline `text` element**:
  - `style` booleans: `bold`, `italic`, `strike`, `code`, `underline` (other inline nodes also support `highlight`, `client_highlight`, `unlink`).
  - **No foreground or background color property exists.**
- **`color` element** (`{ "type": "color", "value": "#55FFFF" }`):
  - Renders a **small visual color swatch chip** alongside the hex code (like GitHub Markdown hex previews). It does **not** color arbitrary text. Useful only for displaying a file's VGA palette legend in a metadata footer.
- **`tag` element** (`{ "type": "tag", "text": "80x25 VGA", "color": "blue" }`):
  - Renders a styled colored pill/badge inline inside `rich_text_section`.
  - Fixed 10-color enum: `"gray"`, `"brown"`, `"purple"`, `"indigo"`, `"blue"`, `"green"`, `"yellow"`, `"orange"`, `"red"`.
  - Very useful for BBS-style status headers/SAUCE metadata badges (e.g., `[ANSI]`, `[iCE]`, `[80x25]`, `[IBM VGA]`).

### 1.3 Confirmation on ANSI Escape Code Handling

- **Plain text, `mrkdwn` (```` ``` ````), and standard `rich_text_preformatted`:** Slack **does not parse or render ANSI escape sequences** (`ESC` `0x1B` / `\u001b[...m`). Passing raw ANSI codes outputs literal broken tokens (`[31m`, `[1;36m`) or replacement glyphs. All text-mode outputs **must strip ANSI CSI/SGR sequences**.
- **Nuance on `rich_text_preformatted.language` (Shiki):** Slack adopted a Shiki-based syntax highlighter for `rich_text_preformatted.language`. Although upstream Shiki includes an `ansi` grammar, Slack's developer docs do not document or guarantee `language: "ansi"` for raw `\x1b` control streams in messages, and raw control bytes can be stripped/sanitized or trigger `invalid_blocks`. **Do not design a primary Slack mode around `language: "ansi"`** (treat it at most as an unverified future experiment to smoke-test against a live workspace; even if it ever parsed SGR colors, Slack's `1.47×` line-height and mobile wrapping would still ruin CP437 `.ans` art).

### 1.4 Monospace Rendering & CP437 Line-Height Gaps

- **Font stack:** Desktop/web `.c-mrkdwn__pre` uses `Monaco, Menlo, Consolas, "Courier New", monospace` (~12px, ≈7.2px character advance width); mobile uses OS monospace (SF Mono on iOS, Roboto Mono on Android).
- **Leading / line-height problem:** Slack applies a readable code `line-height` of **`~1.47–1.5`** (e.g., `1.47619047`) to `.c-mrkdwn__pre`. Because vertical box-drawing and block glyphs occupy ~1.0em, a ~0.47em blank horizontal gap appears between every line:
  - Vertical pipes (`│`, `║`) fragment into dashed vertical ticks.
  - Solid and half-block pixel art (`█`, `▄`, `▀`, `░`, `▒`, `▓`) turns into visibly striped horizontal bars with gaps nearly half a row tall.
- **Cross-OS glyph fallback drift:** When `Monaco` or `Consolas` lacks a specific CP437 Unicode symbol (such as low-CP437 glyphs `☺ ☻ ♥ ♦ ♣ ♠ ♫` or shade blocks `░▒▓`), OS font fallback substitutes a glyph with a slightly different horizontal advance width, causing jagged/misaligned right-hand borders.
- **Whitespace:** Outside code blocks, Slack collapses/strips leading spaces. Monospace alignment strictly requires `rich_text_preformatted` or triple-backtick fences.

### 1.5 Column Widths Before Wrapping / Clipping (Desktop vs. Web vs. Mobile)

Slack's `.c-mrkdwn__pre` styling (`white-space: pre-wrap; word-break: break-word` in standard message blocks, or `overflow-x: auto` horizontal scroll in snippet/newer code views depending on client build) makes wide art fragile across viewports: **wrapping destroys ASCII art completely, and horizontal scrolling clips it off-screen.**

| Slack Client / Viewport | Approx. Message Container Width | Safe Monospace Columns (~7.2px/char) | 80-Column `.ans`/`.ascii` Result |
|---|---:|---:|---|
| Desktop / Web main pane (1280–1440px window, sidebar open) | ~700–950 px | **~85–125 cols** | Fits cleanly horizontally |
| Desktop / Web with Thread or Canvas right pane open (or 1024px window) | ~380–520 px | **~48–68 cols** | **Wraps or clips** |
| Mobile (iOS / Android, 375–430pt minus avatar & margins ≈ 280–340pt) | ~280–340 px | **~34–46 cols** | **Severe wrap/clip** |

**Design rule for `ansi_engine`:**
- Text-only banners/frames intended for mobile + desktop: target **≤ 40–44 cols** (mobile-safe preset) or **≤ 60 cols** (desktop/thread-safe preset).
- Authentic **80-column** `.ans`/`.ascii`/`.nfo` art: render to **PNG/GIF** (or attach a Slack Code Snippet for raw scrollable text).

---

## 2. BBS-Feel Styling Options in Slack Messages

### 2.1 Legacy `attachments` (Colored Left Border Bar)
- **Capability:** The `color` field on legacy secondary `attachments` (`#RRGGBB` hex, or `good`/`warning`/`danger`) draws a crisp vertical accent bar on the left side of the message card. `ansi_engine` can dynamically set `color` to the artwork's **dominant VGA palette color** (e.g., `#00AAAA` DOS cyan, `#55FF55` bright green, `#AA00AA` ANSI magenta, `#FFFF55` yellow, `#0000AA` BBS blue).
- **Hybrid Block Kit pattern:** You can nest modern Block Kit `blocks` *inside* an attachment (`attachments: [{ color: "#00AAAA", fallback: "...", blocks: [...] }]`).
- **Status & tradeoffs:** Slack labels `attachments` as **legacy** (not removed, no sunset date announced) because Block Kit still has **no native colored-sidebar equivalent**. Attachments have slightly lower visual priority than top-level `blocks`. Avoid placing `table` blocks inside `attachments` (keep `table` top-level).

### 2.2 Modern Block Kit BBS Card Primitives
Combine these blocks for an authentic retro BBS card feel without hacks:
- **`header` block** (≤150 chars): Board / artwork title (e.g., `▓▒░ ANSi-BBS // NODE 01 ░▒▓`).
- **`rich_text` with `tag` pills + `color` swatches**: Retro status bar displaying SAUCE metadata (`[ANSI]`, `[80×25]`, `[iCE COLORS]`, `[IBM VGA 8x16]`) and optional VGA palette swatches.
- **`rich_text_preformatted`** (`border: 1` or `0`): Framed monospace headers, `.diz` descriptions, or ASCII borders.
- **`rich_text_quote`**: SysOp quotes or BBS message-reply blocks.
- **`image` block**: Embeds rendered `.ans` PNG/GIF directly inside the card frame.
- **`divider` block**: Clean horizontal separator.
- **`context` block** (up to 10 items): Muted bottom status line (`Author: ... · Group: ... · Date: 1995-08-12 · 14400 bps`).
- **`table` block** (max 1 per message, ≤100×20): Ideal for BBS file-area listings, top-caller/door leaderboards, or structured SAUCE headers.
- **Persona override (`chat:write.customize` scope on `chat.postMessage`):** Override `username` (e.g., `SYSOP [NODE 01]`) and `icon_emoji` / `icon_url` per message for a genuine BBS terminal feel.

### 2.3 Slack Code Snippets (`snippet_type`)
- Upload UTF-8 CP437-decoded text via `files.getUploadURLExternal` with `snippet_type: "text"` (max **1 MB** for snippets).
- **Pros:** Supports far more than 40,000 characters; viewer uses **horizontal scrolling** (preserving 80+ col alignment without wrapping); easy copy/download of raw `.txt`/`.nfo`/`.ans`.
- **Cons:** Inline preview collapses after a few lines behind a click-to-expand button; still monochrome; still exhibits browser monospace line-height gaps on block/box chars.
- **Role in `ansi_engine`:** Best as an optional **companion raw-text attachment** alongside a rendered PNG/GIF, not the primary visual renderer.

### 2.4 Slack Canvases (`canvases.create` / `conversations.canvases.create`)
- **API & Scope:** Requires `canvases:write`. Accepts `document_content: { type: "markdown", markdown: "..." }` up to **1 MiB (1,048,576 chars)**.
- **Images:** Cannot embed raw binaries inline in `canvases.create`; images must first be uploaded via the external file upload API and referenced by permalink (`![alt](permalink)`).
- **Plan nuance:** Channel canvases exist on Free and Paid plans; unlimited standalone canvases require Paid plans.
- **Verdict:** Unsuitable for real-time BBS chat messages (opens in a separate document surface, no ANSI colors in code blocks). Potentially useful only as a future "BBS ANSI Art Gallery" pinboard feature.

### 2.5 Custom Emoji Mosaics — Feasibility & Hard Blockers
- **Fatal API blocker:** Slack provides **no public API** to upload custom emojis on Free, Pro, or Business+ plans. `admin.emoji.add` is **Enterprise Grid only** (Tier 2 rate limit: ~20 req/min).
- **Workspace pollution:** Although Slack has no hard numerical limit on total custom emojis per workspace, uploading 50–400 tile emojis per ANSI image (`:ans_r01_c01:`) permanently pollutes every member's shared emoji picker/autocomplete.
- **Tile constraints:** Square image (128×128 px recommended), `< 128 KB`, PNG/JPG/GIF (GIF ≤ 50 frames).
- **Rendering issues:**
  - **Jumbomoji cliff:** Emoji-only messages render enlarged only for **1–23 emojis**; **≥ 24 emojis** abruptly drop to standard inline size (~22 px).
  - Inter-emoji margins (~2–4 px) vary across web/desktop/iOS/Android, creating visible grid gaps.
  - Mobile screens wrap lines past ~12–14 emojis, shattering mosaics.
- **Verdict:** **Reject as a general output mode.** (At most, standard Unicode colored squares or a tiny fixed 16-emoji VGA palette could build 8–12-wide decorative icons, which cannot faithfully render `.ans` art.)

---

## 3. Image & Animated GIF Delivery

### 3.1 Modern Slack File Upload API (`files.upload` Retired)

> **CRITICAL:** The legacy `files.upload` method was blocked for newly created apps on **May 16, 2024**, and **permanently retired/sunset on November 12, 2025**. `ansi_engine` must exclusively implement the 3-step external upload flow (Tier 4 rate limit: **100+ req/min**).

#### 3-Step Upload Flow (Required Scope: `files:write`)

1. **Request upload URL (`files.getUploadURLExternal`):**
   - `POST https://slack.com/api/files.getUploadURLExternal`
   - Prefer `application/x-www-form-urlencoded` or `multipart/form-data` (universally supported; matches official SDKs).
   - Parameters: `filename` (required), `length` (exact byte size, required), `alt_txt` (optional image accessibility text, ≤1,000 chars), `snippet_type` (optional, for text/code snippets ≤1 MB).
   - Response: `{ "ok": true, "upload_url": "https://files.slack.com/upload/v1/...", "file_id": "F0123ABC" }`.

2. **Upload raw file bytes:**
   - `POST <upload_url>` with `Content-Type: application/octet-stream` and raw binary body (`--data-binary`).
   - Returns HTTP 200 `OK`.

3. **Finalize and optionally share (`files.completeUploadExternal`):**
   - `POST https://slack.com/api/files.completeUploadExternal` (`Content-Type: application/json; charset=utf-8`).
   - Parameters:
     - `files`: `[{"id": "F0123ABC", "title": "Artwork Title"}]` (supports multiple files in one call).
     - `channel_id` (or `channels`): target internal Channel ID (e.g., `C01234567`, **not** `#name`). Omit to keep file private to the app.
     - `thread_ts`: optional parent message timestamp to post into a thread.
     - `initial_comment` **OR** `blocks` (JSON array / URL-encoded string of Block Kit blocks). **Critical gotcha:** If `initial_comment` is supplied, Slack **silently ignores `blocks`**.

*Official SDK wrappers:* Python `client.files_upload_v2(...)`, Node.js `client.files.uploadV2(...)`.

#### Critical Operational Gotchas
1. **`not_in_channel` even with `chat:write.public`:** Unlike `chat.postMessage`, `files.completeUploadExternal` requires the bot to be a **member** of `channel_id`. For public channels, grant `channels:join` and call `conversations.join` first; for private channels, the bot must be invited (and needs `groups:read`/`groups:write`).
2. **`slack_file` in `image` blocks & async race condition:**
   - An `image` block accepts `slack_file: { "id": "F..." }` or `slack_file: { "url": "..." }` (mutually exclusive with `image_url`; supports `png`, `jpg`, `jpeg`, `gif`; posting token must have access—grant `files:read`).
   - **Race condition:** Uploading a file privately (omitting `channel_id`) and *immediately* calling `chat.postMessage` with `slack_file.id` frequently fails with `invalid_blocks`, `file_not_found`, or broken thumbnail placeholders while Slack asynchronously scans and thumbnails the binary.
   - **Mitigation:**
     - **Option A (Zero-race default):** Pass `channel_id` + `blocks` directly to `files.completeUploadExternal`—the file shares atomically beneath your Block Kit card.
     - **Option B (Needed for `image` inside colored `attachments`):** Poll `files.info` (requires `files:read`) with short exponential backoff until thumbnail/processing metadata settles (or retry `chat.postMessage` on transient `invalid_blocks` after 500–1500 ms).
3. **Slack Free plan retention:** Free workspaces hide messages and uploaded files older than **90 days** and **permanently delete** them after **1 year**. (Externally hosted `image_url` assets persist as long as the external host stays up, though the Slack message itself still obeys workspace retention.)

### 3.2 Delivery Mechanism Comparison

| Capability | Incoming Webhook | Bot Token (`chat.postMessage` + `files.*`) | Slash Command (`response_url`) |
|---|---|---|---|
| **Authentication** | Single Webhook URL | OAuth Bot Token (`xoxb-...`) | Temporary `response_url` (valid **30 min**, max **5 requests**) + optional Bot Token |
| **Target Channel** | Fixed to configured channel | Any channel ID (DMs, public, private where member) | Triggering channel / DM (`in_channel` or `ephemeral`) |
| **Block Kit (`blocks`) & `attachments`** | Yes | Yes | Yes |
| **Direct binary PNG/GIF upload** | **No** | **Yes** (`files:write`) | **No via `response_url` alone** (must use Bot Token `files.*` API; fails in private channels/DMs where bot isn't a member!) |
| **Images via `image` block** | Public HTTPS `image_url` only | Both `slack_file` (private/uploaded) & public `image_url` | Public HTTPS `image_url` (or `slack_file` if backed by Bot Token) |
| **Thread replies (`thread_ts`)** | Limited / not standard | Full support | Via `chat.postMessage` / `files.completeUploadExternal` |
| **BBS Persona (`username` / `icon_emoji`)** | Fixed at webhook setup | Dynamic per post (`chat:write.customize`) | Fixed to app unless using `chat.postMessage` |
| **Rate limits** | ~1 msg/sec/channel | ~1 msg/sec/channel (`chat.postMessage`), Tier 4 (100+/min) for `files.*` | 5 posts per `response_url`, ~1 msg/sec/channel |

### 3.3 Inline Preview Rendering, Sizing, Zooming & Animated Formats

- **Inline preview ceiling:** Slack generates inline previews for images **< 25,000 px on the longest side** and **< 45,000,000 total pixels** (width × height). Larger images degrade to a downloadable file link. (General upload cap: up to **1 GB** per file on paid plans.)
- **Thumbnails generated:** Slack creates `thumb_360` (longest side ≤360px), `thumb_480`, `thumb_720`, `thumb_800`, `thumb_960`, `thumb_1024`, plus animated companion thumbs (`thumb_360_gif`, `thumb_480_gif`) for GIFs.
- **Inline display sizing:**
  - Legacy `attachment.image_url`: scaled to **max 360px wide** or **max 500px tall** (maintaining aspect ratio).
  - Direct file uploads & Block Kit `image` blocks: desktop renders at roughly **360–500px wide** (expanding toward ~600px on wide layouts); clicking opens Slack's full-resolution modal lightbox with zoom/pan.
- **Very tall `.ans` art (e.g., 80×200+ rows → 640×3200+ px):** Slack collapses extreme vertical aspect ratios or shrinks them into a tiny narrow preview strip until clicked.
  - **Engine mitigations:** For `height / width > 2.5`: (a) offer a `--slice` option splitting tall art into stacked tiles uploaded together in a single `files.completeUploadExternal` call (`files: [...]`), (b) offer a **vertical-scroll animated GIF** mode, or (c) upload the full tall PNG and label the card "Click to zoom".
- **Animated format matrix:**
  - **GIF:** Guaranteed inline autoplay & looping across Desktop/Web/iOS/Android (respecting each user's *Accessibility → Automatically play animations in Slack* setting). Keep animated GIFs **ideally < 2–5 MB** for instant loading, reliable `thumb_*_gif` generation, and low client memory.
  - **Animated WebP / APNG:** Inconsistent inline animation across Slack client builds (risk of freezing on frame 1), and `slack_file` in `image` blocks explicitly accepts **only `png`, `jpg`, `jpeg`, `gif`**. Stick to **PNG** (static) and **GIF** (animated). For very long high-frame-count baud-rate animations that exceed ~5 MB as GIF, silent **MP4** is a clean fallback format for direct file upload.

### 3.4 Dark-Background Crisp Pixel Art Engineering Tips

1. **Always bake an explicit opaque dark background (`#000000` or `#0C0C0C`) + subtle bezel (8–16 px padding):** Never emit transparent backgrounds—bright VGA colors (`#FFFF55` yellow, `#55FFFF` cyan, `#FFFFFF` white) vanish on Slack **Light Mode** (`#FFFFFF`). Adding an 8–12 px dark margin (and optional 1–2 px `#222222` CRT frame border) keeps edge glyphs from touching Slack's rounded image corners in both Light and Dark Mode.
2. **2× Integer Nearest-Neighbor Upscaling (`NEAREST`):** Native 80-col IBM VGA 8×16 renders at **640 px wide** (9×16 letter-spaced: **720 px**). Because Slack scales images down/up on 2× Retina displays with bilinear filtering, upscaling **2× via strict nearest-neighbor** (→ **1280 px** or **1440 px** wide) keeps glyph edges crisp on HiDPI screens and in Slack's zoom lightbox while remaining tiny in file size.
3. **VGA CRT Aspect-Ratio Option:** Authentic DOS 80×25 (`640×400` at 8×16 or `720×400` at 9×16) stretched vertically on 4:3 CRTs (vertical pixel aspect ratio **`1.20×`** for 8×16 → `640×480`, and **`1.35×`** for 9×16 → `720×540`). Default to clean **2× square integer pixels** for sharpest Slack thumbnails, and expose an optional `--crt` / `--aspect-ratio` flag (4:3 stretch + optional subtle scanlines) when SAUCE `AR` flags or the user request authentic CRT proportions.
4. **Indexed Palette PNG (PNG-8):** Classic `.ans` art uses only 16 VGA colors (or ≤256 in xterm-256). Encoding directly as a **palette-indexed PNG** preserves 100% exact lossless pixel fidelity while shrinking a 1280×800 PNG to **~10–35 KB** (using 24-bit RGB PNG only when 24-bit TrueColor sequences are present).
5. **Animated GIF Optimization (Blink & Baud-Rate Draw-In):**
   - **VGA Hardware Blink (`SGR 5`, when SAUCE iCE colors = false):** Requires only **2 frames** (~500 ms on / ~500 ms off, matching ~1.87 Hz IBM VGA blink), producing a **~20–60 KB** GIF.
   - **Simulated Baud-Rate Draw-In (e.g., 2400 / 9600 / 14400 bps):**
     - **Browser delay floor:** Browsers and Electron (Slack Desktop) clamp GIF frame delays `< 20 ms` (`< 2` centiseconds) up to `100 ms`. Always emit frame delays **≥ 20 ms** (recommended **30–50 ms** = 20–33 fps) and advance `round((baud / 10) * delay_sec)` bytes per frame.
     - **Delta compression:** Use a shared 16-color global palette, `disposal=1` (keep previous frame), and dirty-rectangle cropping so each frame stores only the newly drawn glyphs—keeping full 80×25 draw-ins under **~150 KB–1.5 MB**.
     - **Loop hold:** Set `loop=0` (infinite) with a **5–8 second final hold frame** so users scrolling into the channel later can comfortably view the finished artwork before the next draw-in pass (with an optional `--no-loop` / `loop=1` flag).

---

## 4. Existing Open-Source Prior Art

| Project / Ecosystem | Language / Type | What It Does | Gap Relative to `ansi_engine` |
|---|---|---|---|
| **`ansilove/ansilove`** & **`ansilove/libansilove`** | C CLI & library | Gold-standard `.ans`/`.asc`/`.pcb`/`.bin`/`.xb`/`.tnd` → PNG renderer with authentic CP437/Amiga bitmap fonts, iCE colors, and SAUCE parsing. Commonly wrapped in ad-hoc shell scripts to post PNGs to Slack. | No Slack/Mattermost API integration, no animated blink/baud-rate GIF output, no Block Kit BBS card formatting, no text-mode fallback. |
| **`charmbracelet/freeze`** | Go CLI | Renders terminal ANSI streams / code into styled PNG, WebP, or SVG images with window chrome. | Uses TrueType terminal fonts rather than authentic DOS CP437 8×16/9×16 bitmap fonts, no SAUCE/iCE/BBS cursor semantics, no Slack posting or GIF animation. |
| **`hubot-figlet`**, **AsciiBot**, **Slate**, & Bolt `/figlet` bots | Node.js / Slack Marketplace | Generates FIGlet / ASCII banners via slash commands and wraps output in triple-backtick code blocks. | Pure ASCII banners only; no `.ans` parsing, no CP437/VGA rendering, no BBS card layout. |
| **`MdAbedin/slack-emoji-enlarger`** & **`xsalazar/emoji-mosaic`** | Python / Web | Slices images into custom Slack emoji tile grids or standard emoji mosaics. | Suffers from Enterprise-only `admin.emoji.add`, workspace emoji pollution, Jumbomoji 23-emoji cliff, and grid seams. |
| **`erroneousboat/slack-term`** & **`lbbs`** | Go / C | Terminal TUI Slack client (`slack-term`) and modular BBS server with Slack/Discord chat relay (`lbbs`). | Clients/relays rather than an `.ans`/`.ascii`-to-Slack message translation engine. |
| **ANSI-stripper utilities** (various CI/CD scripts) | Python / JS / Go | Strip `\x1b[...m` escape codes before posting CLI logs to Slack. | Purely destructive stripping; no visual preservation. |

**Conclusion on prior art:** There is **no existing batteries-included open-source engine** that parses `.ans` (CP437 + VGA SGR + iCE + SAUCE) and `.ascii`/`.nfo`/`.diz` files and natively produces multi-mode Slack deliverables (2× paletted PNG, 2-frame VGA blink / baud-rate GIF, VGA-colored BBS Block Kit cards, and clean `rich_text_preformatted` text) via the modern `files.getUploadURLExternal` + `files.completeUploadExternal` API.

---

## 5. Ranked Feasible Output Modes for Slack

### Summary Ranking

| Rank | Mode | Fidelity | Mobile UX | Auth / Transport | Best Use Case |
|---:|---|---|---|---|---|
| **1a** | **BBS Media Card (Direct Upload + Block Kit)** | **100%** (exact CP437, 16c/256c/TrueColor, blink/baud GIF) | Excellent (auto-scales, tap to zoom) | Bot Token (`files:write`, channel membership) | **Default for `.ans` & 80-col `.ascii` art** (zero race condition) |
| **1b** | **Colored-Sidebar BBS Media Card (`attachments` + `image` block)** | **100%** + dynamic VGA-colored left sidebar | Excellent | Bot Token (`files:write`, `files:read`, `chat:write`) OR Incoming Webhook (with hosted `image_url`) | Highest BBS polish; Webhook-compatible when externally hosted |
| **2** | **Styled BBS Text Card (`attachments` color bar + `rich_text` tags + `rich_text_preformatted`)** | Monochrome text + colored sidebar & metadata pills | Good if **≤ 44 cols**; degrades at 80 cols | Incoming Webhook, Slash Command, or Bot Token (`chat:write`) | BBS-feel announcements, status updates, narrow FIGlet banners, zero-upload setups |
| **3** | **Pure Unicode/CP437 Preformatted Text (`rich_text_preformatted`)** | Monochrome, line-height gaps on box/block chars | Good if **≤ 44 cols**; breaks at 80 cols | Any (Webhook, Bot, Slash Command) | Searchable/copyable plain ASCII art, `.diz` blurbs, minimal fallback |
| **4** | **Slack Code Snippet Companion (`snippet_type: "text"`)** | Monochrome, horizontal scroll (no wrap!) | Scrollable in modal | Bot Token (`files:write`) | Archival/raw companion for huge `.nfo`/`.ascii` (>4k chars or >80 cols) |
| **5** | **Canvases / Emoji Mosaics** | Low for chat / broken | Poor | `canvases:write` / Enterprise Grid only | Canvases: gallery archive only. Emoji mosaics: **rejected**. |

---

### Mode 1a (Recommended Default): BBS Media Card via `files.completeUploadExternal`

Atomically shares the rendered PNG/GIF together with a structured Block Kit BBS header/SAUCE metadata card in **one message** with **no async `slack_file` race condition**.

- **Required Bot Scopes:** `files:write`, plus `channels:join` (for public channels so the bot can call `conversations.join` before upload; private channels require `/invite @bot` + `groups:read`).
- **API Flow:**
  1. `POST /api/files.getUploadURLExternal` (`application/x-www-form-urlencoded`): `filename=bbs_banner.png&length=24512&alt_txt=ANSI+art:+Cyber+BBS+by+Artist`
  2. `POST <upload_url>` (`application/octet-stream`): raw PNG or animated GIF bytes.
  3. `POST /api/files.completeUploadExternal` (`application/json`) — **do NOT pass `initial_comment`**, or `blocks` will be ignored:

```json
{
  "channel_id": "C0123456789",
  "files": [
    {
      "id": "F0123ABC456",
      "title": "CYBER-BBS.ANS (80x25 IBM VGA)"
    }
  ],
  "blocks": [
    {
      "type": "header",
      "text": {
        "type": "plain_text",
        "text": "CYBER-BBS // NODE 01",
        "emoji": true
      }
    },
    {
      "type": "rich_text",
      "elements": [
        {
          "type": "rich_text_section",
          "elements": [
            { "type": "tag", "text": "ANSI", "color": "blue" },
            { "type": "text", "text": " " },
            { "type": "tag", "text": "80x25", "color": "purple" },
            { "type": "text", "text": " " },
            { "type": "tag", "text": "iCE COLORS", "color": "green" },
            { "type": "text", "text": "  " },
            { "type": "color", "value": "#00AAAA" }
          ]
        }
      ]
    },
    {
      "type": "context",
      "elements": [
        {
          "type": "mrkdwn",
          "text": "*Author:* RadMan · *Group:* ACiD · *Font:* IBM VGA 8×16 · *Date:* 1995-07-04"
        }
      ]
    }
  ]
}
```

---

### Mode 1b: Colored-Sidebar BBS Card (`attachments` + `image` block)

Adds the iconic **dynamic VGA-colored left sidebar** wrapping the entire card and embeds the image cleanly inside the attachment frame. Also supports **Incoming Webhooks** when paired with a publicly hosted HTTPS `image_url`.

- **Required Bot Scopes (with `slack_file`):** `files:write`, `files:read`, `chat:write` (+ optional `chat:write.customize` for SysOp `username`/`icon_emoji`, optional `chat:write.public` for public channels).
- **Required Auth (with external `image_url`):** Incoming Webhook URL (no Bot Token required) **or** Bot Token (`chat:write`).
- **API Flow (Bot Token + `slack_file`):**
  1. Upload PNG/GIF privately via `files.getUploadURLExternal` → binary `POST` → `files.completeUploadExternal` (**without** `channel_id`).
  2. Poll `files.info?file=F0123ABC456` until file processing/thumbnails are ready (or retry `chat.postMessage` on transient `invalid_blocks`).
  3. `POST /api/chat.postMessage`:

```json
{
  "channel": "C0123456789",
  "username": "SYSOP // ANSI-BBS",
  "icon_emoji": ":desktop_computer:",
  "text": "CYBER-BBS.ANS by RadMan (ACiD) — 80x25 IBM VGA",
  "attachments": [
    {
      "color": "#00AAAA",
      "fallback": "CYBER-BBS.ANS by RadMan (ACiD)",
      "blocks": [
        {
          "type": "header",
          "text": {
            "type": "plain_text",
            "text": "CYBER-BBS // NODE 01"
          }
        },
        {
          "type": "image",
          "slack_file": {
            "id": "F0123ABC456"
          },
          "alt_text": "80x25 ANSI art banner for CYBER-BBS by RadMan"
        },
        {
          "type": "rich_text",
          "elements": [
            {
              "type": "rich_text_section",
              "elements": [
                { "type": "tag", "text": "ANSI", "color": "blue" },
                { "type": "text", "text": " " },
                { "type": "tag", "text": "80x25", "color": "purple" },
                { "type": "text", "text": " " },
                { "type": "tag", "text": "BLINK GIF", "color": "orange" }
              ]
            }
          ]
        },
        {
          "type": "context",
          "elements": [
            {
              "type": "mrkdwn",
              "text": "*Author:* RadMan · *Group:* ACiD · *Font:* IBM VGA 8×16"
            }
          ]
        }
      ]
    }
  ]
}
```
*(For Incoming Webhooks, omit `channel`/`username`/`icon_emoji` and replace `"slack_file": { "id": "..." }` with `"image_url": "https://.../cyber-bbs.png"`.)*

---

### Mode 2: Styled BBS Text Card (Zero-Upload / Webhook & Slash Command Friendly)

Best for **BBS-feel text messages** (SysOp bulletins, framed notices, narrow ASCII/FIGlet headers) without image uploads. Uses `rich_text_preformatted` (avoiding `mrkdwn` `<`/`>`/`&` escaping bugs and triple-backtick breakouts) inside a colored `attachment`.

- **Required Auth:** Incoming Webhook URL, Slash Command `response_url`, **or** Bot Token (`chat:write`, optional `chat:write.customize`).
- **Width guidance:** Keep preformatted frame **≤ 44 cols** for mobile safety (≤ 60 cols for desktop/threads); prefer pure ASCII borders (`+===+`, `|   |`) over Unicode `╔═╗║` when horizontal line-height seams would be distracting.

```json
{
  "channel": "C0123456789",
  "text": "[BBS BULLETIN] Welcome to NODE 01",
  "attachments": [
    {
      "color": "#55FF55",
      "fallback": "[BBS BULLETIN] Welcome to NODE 01",
      "blocks": [
        {
          "type": "rich_text",
          "elements": [
            {
              "type": "rich_text_section",
              "elements": [
                { "type": "tag", "text": "BULLETIN", "color": "green" },
                { "type": "text", "text": " " },
                { "type": "tag", "text": "NODE 01", "color": "blue" },
                { "type": "text", "text": " " },
                { "type": "tag", "text": "14400 BPS", "color": "gray" }
              ]
            },
            {
              "type": "rich_text_preformatted",
              "border": 0,
              "elements": [
                {
                  "type": "text",
                  "text": "+----------------------------------------+\n|   W E L C O M E   T O   N O D E  0 1   |\n+----------------------------------------+\n|  New uploads in /FILES/ANSI-PACKS/     |\n|  SysOp page: AVAILABLE                 |\n+----------------------------------------+"
                }
              ]
            }
          ]
        },
        {
          "type": "context",
          "elements": [
            {
              "type": "mrkdwn",
              "text": "CONNECT 14400/ARQ/V32/LAPM · ANSI-BBS"
            }
          ]
        }
      ]
    }
  ]
}
```

---

### Mode 3: Pure Unicode/CP437 Preformatted Text (`rich_text_preformatted`)

Minimalist text-only translation of `.ascii`/`.diz` (or ANSI-stripped `.ans` mapped from CP437 to UTF-8).

- **Required Auth:** Any (`chat:write`, Incoming Webhook, or `response_url`).
- **Chunking rule:** Split payloads > 3,000 chars across sequential `rich_text` blocks on newline boundaries (up to 50 blocks / 40,000 chars total); beyond that, switch to Mode 4 (Code Snippet).
- **Tradeoffs:** Fast, searchable, copyable, zero storage footprint; loses all color, suffers `~1.47×` line-height gaps on CP437 blocks/boxes, and wraps/clips 80-col art on narrow viewports.

```json
{
  "channel": "C0123456789",
  "text": "ASCII Art Banner",
  "blocks": [
    {
      "type": "rich_text",
      "elements": [
        {
          "type": "rich_text_preformatted",
          "border": 1,
          "elements": [
            {
              "type": "text",
              "text": "   __   _  _  ___  ___ \n  /__\\ ( \\( )/ __)(_ _)\n /(__)\\ )  ( \\__ \\ _)_ \n(__)(__)(_)\\_)(___/(____)"
            }
          ]
        }
      ]
    }
  ]
}
```

---

### Mode 4: Raw Scrollable Text Snippet Companion (`snippet_type: "text"`)

Upload CP437-to-UTF-8 decoded `.nfo`/`.ascii` (≤ 1 MB) via `files.getUploadURLExternal` with `snippet_type=text` and share via `files.completeUploadExternal`. Can be bundled in the same `files: [...]` array alongside a Mode 1a PNG so users get **both** an instant pixel-perfect visual and a horizontally scrollable, copy-pasteable raw text file.

---

## 6. Key Recommendations for `ansi_engine` Slack Adapter Architecture

1. **Auto-mode selection heuristic:**
   - `.ans` (contains SGR color codes or CP437 block/shade chars `░▒▓█▄▀`) → default to **Mode 1a/1b (PNG)**, upgrading automatically to **2-frame animated GIF** if VGA blink (`SGR 5` without iCE) is present (or **baud-rate GIF** when `--animate` is passed).
   - Pure `.ascii`/`.asc`/`.diz` with max line width **≤ 60 cols** (or ≤ 44 cols with `--mobile-safe`) and no dense CP437 block fills → default to **Mode 2 (Styled BBS Text Card)** or **Mode 3 (`rich_text_preformatted`)**, with `--image` flag to force crisp PNG rendering.
   - Wide 80-col `.nfo`/`.ascii` → default to **Mode 1a (PNG)** + optional `--with-raw` **Mode 4** text snippet companion.
2. **Always prefer `rich_text_preformatted` over `mrkdwn` triple-backticks** for text modes to eliminate HTML-entity escaping bugs (`&`, `<`, `>`) and backtick fence escapes.
3. **Never touch deprecated `files.upload`.** Implement the 3-step external upload flow cleanly with `conversations.join` fallback for `not_in_channel` on public channels and `Retry-After` backoff for HTTP `429`.
4. **Always emit opaque `#000000` dark backgrounds + 2× nearest-neighbor paletted PNGs** (and `≥ 20 ms` delta-cropped GIFs kept `< 2–5 MB`) so artwork renders razor-sharp across both Slack Light Mode and Dark Mode on Retina desktop and mobile clients.
