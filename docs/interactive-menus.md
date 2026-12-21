# Interactive BBS Menus Guide

`ansi_engine` builds CRT-style BBS menu screens with FIGlet banners, CP437 frames, DOS drop shadows, colored `[K]` hotkeys, and a moving VGA lightbar. It wires each screen to native buttons in Slack and Mattermost.

![Interactive CYBERNET BBS CRT main menu PNG with lightbar highlight](images/menu_main.png)

---

## Full-Screen CRT PNG vs. Hybrid Mode

`ansi-engine menu` and `ansi-engine serve-menu` support two layouts. Select a layout with `--mode full` (default) or `--mode hybrid`.

| Aspect | Full-Screen CRT PNG (`--mode full`) | Hybrid Mode (`--mode hybrid`) |
|---|---|---|
| **Display** | Renders the full framed menu, FIGlet header, items, prompt, and lightbar as one IBM VGA PNG (`image` block on Slack, `attachments[0].image_url` on Mattermost) | Shows an optional banner PNG (`?banner=1` in `serve-menu`) above a native text menu body (`rich_text_preformatted` on Slack, ```` ```ascii ```` on Mattermost) |
| **Buttons** | Native hotkey buttons (`[M] Message Bases`, `[F] File Areas`) below the CRT image | Same native hotkey buttons below the text menu body |
| **Visual Output** | 16-color IBM VGA palette, connected CP437 borders, DOS `▒` drop shadows, lightbar highlight, and optional scanlines | Monochrome text body with `1.47x` to `1.5x` line gaps and Slack's `44`-column mobile limit, paired with a color banner PNG |
| **Copy and Search** | Uses `alt_text` and button labels for text search | Menu labels and descriptions stay selectable UTF-8 text |
| **Image Hosting** | Requires `--image-url` or Slack `--slack-file-id` | Optional (works without image hosting when `--image-url` is empty) |

- Choose `--mode full` when `serve-menu` runs behind a reachable HTTPS URL and you want full-color CRT lightbar redraws.
- Choose `--mode hybrid` when you want selectable text menus, Slack modals, or webhook menus without hosting a live PNG server.

---

## Menu Spec JSON Schema (`examples/bbs_menu.json`)

`--spec` accepts a multi-screen menu tree with a `screens` map. It also accepts a flat single-screen JSON file with `items` at the top level.

### Top-Level Fields (`menuTreeSpec`)

| Field | Type | Default | Description |
|---|---|---|---|
| `title` | `string` | `""` | Default menu title inherited by screens that omit `title` |
| `author` | `string` | `""` | Default SAUCE Author (`<= 20` chars) |
| `group` | `string` | `""` | Default SAUCE Group (`<= 20` chars) |
| `default_screen` | `string` | `"main"` (or first sorted key) | Initial screen ID when `--screen` is omitted |
| `theme` | `string` | `"classic-bbs"` | Default VGA theme: `classic-bbs`, `amber`, `green-crt`, `ice-blue`, or `cyber` |
| `frame` | `string` | `"double"` | Default CP437 frame: `single`, `double`, `mixed-h`, `mixed-v`, `block`, or `none` |
| `shadow` | `bool` | `false` | Draws a DOS `▒` drop shadow inside `width` |
| `width` | `int` | `68` | Default canvas width in columns (`>= 12`) |
| `columns` | `int` | `2` | Default item columns (`1` or `2`) |
| `screens` | `map[string]Screen` | (optional) | Map of screen IDs to screen objects. Omit for one flat screen |

### Screen Fields (`screens.<id>`)

Each screen inherits unset `title`, `theme`, `frame`, `shadow`, `width`, `columns`, `author`, and `group` fields from the top level.

| Field | Type | Description |
|---|---|---|
| `id` | `string` | Optional screen ID (defaults to its map key) |
| `title` | `string` | Title inside the top frame border |
| `subtitle` | `string` | Subtitle below the banner. Supports BBS color codes (`\|00` to `\|31`, `@X`, Ctrl-A) |
| `banner` | `string` | Optional FIGlet banner text above the subtitle |
| `banner_font` | `string` | FIGlet font: `standard`, `small`, `slant`, or `banner` (empty auto-fits) |
| `theme` | `string` | Screen-level VGA theme override |
| `frame` | `string` | Screen-level CP437 frame override |
| `shadow` | `bool` | Screen-level drop shadow toggle |
| `width` | `int` | Screen-level canvas width in columns |
| `columns` | `int` | `1` or `2` columns for menu items |
| `selected` | `int` | Initial 0-based lightbar index (`-1` hides the lightbar) |
| `prompt` | `string` | Bottom prompt (auto-generated from item hotkeys when empty) |
| `footer` | `string` | Status text inside the bottom frame border |
| `items` | `[]MenuItem` | Ordered list of menu options |

### Item Fields (`items[]`)

| Field | Type | Description |
|---|---|---|
| `key` | `string` | Hotkey shown in `[K]` and matched by keyboard input in the browser demo |
| `label` | `string` | Item and button label |
| `description` | `string` | Secondary text shown beside the item on the CRT canvas |
| `action_id` | `string` | Callback ID (Slack `action_id`; sanitized to `[A-Za-z0-9]+` for Mattermost) |
| `value` | `string` | Value sent inside callback payloads |
| `target` | `string` | Target screen ID in `screens` to open on click. Omit for leaf actions |
| `style` | `string` | Optional button style (`primary` or `danger` on Slack; `default`, `primary`, `success`, `good`, `warning`, `danger`, or `#RRGGBB` on Mattermost). Selected items default to `primary` |
| `status` | `string` | Feedback text shown in Slack footers, the browser status bar, or Mattermost `ephemeral_text` |

### Minimal Multi-Screen Example

```json
{
  "title": "MY BBS // NODE 01",
  "default_screen": "main",
  "theme": "classic-bbs",
  "frame": "double",
  "shadow": true,
  "width": 68,
  "columns": 2,
  "screens": {
    "main": {
      "title": "MY BBS // MAIN MENU",
      "banner": "MY BBS",
      "banner_font": "small",
      "subtitle": "|14NODE 01 |08· |10ONLINE",
      "selected": 0,
      "footer": "PRESS HOTKEY OR CLICK BUTTON",
      "items": [
        { "key": "F", "label": "Files", "description": "Browse archives", "target": "files" },
        { "key": "G", "label": "Good-Bye", "description": "Disconnect", "style": "danger", "status": "NO CARRIER" }
      ]
    },
    "files": {
      "title": "FILE AREAS",
      "theme": "green-crt",
      "columns": 1,
      "items": [
        { "key": "1", "label": "ANSI Packs", "description": "CP437 releases", "status": "Listing ANSI Packs..." },
        { "key": "B", "label": "Back", "description": "Return to Main Menu", "target": "main" }
      ]
    }
  }
}
```

Open [examples/bbs_menu.json](../examples/bbs_menu.json) for a 5-screen example (`main`, `messages`, `files`, `doors`, `sysop`) using all 5 built-in themes.

### Override Spec Values from the CLI

CLI flags on `ansi-engine menu` override matching fields from `--spec`. Supported override flags include `--screen`, `--selected`, `--theme`, `--frame`, `--shadow`, `--width`, `--columns`, `--title`, `--subtitle`, `--banner`, `--banner-font`, `--prompt`, `--footer`, and `--item`.

```bash
./ansi-engine menu --spec examples/bbs_menu.json --screen doors --selected 2 --theme amber --format png --out /tmp/doors_amber.png
```

---

## Run `ansi-engine serve-menu` Locally

Start the local HTTP server with `examples/bbs_menu.json` or your own menu file.

```bash
./ansi-engine serve-menu \
  --addr :8080 \
  --spec examples/bbs_menu.json \
  --base-url http://localhost:8080 \
  --mode full \
  --scale 2 \
  --scanlines
```

`serve-menu` accepts all PNG flags: `--font`, `--9px`, `--scale`, `--aspect`, `--scanlines`, and `--padding`.

### HTTP Endpoints

| Method and Path | Purpose |
|---|---|
| `GET /` | Dark-mode CRT browser demo with buttons, hotkeys, arrow keys (`↑`/`↓`/`←`/`→`, `Enter`, `Esc`), and a live webhook JSON viewer |
| `GET /menu.png?screen=<id>&selected=<idx>` | Cached menu PNG with `ETag`, `If-None-Match` (`304 Not Modified`), and `Cache-Control: public, max-age=300`. Add `&banner=1` for hybrid banners |
| `GET /api/menu?screen=<id>&selected=<idx>` | JSON state for the active screen, items, lightbar index, and PNG URL |
| `POST /slack/actions` | Accepts Slack `block_actions` form (`payload={...}`) or JSON and returns the updated `MessagePayload` JSON |
| `POST /mattermost/actions` | Accepts Mattermost `{context: {screen, selected, target}}` JSON and returns `{"update": {"props": {"attachments": [...]}}}` |

---

## Wire Slack Interactivity (`POST /slack/actions`)

Slack needs a public HTTPS URL to send button clicks and fetch `image_url` PNGs.

### Step 1: Expose `serve-menu` Over HTTPS

Start `serve-menu` with `--base-url` set to your public HTTPS origin. For local testing, tunnel port `8080` through a reverse proxy, Cloudflare Tunnel, or ngrok.

```bash
./ansi-engine serve-menu \
  --addr :8080 \
  --spec examples/bbs_menu.json \
  --base-url https://bbs.example.com \
  --mode full \
  --scale 2
```

On each click, `serve-menu` adds `&v=<rev>` to the returned `menu.png` URL. That query string forces Slack's image proxy to fetch the new lightbar PNG instead of serving a cached image.

### Step 2: Set the Request URL in Slack

1. Open your Slack App at [api.slack.com/apps](https://api.slack.com/apps).
2. Select **Interactivity & Shortcuts** and turn **Interactivity** on.
3. Set **Request URL** to `https://bbs.example.com/slack/actions`.
4. Click **Save Changes**.

### Step 3: Post the Initial Menu or Open a Modal

Build the initial Slack Block Kit message with `ansi-engine menu`.

```bash
./ansi-engine menu \
  --spec examples/bbs_menu.json \
  --screen main \
  --selected 0 \
  --mode full \
  --channel C0123456789 \
  --image-url "https://bbs.example.com/menu.png?screen=main&selected=0" \
  --format slack \
  --out /tmp/slack_menu.json
```

Send `/tmp/slack_menu.json` to `https://slack.com/api/chat.postMessage` with `Authorization: Bearer $SLACK_BOT_TOKEN`, or post it to your Incoming Webhook URL.

- **Uploaded Slack files:** Pass `--slack-file-id F0123456789` instead of `--image-url` to reference an uploaded PNG via `slack_file`. Do not pass both flags together. Using `slack_file` requires the `files:read` scope.
- **Slack Modals (`--modal`):** Add `--modal` to emit a `ModalView` JSON payload for `views.open` or `views.update`. `ansi_engine` enforces Slack's `24`-character modal title cap and `100`-block modal limit. If the title exceeds `24` characters, `ansi_engine` places the full title in a `header` block inside the modal.
- **Button rows:** Each `actions` block holds up to `25` buttons. `ansi_engine` splits larger menus across multiple `actions` blocks and assigns unique `action_id` values.

> **Production note:** `POST /slack/actions` returns the updated Block Kit JSON directly in the HTTP `200` body. Production Slack Apps expect an immediate HTTP `200` ack followed by an async POST to `response_url` or `chat.update`. Place a Slack signature verifier (`X-Slack-Signature`) in front of `serve-menu` and forward the returned JSON body to `response_url`.

---

## Wire Mattermost Interactive Actions (`POST /mattermost/actions`)

Mattermost updates interactive posts in place in one round trip. When a user clicks a button, Mattermost sends `POST` to `integration.url`. It then replaces the post immediately using the HTTP `200` JSON response (`{"update": {"props": {"attachments": [...]}}}`).

### Step 1: Start `serve-menu` on a Reachable URL

```bash
./ansi-engine serve-menu \
  --addr :8080 \
  --spec examples/bbs_menu.json \
  --base-url https://bbs.example.com \
  --mode full \
  --scale 2
```

If Mattermost runs on the same host or private network, allow internal callbacks in Mattermost. Open **System Console**, go to **Environment**, and select **Developer**. Add `localhost 127.0.0.1` under **Allow untrusted internal connections to**. You can also set `ServiceSettings.AllowedUntrustedInternalConnections` in `config.json`.

### Step 2: Generate and Post the Initial Menu

Create the Mattermost post JSON pointing to `/menu.png` and `/mattermost/actions`.

```bash
./ansi-engine menu \
  --spec examples/bbs_menu.json \
  --screen main \
  --selected 0 \
  --mode full \
  --channel your_26char_channel_id \
  --image-url "https://bbs.example.com/menu.png?screen=main&selected=0" \
  --integration-url "https://bbs.example.com/mattermost/actions" \
  --format mattermost \
  --out /tmp/mm_menu.json
```

Post `/tmp/mm_menu.json` with your Bot Token or Personal Access Token.

```bash
curl -sS -X POST "${MATTERMOST_URL}/api/v4/posts" \
  -H "Authorization: Bearer ${MATTERMOST_TOKEN}" \
  -H "Content-Type: application/json" \
  --data-binary @/tmp/mm_menu.json
```

### Step 3: How Click Redraws Work

1. A user clicks `[D] Door Games` on the Mattermost attachment.
2. Mattermost sends `POST https://bbs.example.com/mattermost/actions` with the button context JSON.
   ```json
   {
     "user_id": "...",
     "post_id": "...",
     "channel_id": "...",
     "context": {
       "screen": "main",
       "selected": 2,
       "target": "doors",
       "key": "D",
       "value": "doors"
     }
   }
   ```
3. `serve-menu` loads the `doors` screen, bumps `&v=<rev>` on `image_url`, and returns HTTP `200` with the replacement attachment.
   ```json
   {
     "update": {
       "props": {
         "attachments": [
           {
             "color": "#55FFFF",
             "title": "DOOR GAMES // INTER-BBS ARENA",
             "image_url": "https://bbs.example.com/menu.png?screen=doors&selected=0&v=1",
             "actions": [ ... ]
           }
         ]
       }
     }
   }
   ```
4. For leaf items with no `target`, `serve-menu` moves the lightbar to the clicked item. It also returns the item's `status` field in `ephemeral_text` so only the clicking user sees the feedback.

Pass `--action-update` to build a static `ActionUpdateResponse` payload from the CLI for testing or custom servers.

```bash
./ansi-engine menu \
  --spec examples/bbs_menu.json \
  --screen sysop \
  --image-url "https://bbs.example.com/menu.png?screen=sysop&selected=0" \
  --integration-url "https://bbs.example.com/mattermost/actions" \
  --action-update \
  --format mattermost
```

`ansi_engine` keeps only letters and digits (`[A-Za-z0-9]+`) in every Mattermost `action.id`. That keeps action routes valid on `/posts/{id}/actions/{action_id}`.

See [Slack Setup](slack-setup.md) and [Mattermost Setup](mattermost-setup.md) for authentication and platform limits.
