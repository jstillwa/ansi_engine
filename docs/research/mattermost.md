# Mattermost Platform Research for `ansi_engine`

**Target:** Translating `.ans` (CP437 + ANSI SGR/CSI + SAUCE) and `.ascii`/`.nfo`/`.diz` files—plus BBS-styled chat messages—into Mattermost posts preserving as much visual fidelity as possible across Web, Desktop, and Mobile clients.

**Verification Basis:** Findings below are verified directly against upstream Mattermost primary sources (`mattermost/mattermost` monorepo `master`, `mattermost/marked`, `mattermost/mattermost-mobile` `main`, `KaTeX/KaTeX`, and official Mattermost docs).

---

## Executive Summary & Hard Constraints

| Capability / Constraint | Exact Mattermost Behavior (Verified in Source) | Impact on `ansi_engine` |
|---|---|---|
| **Max Post Length** | `16,383` Unicode runes (`PostMessageMaxRunesV2 = 65535 / 4`) on standard/upgraded servers (`262,144` runes / `PostMessageMaxRunesV3` only on newer fresh DB schemas). `PostPropsMaxUserRunes = 760,000` runes. | Treat **`16,383` runes** as the safe cross-server ceiling for `post.message`. Webhooks auto-split overflow naively (breaking code fences); `/api/v4/posts` returns HTTP 400. |
| **Raw ANSI Escape Codes** | **Not supported** anywhere (Web, Desktop, Mobile). No `ansi` grammar in `highlight.js` whitelist; raw ESC (`0x1B`) passes through as broken literal `[31m` garbage. | Never emit raw ANSI SGR codes into Markdown or code blocks. |
| **Code Block Wrapping vs Scroll** | Bare ```` ``` ```` adds `.post-code--wrap` (`white-space: pre-wrap`) **and** runs `isLikelyMarkdown()`. **Unrecognized non-empty tag (e.g., ```` ```ascii ````)** disables wrapping (`white-space: pre; overflow-x: auto`), hides line numbers & language badge, and skips Markdown auto-detection. | **Always fence ASCII/CP437 text with ```` ```ascii ```` (or ```` ```ansi ````)**—never bare ```` ``` ```` or ```` ```text ````. |
| **Monospace Line-Height Gaps** | `.post__body` sets `line-height: 1.5`; `.post-code .hljs code` sets `font-size: 13px` (`Menlo, Monaco, Consolas, "Courier New", monospace`) with no tighter `line-height` override. | ~6.5px (~50%) vertical gaps slice CP437 block/shade/vertical box chars (`█▓▒░▄▀║│`) into horizontal stripes. |
| **Tall Post Collapse** | Web/Desktop `ShowMore` collapses posts taller than **`600px`** (~29–30 lines of 13px code). Mobile `MarkdownCodeBlock` truncates inline preview to **`4` lines** (`MAX_LINES = 4`). | Long text art requires click/tap to expand. |
| **Syntax Highlighting (`highlight.js`)** | `highlight.js 11.12.0` (`lib/core`), **65 whitelisted languages**, hard **`5,000`-char cap** (`MAX_HIGHLIGHTED_LENGTH = 5000`), 4 user-controlled themes (`GitHub`, `Solarized Dark/Light`, `Monokai`). | Only minor novelty value (`diff`, `toml`/`ini`) for tiny BBS notices; not viable for ANSI art. |
| **LaTeX / KaTeX** | **OFF by default on fresh servers** (`EnableLatex: false`). **No `$$...$$` support**—only ```` ```latex ```` / ```` ```tex ```` blocks and single-line `$...$`. KaTeX `0.19.1` with `maxExpand: 100`, `maxSize: 200`, `fleqn: true`, `trust: false`. Mobile uses **RaTeX** and clips blocks to **2 lines**. | Opt-in **only** for short ASCII-only colored BBS headers/banners on servers with `EnableLatex: true`. Unusable for CP437 block art. |
| **Inline Image Previews** | Single uploaded image: `max-width: 700px; max-height: 350px` inline (`175px` compact), full-res lightbox on click. **PNG** stays lossless (`<=1920px` untouched). **GIF** auto-plays original animation (**gotcha:** `w × h × frames <= 33.18M` px!). **WebP** converts preview to lossy JPEG / breaks animated. **SVG** disabled by default. | **Lossless PNG** (static) and **frame-capped GIF** (blink/baud-rate) via `/api/v4/files` + `/api/v4/posts` are the #1 universal full-fidelity mode. |
| **Custom Post Type Plugin** | Webapp-only plugin (no Go server binary required) via `registerPostTypeComponent('custom_ansi', ...)`. Bypasses 600px collapse; native HTML5 `<canvas>` VGA rendering on Web/Desktop. **Mobile ignores webapp plugins** and falls back to `post.message` + `file_ids` + `attachments`. | Highest ceiling on admin-controlled servers when paired with PNG/Unicode mobile fallback. |

---

## 1. Mattermost Markdown & Fenced Code Blocks

### 1.1 Exact Post Size Limits (`server/public/model/post.go`)
Mattermost validates post message length by **Unicode rune count** (`utf8.RuneCountInString`), derived at startup from the database `Posts.Message` column size:

- `PostMessageMaxRunesV1 = 4,000` (legacy pre-v5.0)
- `PostMessageMaxBytesV2 = 65,535` → **`PostMessageMaxRunesV2 = 16,383` runes** (`65535 / 4`, assuming worst-case 4-byte UTF-8). This is the documented standard ceiling and the hard limit on upgraded installations.
- `PostMessageMaxBytesV3 = 1,048,576` → `PostMessageMaxRunesV3 = 262,144` runes (newer fresh installations with larger `Posts.Message` column).
- `PostPropsMaxRunes = 800,000` / **`PostPropsMaxUserRunes = 760,000` runes** (JSON-serialized `post.props`, including `props.attachments` and custom post type payloads).

**Over-limit behavior:**
- `POST /api/v4/posts`: Rejects with **HTTP 400** (`model.post.is_valid.message_length.app_error`).
- Incoming Webhooks (`HandleIncomingWebhook` → `splitWebhookPost`): Automatically splits `text` exceeding `MaxPostSize` into consecutive posts at rune boundaries—**without closing/reopening Markdown code fences**, which corrupts fenced ASCII art. Always stay under `16,383` runes per post (an 80-col × 180-row Unicode piece is `~14,580` runes and fits in one post).

### 1.2 Monospace Rendering & The Critical Wrapping Trick (`code_block.tsx`, `_markdown.scss`)
Mattermost renders fenced code blocks via `webapp/channels/src/components/code_block/code_block.tsx`:

```tsx
const detectedMarkdown = useMemo(() => !usedLanguage && isLikelyMarkdown(code), [usedLanguage, code]);
const isMarkdownSource = SyntaxHighlighting.isMarkdownLanguage(usedLanguage) || detectedMarkdown;
const numberWrappedLines = isMarkdownSource && !searchedContent;
const wrapLines = !usedLanguage || numberWrappedLines;

let className = 'post-code';
if (wrapLines) {
    className += ' post-code--wrap';
}
```

And in `webapp/channels/src/sass/layout/_markdown.scss`:
```scss
.post-code {
    position: relative;
    overflow-x: auto;
    overflow-y: hidden;
    .hljs { display: flex; flex-direction: row; padding: 8.5px; font-size: 13px; overflow-x: auto; white-space: pre; }
    .hljs code { display: block; font-size: 13px; text-align: left; white-space: pre; }
    &.post-code--wrap .hljs code { white-space: pre-wrap; }
}
```

This creates **three distinct behaviors** depending on the fence info string:

| Fence Syntax | Wrapping Behavior | Line Numbers & Language Badge | `isLikelyMarkdown` Heuristic | Verdict for 80-col Art |
|---|---|---|---|---|
| ```` ``` ```` (bare) | **WRAPS** (`.post-code--wrap` → `white-space: pre-wrap`) | None | **Active!** ASCII art with `#`, `-`, `*`, `>`, `\|` can be misdetected as Markdown and auto-rendered! | **NEVER USE** — destroys 80-col alignment in RHS threads / narrow windows. |
| ```` ```text ```` or ```` ```txt ```` | **Horizontal scroll** (`white-space: pre`) | **Shows 36px line-number gutter + `Text` badge** (for ≤5,000 chars) | Disabled | Poor — wastes 48px+ width on line numbers and clutters art. |
| ```` ```ascii ```` or ```` ```ansi ```` or ```` ```bbs ```` (unrecognized non-empty tag) | **Horizontal scroll** (`white-space: pre; overflow-x: auto`) | **NONE** (`canHighlightCode` returns `false`) | Disabled (`!usedLanguage` is `false`) | **OPTIMAL!** Clean horizontal scroll, zero line numbers, zero badge, zero Markdown misdetection. |

**Viewport width for 80 columns:**
- `.post-code .hljs code` uses `font-size: 13px` in `Menlo, Monaco, Consolas, "Courier New", monospace` (inherited from Bootstrap + matching `.post-code__line-numbers`).
- At `13px`, each monospace glyph is ~`7.8px` wide → **80 columns ≈ `624px`** (+ `17px` horizontal padding = `~641px`).
- Mattermost's centered post column (`.center { max-width: 1028px; }`) fits **80 columns comfortably without scrolling** on standard desktop monitors, while narrower panes (RHS thread sidebar ~`400px`, split windows) gracefully show a horizontal scrollbar instead of wrapping when using ```` ```ascii ````.
- **Mobile (`mattermost-mobile`)**: `MarkdownCodeBlock` uses `overflow: 'scroll'` (prevents wrapping) but **truncates inline display to `MAX_LINES = 4`** (`+N more lines`), requiring the user to tap to open the full-screen scrollable code viewer.
- **Desktop/Web Collapse (`show_more.tsx`)**: Any post taller than **`MAX_POST_HEIGHT = 600px`** collapses with a fade gradient and a "Show more" button. At `13px × 1.5 = 19.5px/line`, posts taller than **~29–30 lines** auto-collapse until expanded.

### 1.3 Line-Height Gaps on CP437 Unicode Box-Drawing & Block Characters
- `.post__body` (`_post.scss` line 811) explicitly sets **`line-height: 1.5`**, and `.post-code .hljs code` (`_markdown.scss`) sets `font-size: 13px` **without** resetting `line-height` to `1.0`.
- Result: Each row occupies `19.5px` vertically while standard desktop monospace fonts (`Menlo`, `Consolas`, `Courier New`) draw CP437 block/box glyphs (`█▓▒░▄▀╔═╗║│`) at `~13–15px` height, leaving **~4.5–6.5px blank gaps between every row**.
- **Visual impact:**
  - Full/half-block pixel art (`█`, `▀`, `▄`, `░`, `▒`, `▓`) breaks into horizontally striped "Venetian blinds"; half-block pixel mosaics cannot connect vertically.
  - Box-drawing frames (`╔═══╗`, `┌───┐`) have crisp horizontal lines (`═`, `─`), while vertical borders (`║`, `│`) show slight dashes/breaks between rows—still legible for retro BBS frames and `.nfo`/`.diz` layouts, but unsuitable for dense shaded ANSI art.

### 1.4 Highlight.js Whitelist & Syntax Color Tricks (`syntax_highlighting.tsx`, `constants.tsx`)
Mattermost bundles **`highlight.js` `11.12.0`** via `highlight.js/lib/core` with an explicit lazy-loaded whitelist of **65 languages** and two hard constraints:
1. **`MAX_HIGHLIGHTED_LENGTH = 5000`**: Code blocks longer than 5,000 characters bypass `highlight.js` entirely and render as escaped plain text.
2. **User-controlled Code Themes**: Mattermost supports 4 code themes (**GitHub**, **Solarized Dark**, **Solarized Light**, **Monokai**) chosen per user under *Settings > Display > Theme*. The sender cannot force a theme.
3. **Not in whitelist**: `ansi`, `fix`, `http`, `accesslog`, `dos`, `ini` (only via `toml` alias which loads `highlight.js/lib/languages/ini`).

**Potentially useful trick languages (≤5,000 chars only, always shows line-number gutter):**
- ```` ```diff ```` (`patch`, `udiff`): Most reliable pseudo-color trick. Lines starting with `+` render green (`.hljs-addition`), `-` render red (`.hljs-deletion`), `@@ ... @@` render blue/cyan (`.hljs-meta`). Useful only for short BBS status/alert cards where leading `+`/`-` characters are acceptable.
- ```` ```toml ```` (backed by `highlight.js/lib/languages/ini`): Colors `[SECTION]` headers, `key = "string"`, numbers, and `# comments` differently—decent for stylized BBS system headers / NFO metadata blocks.
- ```` ```yaml ```` / ```` ```bash ```` / ```` ```makefile ````: Minor keyword/comment/string tinting for mock terminal transcripts.
- **Conclusion:** Syntax-highlighting tricks cannot represent arbitrary ANSI color cells and force a line-number gutter. Use only as a playful optional preset for tiny text alerts.

### 1.5 Confirmation on Raw ANSI Escape Codes
- **Confirmed unsupported.** Neither `mattermost/marked`, `CodeBlock`, `syntax_highlighting.tsx`, nor `mattermost-mobile` parses ANSI CSI/SGR (`\x1b[...m`) sequences.
- Pasting raw `.ans` escape codes into posts or code blocks outputs garbled literal `[0;1;36m` fragments (with invisible or replacement `\x1b` control characters). Note that Mattermost's own CLI (`mmctl`) actively strips ANSI escape sequences from post text via `printer.SanitizeForTerminal` (CVE-2026-3108).

---

## 2. Mattermost LaTeX / KaTeX Math Blocks

### 2.1 Delimiters & Default Configuration (Critical Corrections)
1. **No `$$...$$` display math support!** Verified directly in `mattermost/marked` (`lib/marked.js` line 506) and `webapp/channels/src/utils/markdown/renderer.tsx` (line 35):
   - **Block LaTeX** is ONLY triggered by fenced code blocks tagged **`latex`** or **`tex`**:
     ````markdown
     ```latex
     \colorbox{#0000AA}{\textcolor{#FFFF55}{\texttt{ WELCOME TO THE BBS }}}
     ```
     ````
     *(Tags `latexcode` and `texcode` intentionally render raw syntax-highlighted LaTeX source instead of compiling it.)*
   - **Inline LaTeX** is ONLY single-dollar `$...$` parsed by:
     ```js
     inlinelatex: /^\$([^\$\n]+)\$(?!\w)/
     ```
     It **cannot span newlines**, **cannot contain `$`**, and **cannot be immediately followed by an alphanumeric/underscore (`\w`)**. `$$...$$` fails to match because the inner capture `[^\$\n]+` requires at least one non-`$` character.

2. **Disabled by default on new Mattermost deployments!** Verified in `server/public/model/config.go` (lines 1040–1050) and `latex_inline/index.ts`:
   - `ServiceSettings.EnableLatex` (`MM_SERVICESETTINGS_ENABLELATEX`): Defaults to **`false` on fresh deployments** (`true` only on legacy upgraded deployments). Mattermost docs explicitly warn against enabling it in workspaces with untrusted users.
   - `ServiceSettings.EnableInlineLatex` (`MM_SERVICESETTINGS_ENABLEINLINELATEX`): Defaults to `true`, **but** `latex_inline/index.ts` enforces:
     ```ts
     enableInlineLatex: config.EnableLatex === 'true' && config.EnableInlineLatex === 'true'
     ```
     Therefore, **both block and inline LaTeX are OFF by default on fresh installs**. When disabled, ```` ```latex ```` degrades to an ugly raw syntax-highlighted code block exposing all `\textcolor`/`\colorbox` markup.

### 2.2 Mattermost's Exact KaTeX Configuration (`latex_block.tsx`, `latex_inline.tsx`)
Mattermost Web/Desktop bundles **KaTeX `0.19.1`** and invokes `katex.renderToString(content, katexOptions)` with:

```ts
const katexOptions: KatexOptions = {
    throwOnError: false,
    displayMode: true,  // false in LatexInline
    maxSize: 200,       // caps \rule, \kern, \hspace, etc. at 200em
    maxExpand: 100,     // VERY strict macro expansion cap (KaTeX default is 1000)
    fleqn: true,        // left-aligned display equations (good for banners!)
    // trust: false (default) -> blocks \htmlStyle, \htmlClass, \url, \href, \includegraphics
    // strict: "warn" (default)
};
```

### 2.3 What Commands Work vs. Break for BBS Headers & ANSI Art

| KaTeX Command | Works in Mattermost? | Exact Behavior & Quirks |
|---|---|---|
| `\textcolor{#RRGGBB}{...}` / `\color{#RRGGBB}` | **Yes** | Full 24-bit hex RGB (`#55FFFF`, `#FF5555`, etc.) + CSS named colors; `allowedInText: true`. |
| `\colorbox{#BG}{text}` / `\fcolorbox{#BD}{#BG}{text}` | **Yes (with major caveat)** | Runs in **text mode**. KaTeX hardcodes `fboxsep` (`3pt` padding on all 4 sides via `.boxpad` in `enclose.ts`) and **does not support `\setlength{\fboxsep}{0pt}`**. Excellent for **full-banner headers or pill badges**; unusable for adjacent multi-cell ANSI pixel grids because every box bloats by `6pt` horizontally & vertically. |
| `\texttt{...}` / `\text{...}` | **Yes (ASCII only)** | Uses `KaTeX_Typewriter` monospace font. Spaces collapse unless escaped (`\ `, `~`, or `\text{\ \ }`). TeX metacharacters (`# $ % & _ { } ~ ^ \`) must be escaped. **CRITICAL:** `KaTeX_Typewriter` lacks CP437 box-drawing (`╔═╗║`) and block (`░▒▓█▄▀`) glyphs—they fall back to OS proportional/system fonts with mismatched widths and baseline shifts, breaking column alignment! |
| `\begin{array}{l} ... \\[-0.35em] ... \end{array}` | **Yes** | Multi-line left-aligned stacking with tunable negative row spacing (`\\[-0.35em]`) to close vertical gaps! |
| `\rule{w}{h}` | **Yes (≤ `200em`)** | Draws solid colored rectangles (`\textcolor{#FF0000}{\rule{0.55em}{1.0em}}`) **without** `\colorbox`'s 3pt padding! Allows small pixel-art / ANSI color bars (`\raisebox` + `\rule`), though verbose. |
| `\def` / `\newcommand` macros | **Severely capped** | `maxExpand: 100` blows up after ~30–100 macro invocations with a red error (`Too many expansions: infinite loop or need to increase maxExpand setting`). Emit literal `\textcolor` / `\rule` directly instead of macros. |
| `\htmlStyle` / `\htmlClass` | **Blocked** | `trust` defaults to `false`. |

### 2.4 Additional Hard Quirks for KaTeX Mode
- **Character budget explosion:** Each color transition costs ~30–40 chars (`\textcolor{#55FFFF}{\texttt{...}}`). A dense 80×25 full-color ANSI easily requires `40,000–80,000` chars—**2.5× to 5× over Mattermost's `16,383`-rune limit**. Only small ASCII-only colored banners (1–12 lines) or run-length-compressed mini-logos fit comfortably.
- **Mobile divergence (`mattermost-mobile`):** Mobile does **not** run KaTeX—it uses **`ratex-react-native`** (native Rust RaTeX engine), **clips ```` ```latex ```` blocks to `MAX_LINES = 2` lines inline** (`splitLatexCodeInLines` on `\\`), and has partial/inconsistent `\colorbox` and non-ASCII glyph behavior compared to web KaTeX.
- **Verdict:** Treat KaTeX as an **opt-in "BBS Colored Banner / Header" mode** strictly for short ASCII banners when the user explicitly opts in knowing `EnableLatex: true` on their server. Never use it as the default `.ans` renderer.

---

## 3. Message Attachments, Delivery APIs, and Inline Image Preview Behavior

### 3.1 Message Attachments (`server/public/model/message_attachment.go`, `_webhooks.scss`)
Mattermost supports Slack-compatible rich Message Attachments across **Incoming Webhooks**, **Slash Commands**, and **Bot/PAT REST API (`POST /api/v4/posts` via `props.attachments`)**:
- **`color`**: Any 6-digit hex (`#00AAAA`, `#FF55FF`) or `"good"` (`#00c100`), `"warning"` (`#dede01`), `"danger"` (`#e40303`) → renders a crisp **4px left border bar** (`.attachment__container`).
- **Layout fields**: `fallback`, `pretext`, `author_name`/`author_icon`/`author_link`, `title`/`title_link`, `text`, `fields` (`[{title, value, short: true}]` for two-column BBS metadata grids), `image_url`, `thumb_url`, `footer`/`footer_icon`, `ts`, and `actions` (interactive buttons/menus).
- **Rich Markdown inside `text` & `fields`**: Full Mattermost Markdown including **GFM Markdown tables** (`| Key | Value |`), fenced ```` ```ascii ```` code blocks, bold/italic, and custom emoji.
- **Size limits**: Stored inside `post.props` (`PostPropsMaxUserRunes = 760,000` runes). Multiple attachments can be stacked in one post (e.g., color-coded multi-bar BBS cards!).
- **Attachment image cap (`_webhooks.scss`)**: `image_url` renders inside `.attachment__image-container` (`max-width: 500px`) and `.attachment__image` (`max-height: 300px`)—**smaller** than single uploaded files (`700×350`) and requires a publicly/internally reachable HTTP(S) URL (routed through Mattermost's Image Proxy if enabled).

### 3.2 Delivery Channels Compared

| Mechanism | Auth / Setup | File Upload (`file_ids`) | `props.attachments` | Custom Post `type` (`custom_*`) | Username / Icon Override | Key Limits / Quirks |
|---|---|---|---|---|---|---|
| **Bot / PAT REST API** (`/api/v4/files` + `/api/v4/posts`) | `Bearer <token>` (Bot account recommended; PAT for personal CLI) | **Yes** (local PNG/GIF, up to 100 MiB, 10 files/post) | **Yes** (`props.attachments`) | **Yes** (`type: "custom_ansi"` allowed for any user/bot!) | Bot has own display name & avatar | **Best overall mechanism.** Works in public, private, DM, and threads (`root_id`). Strict `16,383` rune validation (HTTP 400 on overflow). |
| **Incoming Webhooks** (`/hooks/<id>`) | Single webhook URL (zero OAuth) | **No** (external `image_url` or Markdown `![](url)` only) | **Yes** (`attachments`) | **Yes** (`type: "custom_*"`; note: if `attachments` is non-empty, server overrides `post.Type` to `slack_attachment`—use `props.type = "custom_ansi"` instead!) | Yes (`username`, `icon_url`, `icon_emoji` if server permits) | Auto-splits `text > MaxPostSize` naively (breaks code fences). Great for pure text/BBS-card/hosted-image modes. |
| **Slash Commands** | HTTP callback server + Command token | **No** in JSON response (use Bot token async to upload files) | **Yes** (`attachments`) | **Yes** (`type: "custom_*"`) | Yes (`username`, `icon_url`) | Supports `response_type: "in_channel" \| "ephemeral"` and **`extra_responses`** array (multiple posts per invocation!). Fast HTTP timeout (~3s recommended; use `response_url` for delayed posts). |

### 3.3 Inline PNG / GIF / WebP / SVG Preview Behavior (Verified in `file.go`, `imaging/`, `single_image_view.tsx`, `_files.scss`)

1. **Single File vs. Multiple Files (`SingleImageView` vs `FileAttachmentList`)**:
   - **1 image attached (`file_ids.length === 1`)**: Renders large inline via `SingleImageView`:
     - Container: `max-width: 700px`; image: **`max-height: 350px`** (`175px` in Compact Display mode).
     - Clicking opens the full-resolution `FilePreviewModal` lightbox (zoomable, scrollable, downloadable).
     - If `height / width > 20` (`DISPROPORTIONATE_HEIGHT_RATIO = 20`, e.g., 640px wide × >12,800px tall), `SingleImageView` adjusts min-preview behavior.
   - **2–10 images attached (`MAX_UPLOAD_FILES = 10`)**: Switches from `SingleImageView` to small horizontal attachment cards (`120×100` thumbnails). **Design rule:** Always post **1 image per post** for inline visibility (or slice tall ANSI art across sequential posts / thread replies).

2. **Format-by-Format Server Pipeline (`server/channels/app/file.go` & `imaging/`)**:
   - **PNG — BEST FOR STATIC ANSI ART:**
     - Resolution check: `width × height <= MaxImageResolution` (default `7680 × 4320 = 33,177,600` px; an 80-col × 2,000-row art at 8×16 = `640×32,000 = 20.48 MP` fits!).
     - Preview generation (`imaging/preview.go`): `GeneratePreview` **only resizes if `width > 1920px`**! For widths `<= 1920px` (standard 80-col VGA `640px`, 9px-wide `720px`, or 2× HiDPI `1280px`/`1440px`), the preview stays **1:1 pixel-exact** and is encoded as **lossless PNG** (`if imgType == "png" { EncodePNG }`).
     - **Sharp inline sizing tip:** An 80-col × 22-row banner at 8×16 (`640×352px`) or 80×25 at 8×14 (`640×350px`) fits inside `700×350px` at **native 1:1 pixel sharpness** inline with zero browser downscaling blur! Tall ANSI art (`640×1600+`) scales down proportionally inline (`140×350`) and displays pixel-sharp in the click-to-open lightbox.
     - **Theme tip:** Always bake an **opaque black (`#000000`) or dark CRT (`#0A0A0E`) background** (never transparent!) so art renders authentically on both Light and Dark Mattermost themes.
   - **GIF — BEST FOR ANIMATED BLINK / BAUD-RATE DRAW-IN:**
     - `file.go` line 935 explicitly sets `HasPreviewImage = false` for `image/gif`, so Web/Desktop clients serve the **raw original animated GIF** directly (`fileURL`) and **auto-play inline**! (Server still creates static JPEG thumb/preview for mobile thumbnails.)
     - **CRITICAL GOTCHA (`imaging/decode.go` `enforceGIFResolutionLimit`)**: Mattermost enforces **`width × height × frame_count <= MaxImageResolution` (33,177,600 px default)**!
       - Example: At `640×400` (`256,000` px/frame), maximum allowed frames = **129 frames**.
       - At `640×800` (`512,000` px/frame), maximum allowed frames = **64 frames**.
       - Exceeding this returns **HTTP 400** (`ErrResolutionLimit`). Classic ANSI **blink animation only needs 2 frames** (completely safe at any height up to 16,000px); simulated **baud-rate draw-in GIFs** must dynamically compute `max_frames = floor(30_000_000 / (w * h))` (e.g., cap at 30–60 frames).
   - **WebP — AVOID ON MATTERMOST:**
     - Static WebP decodes via `golang.org/x/image/webp`, then `file.go` (`imgType != "png"`) encodes `_preview` as **lossy JPEG quality 90**, introducing ugly ringing/blur around 1px VGA glyphs.
     - Animated WebP is unsupported by `x/image/webp` (`DecodeConfig` fails), leaving `width = 0, height = 0` → `isEmptyImage(fileInfo)` triggers in `SingleImageView` and **degrades to a generic file download pill** instead of an inline preview!
   - **SVG — AVOID AS DEFAULT:**
     - `ServiceSettings.EnableSVGs` defaults to **`false`** on fresh deployments; when disabled, SVGs show as generic non-previewable file attachments.

---

## 4. Mattermost Custom Post Type Plugin (`registerPostTypeComponent`)

### 4.1 Architecture & Feasibility
Mattermost allows a **webapp-only plugin** (verified in `server/public/model/manifest.go`: `HasServer()` is optional; `plugin.json` only requires `"webapp": {"bundle_path": "webapp/dist/main.js"}`—zero Go backend needed!) to register custom React components in `webapp/channels/src/plugins/registry.ts`:

- **`registry.registerPostTypeComponent('custom_ansi', AnsiPostComponent)`**: Renders a custom React component whenever `post.type === 'custom_ansi'` (or `post.props.type === 'custom_ansi'`).
- **`registry.registerFilePreviewComponent(override, AnsiFilePreview)`** *(bonus hook!)*: Intercepts `.ans`, `.asc`, `.nfo`, and `.diz` file attachments in Mattermost's File Preview Modal to render them natively on a CP437 VGA `<canvas>`!

**Who can create `custom_ansi` posts?**
Verified in `server/channels/api4/post.go`, `server/public/model/post.go`, and `server/channels/app/webhook.go`:
- `createPostChecks` only blocks `system_*` post types.
- `Post.IsValid` explicitly permits any `strings.HasPrefix(o.Type, "custom_")`.
- Therefore, **any Bot, PAT, User, Slash Command, or Incoming Webhook** can post `type: "custom_ansi"` with up to **`760,000` runes** of structured ANSI/cell/base64 `.ans` data in `post.props`!

### 4.2 What a Webapp Plugin Unlocks (Web & Desktop)
- **True native HTML5 `<canvas>` CP437 rendering** using an embedded 8×16 / 9×16 IBM VGA bitmap font (bundled directly inside JS as a `Uint8Array` — zero external font CDN calls, zero CSP issues!).
- **Bypasses `ShowMore` 600px collapse** (`post_message_view.tsx` lines 140–152 returns `<PluginComponent>` early before `<ShowMore>`), allowing full-height tall ANSI art with native crisp `image-rendering: pixelated` scaling and interactive zoom/CRT-scanline/iCE-blink toggles.
- **Full SAUCE metadata inspector** (Title, Author, Group, Date, Font, Width×Height) and copy-as-Unicode / download-`.ans` / export-PNG buttons.
- **Zero server image storage overhead** (raw `.ans` compressed in `post.props` is typically 2–30 KB).

### 4.3 Effort & Hard Limitations
- **Implementation effort:** Low-to-moderate (**~1–2 days**) for a self-contained TypeScript/React webapp-only plugin (`plugin.json` + webpack/esbuild bundle → `.tar.gz`), especially if sharing the ANSI parser/font renderer with `ansi_engine` (if built in TypeScript/WASM).
- **Hard Limitations:**
  1. **Mobile Apps (iOS & Android) do NOT execute webapp plugins.** Verified in `mattermost-mobile`: mobile ignores `registerPostTypeComponent` and falls back to rendering `post.message`, `post.file_ids`, and `post.props.attachments`.
     - **Clean Mitigation (Dual-Payload Post):** Populate `type: "custom_ansi"` + `props.ansi` for Web/Desktop **AND** include a crisp PNG in `file_ids` (or ```` ```ascii ```` fallback in `post.message`). Web/Desktop renders the live interactive Canvas (can suppress duplicate image or render above it); Mobile seamlessly displays the fallback PNG/Unicode!
  2. **Admin Deployment Gate:** Installing plugins requires System Admin privileges (`PluginSettings.EnableUploads: true` or server filesystem access). Not usable by regular users on locked-down enterprise/cloud Mattermost workspaces.

---

## 5. Existing Open-Source Prior Art in Mattermost

A survey of GitHub, the Mattermost Marketplace, Mattermost Community Forums, and Mattermost Issues shows **no established open-source Mattermost plugin or engine dedicated to `.ans` / CP437 ANSI art or BBS-styled posting**:

- **Direct ANSI art / terminal color plugins:** Effectively absent. GitHub searches for `mattermost ansi` return Ansible deployment roles (`tjtoml/mattermost-ansible`) and Mattermost's own `mmctl` terminal escape sanitization fix (CVE-2026-3108). Community feature requests for native Markdown text colors and ANSI code-block rendering remain unimplemented in core Mattermost.
- **Adjacent / Reusable Prior Art:**
  - **`SpikeTings/Mermaid` (GitHub):** A Mattermost plugin rendering Mermaid.js diagrams inline from `props` using `registerPostTypeComponent`—validates the exact architectural pattern for a `custom_ansi` webapp plugin.
  - **CLI/Chat Bots with FIGlet / Cowsay (e.g., `chatgpt-mattermost-bot`, custom webhook scripts):** Use `figlet`/`pyfiglet` inside Markdown code blocks for simple monochrome ASCII headers, without CP437, ANSI color, SAUCE, or image rendering.
- **Takeaway:** `ansi_engine` fills a genuine ecosystem gap on Mattermost.

---

## 6. Ranked Feasible Output Modes for Mattermost

### Rank 1: Crisp Lossless PNG + Animated GIF via Bot/PAT REST API *(Recommended Default for `.ans` Art)*
- **What it delivers:** 100% authentic IBM VGA 8×16/9×16 CP437 glyphs, full 16-color/iCE/256/TrueColor palette, zero line-height gaps, optional CRT scanlines, authentic 2-frame blink or frame-capped baud-rate draw-in GIFs, and **identical rendering across Web, Desktop, iOS, and Android** with **zero admin plugins**.
- **Optional BBS Upgrade:** Attach a `props.attachments` card with hex `color` sidebar + SAUCE metadata (`Title`, `Author`, `Group`, `Font`, `Dimensions`) in `fields` alongside the uploaded image!
- **Tradeoffs:** Requires Bot Token or PAT (cannot upload binaries via pure Incoming Webhook); tall art (`>350px`) scales down inline until clicked to open full-res lightbox (mitigate by slicing tall art into sequential posts if desired, or designing banners at `640×350` for 1:1 inline sharpness); animated GIFs must enforce `w × h × frames <= 33,177,600`.
- **Exact API Flow:**
  ```bash
  # Step 1: Upload crisp opaque-black PNG (or frame-capped animated GIF)
  curl -X POST "https://mm.example.com/api/v4/files" \
    -H "Authorization: Bearer $MM_TOKEN" \
    -F "channel_id=$CHANNEL_ID" \
    -F "files=@artwork.png"
  # -> returns {"file_infos": [{"id": "FILE_ID_26CHARS", ...}]}

  # Step 2: Create post with single image + optional BBS SAUCE metadata card
  curl -X POST "https://mm.example.com/api/v4/posts" \
    -H "Authorization: Bearer $MM_TOKEN" \
    -H "Content-Type: application/json" \
    -d '{
      "channel_id": "'"$CHANNEL_ID"'",
      "message": "",
      "file_ids": ["FILE_ID_26CHARS"],
      "props": {
        "attachments": [{
          "color": "#00AAAA",
          "author_name": "ACiD Productions",
          "title": "CYBERNET BBS :: 1994",
          "fields": [
            {"title": "Author", "value": "Rad Man", "short": true},
            {"title": "Specs", "value": "80x25 • IBM VGA • iCE", "short": true}
          ],
          "footer": "Rendered by ansi_engine • Click image for 1:1 zoom"
        }]
      }
    }'
  ```

### Rank 2: BBS-Styled Attachment Card + Unicode CP437 ```` ```ascii ```` Code Block *(Best Zero-Upload / Webhook / Text-Only Mode)*
- **What it delivers:** Copy-pasteable pure Unicode CP437 text inside a ```` ```ascii ```` fenced code block (activating Mattermost's horizontal-scroll / no-line-numbers / no-Markdown-autodetect path), framed by a hex-colored Message Attachment sidebar, Markdown table or `short: true` fields, and BBS-style headers. Ideal for `.ascii`, `.nfo`, `.diz`, and BBS-feel notifications/messages.
- **Tradeoffs:** Monochrome inside the code block (color only on the 4px attachment sidebar); `line-height: 1.5` introduces ~6.5px vertical gaps on block/box characters; `16,383` rune limit; collapses >600px on Web (~30 lines) and >4 lines on Mobile.
- **Exact Incoming Webhook Payload (also valid via `POST /api/v4/posts` under `props.attachments`):**
  ```json
  {
    "username": "SYSOP // CYBERNET BBS",
    "icon_emoji": "pager",
    "attachments": [
      {
        "fallback": "CYBERNET BBS Bulletin",
        "color": "#55FFFF",
        "title": "═══ SYSTEM BULLETIN #042 ═══",
        "text": "```ascii\n╔══════════════════════════════════════════════════════════════╗\n║  NODE 01: ONLINE (33.6k)   NEW FILES: 14   CALLERS: 1,337   ║\n╚══════════════════════════════════════════════════════════════╝\n```",
        "fields": [
          {"title": "Node", "value": "`01 / 04`", "short": true},
          {"title": "Status", "value": "`READY`", "short": true}
        ],
        "footer": "ANSI Engine • CP437 Unicode Mode"
      }
    ]
  }
  ```

### Rank 3: Webapp-Only Custom Post Type Plugin (`custom_ansi`) + Mobile Fallback *(Highest Ceiling for Self-Hosted Admins)*
- **What it delivers:** Native interactive HTML5 `<canvas>` CP437/VGA rendering directly inside Web & Desktop posts (full-height without 600px collapse, real blink, CRT scanlines, zoom, SAUCE metadata, plus optional `.ans` attachment viewer via `registerFilePreviewComponent`), paired with a fallback PNG `file_id` or ```` ```ascii ```` `message` for iOS/Android mobile clients.
- **Tradeoffs:** Requires System Admin plugin upload (`PluginSettings.EnableUploads: true`); does not execute on Mobile apps (mitigated cleanly by dual payload).
- **Exact API Payload (`POST /api/v4/posts`):**
  ```json
  {
    "channel_id": "CHANNEL_ID",
    "type": "custom_ansi",
    "message": "```ascii\n[CP437 Unicode fallback for mobile / non-plugin clients]\n```",
    "file_ids": ["OPTIONAL_FALLBACK_PNG_ID"],
    "props": {
      "ansi_version": 1,
      "encoding": "cp437",
      "cols": 80,
      "rows": 25,
      "ice_colors": true,
      "font": "IBM_VGA_8x16",
      "sauce": {"title": "CYBERNET", "author": "Rad Man", "group": "ACiD"},
      "raw_ans_b64": "<base64-encoded .ans payload>"
    }
  }
  ```

### Rank 4 (Opt-In Niche): KaTeX Colored BBS Banners (` ```latex ` / `$...$`)
- **What it delivers:** Real 24-bit RGB foreground (`\textcolor{#HEX}{...}`) and background (`\colorbox{#HEX}{...}`) ASCII text banners in pure Markdown text—**no image upload or plugin needed**.
- **Hard Prerequisites & Tradeoffs:** **Only works if System Admin enabled `ServiceSettings.EnableLatex = true`** (OFF by default on fresh installs!); ASCII characters only (CP437 box/block chars lose monospace alignment); `\colorbox` adds unremovable 3pt padding; `maxExpand: 100` prevents macros; `16,383` rune limit caps dense art; Mobile RaTeX clips blocks to 2 lines.
- **Exact Payload Example (short ASCII BBS header):**
  ````markdown
  ```latex
  \begin{array}{l}
  \colorbox{#0000AA}{\textcolor{#FFFF55}{\texttt{\ ===\ CYBERNET\ BBS\ ::\ NODE\ 01\ ===\ }}} \\[-0.1em]
  \textcolor{#55FFFF}{\texttt{SYSOP:\ }}\textcolor{#FFFFFF}{\texttt{RAD\ MAN\ \ \ }}\textcolor{#55FF55}{\texttt{[33.6k\ CONNECT]}}
  \end{array}
  ```
  ````

### Rank 5 (Novelty Fallback): Highlight.js Pseudo-Color Code Blocks (` ```diff ` / ` ```toml `)
- **What it delivers:** Zero-dependency minimal syntax coloring (e.g., green `+` / red `-` lines in ```` ```diff ```` or `[HEADER]` + `key = "val"` in ```` ```toml ````) that works on 100% of Mattermost servers without plugins, images, or LaTeX.
- **Tradeoffs:** Capped at `5,000` chars; colors vary across user themes (`GitHub`/`Monokai`/`Solarized`); forces line-number gutter; requires visible syntax punctuation.

---

## Summary Recommendation for `ansi_engine` Architecture

1. **Primary Mattermost renderer (`--mode image`):** Render CP437 VGA bitmap PNG (opaque dark background, `<=1920px` width, `640×350` target for banners or optional tall-art tile slicing) and frame-capped animated GIF (`w × h × frames <= 30M` safety margin), delivered via Bot/PAT REST API (`/api/v4/files` + `/api/v4/posts`) with optional SAUCE `props.attachments` BBS card. **Never output WebP or SVG for Mattermost.**
2. **Primary text-only renderer (`--mode text` / `--mode bbs-card`):** Emit UTF-8 CP437 Unicode wrapped in an **unrecognized fence tag (```` ```ascii ````)** inside a hex-colored Message Attachment (`props.attachments`), keeping each post under `16,383` runes.
3. **Optional opt-in extras:**
   - `--mode katex-banner`: Short ASCII-only colored headers via ```` ```latex ```` (`\colorbox` + `\textcolor` + `\texttt` + `\begin{array}{l}`), gated behind an explicit flag warning that `EnableLatex` must be enabled server-side.
   - Optional companion webapp-only Mattermost plugin (`custom_ansi` + `.ans` file previewer) for self-hosted workspaces wanting native zero-upload Canvas ANSI rendering with mobile fallback.
