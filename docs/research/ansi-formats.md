# ANSI/ASCII Formats, BBS Conventions, Bitmap Rendering & Build Environment Research

> Scope: Technical specification and engineering recommendations for **ansi_engine** — translating `.ans`, `.asc`/`.ascii`, `.nfo`, `.diz`, and BBS-styled messages into Slack and Mattermost outputs with maximum visual fidelity.

---

## 1. Exact `.ans` Format Specification

An `.ans` file is a raw 8-bit byte stream (typically **IBM Code Page 437**) interleaved with **ANSI X3.64 / ECMA-48 / MS-DOS `ANSI.SYS`** escape sequences, optionally terminated by a `0x1A` (`SUB`) EOF marker and a trailing **SAUCE** metadata record.

### 1.1 CP437 Byte-to-Unicode Mapping

> **Critical Implementation Trap:** Standard library CP437 codecs (verified locally on Python 3.15 `bytes.decode("cp437")`) map `0x00`–`0x1F` and `0x7F` to ASCII C0/DEL control code points (`U+0000`–`U+001F`, `U+007F`), **not** to IBM PC visual glyphs. The engine **must** maintain an explicit 256-entry CP437 visual lookup table applied *after* `.ans` stream control-character dispatch.

#### Control Characters vs. Visual Glyphs (`0x00`–`0x1F`, `0x7F`)

In **binary screen dumps** (`.bin`, `.xb`), all 256 byte values `0x00`–`0xFF` are pure visual glyphs (except `0x00` which renders blank like `0x20`). In **`.ans` / `.asc` byte streams**, a small subset act as stream controls while the remaining low bytes render as IBM PC visual glyphs heavily used in BBS art (`►`, `◄`, `▲`, `▼`, `♦`, `☼`, `▬`, `⌂`):

| Byte | ASCII | `.ans` Stream Behavior | Visual Glyph | Unicode | Name |
| :---: | :---: | :--- | :---: | :---: | :--- |
| `0x00` | NUL | Ignore (or treat as blank `0x20` in cell grid) | *(blank)* | `U+0020`* | Space (map `U+0000` → space for text export) |
| `0x01` | SOH | **Visual glyph** | ☺ | `U+263A` | White Smiling Face |
| `0x02` | STX | **Visual glyph** | ☻ | `U+263B` | Black Smiling Face |
| `0x03` | ETX | **Visual glyph** | ♥ | `U+2665` | Black Heart Suit |
| `0x04` | EOT | **Visual glyph** | ♦ | `U+2666` | Black Diamond Suit |
| `0x05` | ENQ | **Visual glyph** | ♣ | `U+2663` | Black Club Suit |
| `0x06` | ACK | **Visual glyph** | ♠ | `U+2660` | Black Spade Suit |
| `0x07` | BEL | **Control**: ignore (bell) *(optional glyph mode: `•`)* | • | `U+2022` | Bullet |
| `0x08` | BS | **Control**: cursor left 1 (`col = max(0, col - 1)`), clear pending wrap | ◘ | `U+25D8` | Inverse Bullet |
| `0x09` | HT | **Control**: advance to next 8-col tab stop (`(col + 8) & ~7`), clamped to canvas width (fill spaces w/ current BG if moving right) | ○ | `U+25CB` | White Circle |
| `0x0A` | LF | **Control**: move down 1 row (`row++`); clear pending wrap (see §1.2.6 for bare LF vs CRLF) | ◙ | `U+25D9` | Inverse White Circle |
| `0x0B` | VT | **Visual glyph** *(most `.ans` parsers render `♂`)* | ♂ | `U+2642` | Male Sign |
| `0x0C` | FF | **Visual glyph** *(or optional form-feed clear; default to `♀` in art mode)* | ♀ | `U+2640` | Female Sign |
| `0x0D` | CR | **Control**: reset `col = 0`, clear pending wrap | ♪ | `U+266A` | Eighth Note |
| `0x0E` | SO | **Visual glyph** | ♫ | `U+266B` | Beamed Eighth Notes |
| `0x0F` | SI | **Visual glyph** | ☼ | `U+263C` | White Sun With Rays |
| `0x10` | DLE | **Visual glyph** | ► | `U+25BA` | Black Right-Pointing Pointer |
| `0x11` | DC1 | **Visual glyph** | ◄ | `U+25C4` | Black Left-Pointing Pointer |
| `0x12` | DC2 | **Visual glyph** | ↕ | `U+2195` | Up Down Arrow |
| `0x13` | DC3 | **Visual glyph** | ‼ | `U+203C` | Double Exclamation Mark |
| `0x14` | DC4 | **Visual glyph** | ¶ | `U+00B6` | Pilcrow Sign |
| `0x15` | NAK | **Visual glyph** | § | `U+00A7` | Section Sign |
| `0x16` | SYN | **Visual glyph** | ▬ | `U+25AC` | Black Rectangle |
| `0x17` | ETB | **Visual glyph** | ↨ | `U+21A8` | Up Down Arrow With Base |
| `0x18` | CAN | **Visual glyph** | ↑ | `U+2191` | Upwards Arrow |
| `0x19` | EM | **Visual glyph** | ↓ | `U+2193` | Downwards Arrow |
| `0x1A` | SUB | **Control (EOF)**: immediately stop parsing payload (precedes SAUCE) | → | `U+2192` | Rightwards Arrow |
| `0x1B` | ESC | **Control**: enter escape / CSI state machine | ← | `U+2190` | Leftwards Arrow |
| `0x1C` | FS | **Visual glyph** | ∟ | `U+221F` | Right Angle |
| `0x1D` | GS | **Visual glyph** | ↔ | `U+2194` | Left Right Arrow |
| `0x1E` | RS | **Visual glyph** | ▲ | `U+25B2` | Black Up-Pointing Triangle |
| `0x1F` | US | **Visual glyph** | ▼ | `U+25BC` | Black Down-Pointing Triangle |
| `0x7F` | DEL | **Visual glyph** | ⌂ | `U+2302` | House |

> **Slack/Mattermost Unicode Text-Mode Caveat:** Several low CP437 glyphs (`☺` `U+263A`, `♥` `U+2665`, `♦` `U+2666`, `♣` `U+2663`, `♠` `U+2660`, `‼` `U+203C`, `↕` `U+2195`, `↔` `U+2194`) can trigger wide color-emoji substitution in web/desktop clients, breaking monospace column alignment. For pure-text output modes, consider offering a `--text-safe` flag that either appends `U+FE0E` (VS15 text presentation selector) or substitutes safe monochrome ASCII/Unicode equivalents, while PNG/GIF bitmap rendering always draws the exact pixel glyph.

#### Printable ASCII (`0x20`–`0x7E`) and Extended CP437 (`0x80`–`0xFF`)

`0x20`–`0x7E` map 1:1 to standard Unicode ASCII (`U+0020`–`U+007E`). `0x80`–`0xFF` map as follows (verified against standard OEM CP437):

| High \ Low | `x0` | `x1` | `x2` | `x3` | `x4` | `x5` | `x6` | `x7` | `x8` | `x9` | `xA` | `xB` | `xC` | `xD` | `xE` | `xF` |
| :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: |
| **`8x`** | Ç `00C7` | ü `00FC` | é `00E9` | â `00E2` | ä `00E4` | à `00E0` | å `00E5` | ç `00E7` | ê `00EA` | ë `00EB` | è `00E8` | ï `00EF` | î `00EE` | ì `00EC` | Ä `00C4` | Å `00C5` |
| **`9x`** | É `00C9` | æ `00E6` | Æ `00C6` | ô `00F4` | ö `00F6` | ò `00F2` | û `00FB` | ù `00F9` | ÿ `00FF` | Ö `00D6` | Ü `00DC` | ¢ `00A2` | £ `00A3` | ¥ `00A5` | ₧ `20A7` | ƒ `0192` |
| **`Ax`** | á `00E1` | í `00ED` | ó `00F3` | ú `00FA` | ñ `00F1` | Ñ `00D1` | ª `00AA` | º `00BA` | ¿ `00BF` | ⌐ `2310` | ¬ `00AC` | ½ `00BD` | ¼ `00BC` | ¡ `00A1` | « `00AB` | » `00BB` |
| **`Bx`** | ░ `2591` | ▒ `2592` | ▓ `2593` | │ `2502` | ┤ `2524` | ╡ `2561` | ╢ `2562` | ╖ `2556` | ╕ `2555` | ╣ `2563` | ║ `2551` | ╗ `2557` | ╝ `255D` | ╜ `255C` | ╛ `255B` | ┐ `2510` |
| **`Cx`** | └ `2514` | ┴ `2534` | ┬ `252C` | ├ `251C` | ─ `2500` | ┼ `253C` | ╞ `255E` | ╟ `255F` | ╚ `255A` | ╔ `2554` | ╩ `2569` | ╦ `2566` | ╠ `2560` | ═ `2550` | ╬ `256C` | ╧ `2567` |
| **`Dx`** | ╨ `2568` | ╤ `2564` | ╥ `2565` | ╙ `2559` | ╘ `2558` | ╒ `2552` | ╓ `2553` | ╫ `256B` | ╪ `256A` | ┘ `2518` | ┌ `250C` | █ `2588` | ▄ `2584` | ▌ `258C` | ▐ `2590` | ▀ `2580` |
| **`Ex`** | α `03B1` | ß `00DF` | Γ `0393` | π `03C0` | Σ `03A3` | σ `03C3` | µ `00B5` | τ `03C4` | Φ `03A6` | Θ `0398` | Ω `03A9` | δ `03B4` | ∞ `221E` | φ `03C6` | ε `03B5` | ∩ `2229` |
| **`Fx`** | ≡ `2261` | ± `00B1` | ≥ `2265` | ≤ `2264` | ⌠ `2320` | ⌡ `2321` | ÷ `00F7` | ≈ `2248` | ° `00B0` | ∙ `2219` | · `00B7` | √ `221A` | ⁿ `207F` | ² `00B2` | ■ `25A0` | `NBSP` `00A0` |

> Note: `0xFF` (`U+00A0` NBSP) renders identically to blank space in VGA ROM. In pure-text Slack/Mattermost output, `0xFF` can be preserved as `U+00A0` (or mapped to `U+0020`, though leading `U+00A0` prevents Markdown whitespace collapsing when needed).

---

### 1.2 ANSI CSI / SGR State Machine

#### 1.2.1 Escape Sequence Framing

A robust parser uses an explicit finite state machine:
- **`GROUND`**: Dispatch control chars (§1.1); on `0x1B` transition to `ESCAPE`; otherwise emit CP437 glyph at `(col, row)`.
- **`ESCAPE`**:
  - `[` (`0x5B`) → `CSI_ENTRY`
  - `7` → DEC save cursor `(col, row, sgr)` → `GROUND`
  - `8` → DEC restore cursor → `GROUND`
  - `]` (`0x5D`) → `OSC_IGNORE` (consume until `0x07` or `ESC \` so modern terminal titles don't corrupt canvas)
  - Any other byte → return to `GROUND` (drop unrecognized 2-byte ESC sequence cleanly)
- **`CSI_ENTRY` / `CSI_PARAM`**:
  - Optional private prefix byte: `?`, `=`, `>`, `<` (stored separately from numeric params)
  - Decimal parameter bytes `0x30`–`0x39` separated by `;` (`0x3B`) or `:` (`0x3A`, ISO-8613-3 subparams). Empty parameter slots default to `0` (or `1` for cursor movement commands). Support ≥16 parameters per sequence.
  - Optional intermediate bytes `0x20`–`0x2F`
  - Final command byte `0x40`–`0x7E` → dispatch CSI command → `GROUND`
  - Malformed/unexpected byte (e.g., `0x1B` restarts `ESCAPE`, `0x1A` stops parsing) → abort sequence safely.

#### 1.2.2 Authentic 16-Color IBM DOS VGA Palette

IBM VGA text mode maps 4-bit color indices (`0`–`15`) through 6-bit DAC values (`0, 21, 42, 63` → exact 8-bit `0x00, 0x55, 0xAA, 0xFF`). **Crucial detail:** color 6 (ANSI SGR 33/43) is **brown `#AA5500`**, *not* dark yellow `#AAAA00` — the CGA/EGA/VGA hardware specifically halves the green channel for dark yellow!

Notice also the **bit-order mismatch** between **DOS/VGA/BIOS index** (BGR: bit 0=Blue, bit 1=Green, bit 2=Red, bit 3=Bright) and **ANSI SGR order** (RGB: bit 0=Red, bit 1=Green, bit 2=Blue):

| DOS/VGA Index | ANSI SGR FG | ANSI SGR BG | Name | 6-bit DAC | 8-bit RGB | Hex |
| :---: | :---: | :---: | :--- | :---: | :---: | :---: |
| `0` | `30` | `40` | Black | `(0, 0, 0)` | `(0, 0, 0)` | `#000000` |
| `1` | `34` | `44` | Blue | `(0, 0, 42)` | `(0, 0, 170)` | `#0000AA` |
| `2` | `32` | `42` | Green | `(0, 42, 0)` | `(0, 170, 0)` | `#00AA00` |
| `3` | `36` | `46` | Cyan | `(0, 42, 42)` | `(0, 170, 170)` | `#00AAAA` |
| `4` | `31` | `41` | Red | `(42, 0, 0)` | `(170, 0, 0)` | `#AA0000` |
| `5` | `35` | `45` | Magenta | `(42, 0, 42)` | `(170, 0, 170)` | `#AA00AA` |
| `6` | `33` | `43` | **Brown** (Dark Yellow) | `(42, 21, 0)` | `(170, 85, 0)` | **`#AA5500`** |
| `7` | `37` | `47` | Light Gray (Default FG) | `(42, 42, 42)` | `(170, 170, 170)` | `#AAAAAA` |
| `8` | `1;30` / `90` | `5;40`* / `100` | Dark Gray (Bright Black) | `(21, 21, 21)` | `(85, 85, 85)` | `#555555` |
| `9` | `1;34` / `94` | `5;44`* / `104` | Bright Blue | `(21, 21, 63)` | `(85, 85, 255)` | `#5555FF` |
| `10` | `1;32` / `92` | `5;42`* / `102` | Bright Green | `(21, 63, 21)` | `(85, 255, 85)` | `#55FF55` |
| `11` | `1;36` / `96` | `5;46`* / `106` | Bright Cyan | `(21, 63, 63)` | `(85, 255, 255)` | `#55FFFF` |
| `12` | `1;31` / `91` | `5;41`* / `101` | Bright Red | `(63, 21, 21)` | `(255, 85, 85)` | `#FF5555` |
| `13` | `1;35` / `95` | `5;45`* / `105` | Bright Magenta | `(63, 21, 63)` | `(255, 85, 255)` | `#FF55FF` |
| `14` | `1;33` / `93` | `5;43`* / `103` | Yellow (Bright Brown) | `(63, 63, 21)` | `(255, 255, 85)` | `#FFFF55` |
| `15` | `1;37` / `97` | `5;47`* / `107` | Bright White | `(63, 63, 63)` | `(255, 255, 255)` | `#FFFFFF` |

*\*`5;40`–`5;47` renders as bright background (`8`–`15`) **only when iCE colors are enabled**; otherwise it renders dark background (`0`–`7`) with blinking foreground.*

ANSI-to-DOS 3-bit remapping table (`sgr_offset = code - 30` or `code - 40`):
```text
ANSI_TO_DOS = [0, 4, 2, 6, 1, 5, 3, 7]
```

#### 1.2.3 SGR (`CSI ... m`) State Semantics

Maintain an explicit cell-attribute state:
- `fg_base`: 0..7 (default `7`, Light Gray) or extended color (`Palette256(n)` / `RGB(r,g,b)`)
- `bg_base`: 0..7 (default `0`, Black) or extended color (`Palette256(n)` / `RGB(r,g,b)`)
- `bold`: bool (default `false`) — **VGA Bit 3 (FG intensity)**
- `blink`: bool (default `false`) — **VGA Bit 7 (Blink or iCE BG intensity)**
- `reverse`: bool (default `false`)
- `conceal`: bool (default `false`)
- `fg_bright_explicit`, `bg_bright_explicit`: bools for `90`–`97` / `100`–`107`

| SGR Param | Meaning & Exact Behavior |
| :---: | :--- |
| *(empty)* or `0` | Reset all attributes: `fg=7`, `bg=0`, `bold=false`, `blink=false`, `reverse=false`, `conceal=false`, clear extended colors. |
| `1` | **Bold / Bright FG**: sets `bold = true`. Applies orthogonally to standard 8 FG colors (`fg_effective = fg_base + 8`), regardless of whether `1` appears before or after `30`–`37` (`ESC[1;31m`, `ESC[31;1m`, and `ESC[1m...ESC[31m` all yield Bright Red `#FF5555`). |
| `2` | Faint/dim (rare in DOS `.ans`; sets `bold = false` or dim flag). |
| `3`, `4` | Italic / Underline (not rendered in standard VGA text mode; track in metadata if needed for rich HTML/text exports). |
| `5`, `6` | **Blink / iCE Bright BG**: sets `blink = true`. When `ice_colors == true`: `bg_effective = bg_base + 8`, cell does **not** blink. When `ice_colors == false`: `bg_effective = bg_base`, cell has `is_blinking = true`. |
| `7` | **Reverse video**: sets `reverse = true`. At glyph write time, swaps effective FG and BG colors. *(DOS ANSI.SYS nuance: classic VGA swaps the 3-bit base colors while keeping bold on FG and blink on BG, whereas modern renderers swap the resolved FG/BG; swapping resolved FG/BG matches modern tools like PabloDraw/Moebius, or provide strict DOS attribute-nibble mode if desired).* |
| `8` | Conceal/invisible: sets `conceal = true` (FG renders as BG). |
| `22` | Normal intensity: `bold = false` (does **not** reset colors). |
| `25` | Blink off: `blink = false` (turns off blink / iCE bright BG without resetting colors). |
| `27` | Reverse off: `reverse = false`. |
| `28` | Reveal: `conceal = false`. |
| `30`–`37` | Set standard FG `fg_base = ANSI_TO_DOS[p - 30]`; clears 256/RGB FG override and `fg_bright_explicit`. (`bold` state persists!) |
| `38;5;n` | **256-color FG** (`n ∈ 0..255`): `0..15` = VGA palette (in ANSI index order: `0..7` = `ANSI_TO_DOS[0..7]`, `8..15` = `ANSI_TO_DOS[0..7] + 8`); `16..231` = 6×6×6 cube with channel levels `[0, 95, 135, 175, 215, 255]`; `232..255` = grayscale `v = 8 + 10 * (n - 232)`. |
| `38;2;r;g;b` | **24-bit TrueColor FG** (also accept colon form `38:2::r:g:b` or `38:2:r:g:b`). |
| `39` | Default FG (`fg_base = 7`, clear extended FG). |
| `40`–`47` | Set standard BG `bg_base = ANSI_TO_DOS[p - 40]`; clears 256/RGB BG override and `bg_bright_explicit`. (`blink` state persists!) |
| `48;5;n` | **256-color BG** (same xterm-256 palette as `38;5;n`). |
| `48;2;r;g;b` | **24-bit TrueColor BG**. |
| `49` | Default BG (`bg_base = 0`, clear extended BG). |
| `90`–`97` | **Bright FG** (aixterm): sets FG directly to `ANSI_TO_DOS[p - 90] + 8` without mutating `bold`. |
| `100`–`107` | **Bright BG** (aixterm): sets BG directly to `ANSI_TO_DOS[p - 100] + 8` (always solid bright BG, never blinks even when iCE is off). |

#### 1.2.4 BBS-Specific Extended CSI Sequences

Real-world `.ans` files from **PabloDraw**, **Moebius**, **SyncTERM**, and **BananaCom** use two crucial non-standard sequences:

1. **PabloDraw / CTerm 24-bit TrueColor (`CSI ... t`)**:
   - `ESC [ 1 ; R ; G ; B t` → Set **Foreground** to 24-bit RGB `(R, G, B)` (`0..255`).
   - `ESC [ 0 ; R ; G ; B t` → Set **Background** to 24-bit RGB `(R, G, B)` (`0..255`).
   - *(Only interpret `CSI ... t` as TrueColor when `len(params) == 4` and `params[0] ∈ {0, 1}`; otherwise ignore as xterm window manipulation).*
2. **SyncTERM / CTerm iCE Colors Toggle (`CSI ? 33 h/l`)**:
   - `ESC [ ? 33 h` → Enable iCE colors (bright backgrounds instead of blinking).
   - `ESC [ ? 33 l` → Disable iCE colors (restore blinking).
3. **Line-Wrap Modes**:
   - `ESC [ ? 7 h` / `ESC [ = 7 h` → Enable auto-wrap (default: **enabled**).
   - `ESC [ ? 7 l` / `ESC [ = 7 l` → Disable auto-wrap (chars past right margin overwrite last column).
4. **Device Status Report (`ESC [ 6 n`)**:
   - Frequently embedded in BBS `.ans` files to detect ANSI support; **ignore silently** in offline rendering.

#### 1.2.5 Cursor Movement & Erase Commands

All coordinates in CSI sequences are **1-based** (`1, 1` is top-left); internal grid is **0-based** (`0, 0`). Missing or `0` parameters default to **`1`** for cursor movement and **`0`** for erase.

| Final Byte | Mnemonic | Parameters | Behavior |
| :---: | :---: | :--- | :--- |
| `A` | `CUU` | `[n=1]` | Cursor up `n` rows (`row = max(0, row - n)`). Clears `pending_wrap`. |
| `B` | `CUD` | `[n=1]` | Cursor down `n` rows (`row += n`, dynamically grow canvas). Clears `pending_wrap`. |
| `C` | `CUF` | `[n=1]` | Cursor forward `n` cols (`col = min(width - 1, col + n)`). Clears `pending_wrap`. |
| `D` | `CUB` | `[n=1]` | Cursor backward `n` cols (`col = max(0, col - n)`). Clears `pending_wrap`. |
| `E` | `CNL` | `[n=1]` | Cursor next line (`row += n; col = 0`). Clears `pending_wrap`. |
| `F` | `CPL` | `[n=1]` | Cursor previous line (`row = max(0, row - n); col = 0`). Clears `pending_wrap`. |
| `G` | `CHA` | `[c=1]` | Cursor horizontal absolute (`col = clamp(c - 1, 0, width - 1)`). Clears `pending_wrap`. |
| `H` / `f` | `CUP` / `HVP` | `[r=1; c=1]` | Move to `(clamp(c-1, 0, width-1), max(0, r-1))`. Dynamically grow rows as needed (do **not** cap at 25 rows!). Clears `pending_wrap`. |
| `s` | `SCP` | *(none)* | Save cursor `(col, row)`. |
| `u` | `RCP` | *(none)* | Restore saved cursor `(col, row)`. Clears `pending_wrap`. |
| `J` | `ED` | `[mode=0]` | Erase Display (fill with `0x20` + **current SGR BG**): `0` = cursor to end of canvas; `1` = `(0,0)` to cursor; `2` = clear entire canvas **and home cursor to `(0,0)`** *(DOS `ANSI.SYS` behavior relied on by thousands of `.ans` files!)*. |
| `K` | `EL` | `[mode=0]` | Erase in Line (fill with `0x20` + **current SGR BG**): `0` = cursor to end of row; `1` = start of row to cursor; `2` = entire current row. Cursor does not move. |

> **Dynamic Canvas Height:** Unlike a 25-row hardware screen, `.ans` art pieces routinely span 50–500+ rows (scrolling BBS art). Grow the row buffer dynamically as `row` increases, and trim trailing completely-untouched rows at the end (or honor SAUCE `TInfo2` if larger/requested). Never wrap vertically back to row 0.

#### 1.2.6 80-Column Wrapping & the CRLF Double-Spacing Pitfall

This is the single most common bug in custom ANSI parsers. Some DOS editors (**TheDraw**, **ACiDDraw**) write 80 characters and omit CRLF (relying on auto-wrap), while others (**PabloDraw**, **Moebius**, text editors) write 80 characters *followed by* `\r\n`.

The **deferred / pending-wrap (`pending_wrap`) state model** handles **all** cases accurately without double blank lines:

1. **On printable glyph write**:
   - If `pending_wrap == true` and `autowrap == true`: set `col = 0`, `row++`, `pending_wrap = false`.
   - Write glyph + resolved attributes to `grid[row][col]`.
   - If `col == width - 1`:
     - If `autowrap == true`: leave `col = width - 1` and set `pending_wrap = true`.
     - Else: stay at `col = width - 1`.
   - Else: `col++`.
2. **On `CR` (`0x0D`)**: `col = 0`, `pending_wrap = false`.
3. **On `LF` (`0x0A`)**: `row++`, `pending_wrap = false` *(note: if the previous byte was NOT `CR` and file uses Unix LF line endings, also set `col = 0` — standard in `libansilove` and virtually all `.ans` files, unless strict raw-LF mode is explicitly requested)*.
4. **On SGR (`m`) / color sequences**: do **not** clear `pending_wrap`! (Allows `ESC[1;31m` between column 80 and the wrapped character on column 1 of the next row.)
5. **On explicit cursor movement (`A`–`H`, `f`, `u`, `BS`, `TAB`)**: clear `pending_wrap = false`.

Trace verification:
- *80 chars + next printable char (no CRLF)* → char 80 sets `pending_wrap=true`; char 81 wraps to `(0, row+1)`. **Correct.**
- *80 chars + `\r\n` + next char* → char 80 sets `pending_wrap=true`; `\r` clears `pending_wrap` and sets `col=0`; `\n` sets `row++`; next char writes at `(0, row+1)`. **No phantom blank line!**
- *80 chars + `ESC[32m` + next char* → `pending_wrap` survives `ESC[32m`, next char wraps cleanly to `(0, row+1)` in green. **Correct.**

---

### 1.3 SAUCE 00.5 Metadata Specification

**SAUCE** (*Standard Architecture for Universal Comment Extensions*, ACiD Revision **00.5**) appends structured metadata to the end of retro art files without disrupting legacy DOS viewers.

#### File Tail Structure

```text
┌──────────────────────────────┬────────────────┬───────────────────────────┬──────────────────────────┐
│  Art Payload (ANSI / ASCII)  │ Optional 0x1A  │ Optional COMNT Block      │ 128-byte SAUCE00 Record  │
│  (stops at first 0x1A SUB)   │ (+ padding)    │ "COMNT" + (N × 64 bytes)  │ (last 128 bytes of file) │
└──────────────────────────────┴────────────────┴───────────────────────────┴──────────────────────────┘
```

#### 128-Byte `SAUCE00` Record Layout (Little-Endian)

| Offset | Size | Type | Field | Encoding / Notes |
| :---: | :---: | :--- | :--- | :--- |
| `0` | 5 | `char[5]` | `ID` | Magic bytes `"SAUCE"` (`53 41 55 43 45`) |
| `5` | 2 | `char[2]` | `Version` | `"00"` (`30 30`) |
| `7` | 35 | `char[35]` | `Title` | CP437, space-padded (`0x20`) — trim trailing spaces/NULs |
| `42` | 20 | `char[20]` | `Author` | CP437, space-padded |
| `62` | 20 | `char[20]` | `Group` | CP437, space-padded |
| `82` | 8 | `char[8]` | `Date` | `CCYYMMDD` ASCII (e.g., `"19960704"`) |
| `90` | 4 | `uint32 LE` | `FileSize` | Original payload size excluding SAUCE/COMNT *(often `0` or inaccurate in wild files — do not trust blindly!)* |
| `94` | 1 | `uint8` | `DataType` | `0`=None, `1`=Character, `2`=Bitmap, `3`=Vector, `4`=Audio, `5`=BinaryText, `6`=XBin, `7`=Archive, `8`=Executable |
| `95` | 1 | `uint8` | `FileType` | Sub-type (for `DataType=1`: `0`=ASCII, `1`=ANSi, `2`=ANSiMation, `3`=RIP, `4`=PCBoard, `5`=Avatar, `6`=HTML, `7`=Source, `8`=TundraDraw. For `DataType=5` BinaryText: **width / 2**, up to 510 cols!) |
| `96` | 2 | `uint16 LE` | `TInfo1` | For Character (`0,1,2,4,5`): **Width in columns** (default `80` if `0`) |
| `98` | 2 | `uint16 LE` | `TInfo2` | For Character (`0,1,2,4,5`): **Height in lines** (advisory; canvas may grow) |
| `100` | 2 | `uint16 LE` | `TInfo3` | Unused (`0`) for Character files |
| `102` | 2 | `uint16 LE` | `TInfo4` | Unused (`0`) for Character files |
| `104` | 1 | `uint8` | `Comments` | Number of 64-byte comment lines (`0`–`255`) |
| `105` | 1 | `uint8` | `TFlags` | **`ANSiFlags`** bitfield for Character (`0,1,2`) and BinaryText (`5`) |
| `106` | 22 | `char[22]` | `TInfoS` | Null-padded CP437 ZString: **`FontName`** for Character/BinaryText |

#### Optional `COMNT` Block
If `Comments > 0`, seek backward to `EOF - 128 - (Comments * 64) - 5`. If the 5 bytes equal `"COMNT"`, read `Comments` fixed-width 64-byte CP437 lines (space-padded, no embedded `\r\n`).

#### Payload Boundary Algorithm
1. If `len(file) >= 128` and `file[-128:-121] == b"SAUCE00"`, parse the SAUCE record.
2. Compute `payload_end = len(file) - 128`.
3. If `Comments > 0` and `payload_end >= 5 + 64 * Comments` and `file[payload_end - 5 - 64*Comments : payload_end - 64*Comments] == b"COMNT"`, subtract `5 + 64 * Comments` from `payload_end`.
4. Strip a single trailing `0x1A` at `payload_end - 1` if present, **and** still terminate `.ans`/`.asc` parsing at the first `0x1A` byte encountered in the stream.

#### Exact `TFlags` (`ANSiFlags`) Bit Layout (SAUCE 00.5)

```text
Bit:    7   6   5   4   3   2   1   0
      ┌───┬───┬───┬───────┬───────┬───┐
      │ 0 │ 0 │ 0 │  A A  │  L L  │ B │
      └───┴───┴───┴───────┴───────┴───┘
       Reserved    Aspect  Letter  Non-Blink
                   Ratio   Spacing (iCE)
```

| Field | Mask / Shift | Values |
| :--- | :---: | :--- |
| **`B` (Non-Blink / iCE)** | `TFlags & 0x01` | `0` = Blink mode (8 BG colors + blinking FG)<br>`1` = **iCE Color mode** (16 BG colors, no blinking) |
| **`LL` (Letter Spacing)** | `(TFlags >> 1) & 0x03` | `00` = Legacy / no preference (default to 8px)<br>`01` = **8-pixel font** (no 9th-column spacing)<br>`10` = **9-pixel font** (VGA 9th-col with `0xC0`–`0xDF` duplication)<br>`11` = Reserved / invalid |
| **`AA` (Aspect Ratio)** | `(TFlags >> 3) & 0x03` | `00` = Legacy / no preference<br>`01` = **Legacy CRT non-square pixels** (stretch vertically to 4:3 — 1.35× for 9px, 1.20× for 8px)<br>`10` = **Modern square pixels** (1:1, no stretching)<br>`11` = Reserved / invalid |

#### Standardized `TInfoS` Font Names (SAUCE 00.5)

| `TInfoS` Value | Native Cell | Encoding | Notes |
| :--- | :---: | :---: | :--- |
| `IBM VGA` / `IBM VGA 437` | 8×16 (or 9×16) | CP437 | Default DOS 80×25 VGA ROM font |
| `IBM VGA50` | 8×8 (or 9×8) | CP437 | DOS 80×50 half-height VGA font |
| `IBM VGA25G` | 8×16 | CP437 | VGA graphics mode (strictly 8px) |
| `IBM EGA` / `IBM EGA43` | 8×14 / 8×8 | CP437 | EGA 80×25 and 80×43 fonts |
| `Amiga Topaz 1` / `Amiga Topaz 1+` | 8×16* | ISO-8859-1 | Kickstart 1.x Topaz (*8×8 doubled vertically or native 8×16) |
| `Amiga Topaz 2` / `Amiga Topaz 2+` | 8×16 | ISO-8859-1 | Kickstart 2.x+ Topaz (standard Amiga ASCII art font) |
| `Amiga P0T-NOoDLE`, `Amiga MicroKnight`, `Amiga MicroKnight+`, `Amiga mOsOul` | 8×16 | ISO-8859-1 | Classic Amiga scene ASCII fonts |
| `C64 PETSCII unshifted` / `shifted`, `Atari ATASCII` | 8×8 | PETSCII/ATASCII | Out of initial scope; gracefully warn + fallback |

---

## 2. `.ascii` / `.asc` / `.nfo` / `.diz` Handling & BBS-Feel Features

### 2.1 Format Detection & Decoding Matrix

| Format | Typical Extensions | Default Width | Default Encoding | Special Rules |
| :--- | :--- | :---: | :--- | :--- |
| **ANSI Art** | `.ans`, `.ice` | 80 (or SAUCE `TInfo1`) | CP437 | Full CSI/SGR parser; `.ice` implies iCE colors enabled even without SAUCE. |
| **PC ASCII / NFO** | `.asc`, `.ascii`, `.nfo`, `.txt` | 80 (or longest line) | Auto: UTF-8 vs CP437 | Strip SAUCE/0x1A; no CSI unless `ESC [` is detected (hybrid `.asc` with ANSI exists). Heavy use of `░▒▓█▄▀▌▐■` and box drawing `╔═╗║╚╝`. |
| **Amiga ASCII** | `.asc`, `.txt` (w/ SAUCE `Amiga *`) | 80 | ISO-8859-1 (Latin-1) | Triggered when SAUCE `TInfoS` starts with `"Amiga "` or `--font amiga-topaz`. Uses `/` `\` `_` `|` ASCII + Latin-1 accents, not CP437 blocks. |
| **FILE_ID.DIZ** | `.diz` | **45** (trad. ≤45×10) | CP437 | Compact BBS archive description; ideal for **both** Slack/Mattermost text-mode code blocks (fits mobile widths without wrapping!) and crisp small PNG cards. |
| **Future Extensions** | `.bin` (BinaryText), `.xb` (XBin), `.pcb` (PCBoard) | SAUCE `FileType*2` / header | CP437 | `.bin` is trivial to add later (2 bytes/cell: `[char, vga_attr]`); `.pcb` reuses the `@X` parser (§2.2). |

**Encoding Auto-Detection Heuristic (when `--encoding` is not specified):**
1. If SAUCE `TInfoS` begins with `"Amiga "` → **ISO-8859-1** + Topaz font.
2. If input starts with UTF-8 BOM (`EF BB BF`) → **UTF-8**.
3. If input contains bytes `>= 0x80` AND the entire payload (pre-SAUCE) decodes cleanly as valid **UTF-8** → treat as **UTF-8** (modern text/Unicode art; reverse-map known CP437 Unicode code points back to CP437 glyph indices for pixel-font rendering!).
4. Otherwise → **CP437** (raw CP437 box-drawing/shading runs like `0xCD 0xCD` or `0xDB 0xB2` are invalid UTF-8 sequences, making this heuristic extremely accurate).

---

### 2.2 Classic BBS Authoring Color Codes (for Composing BBS-Feel Messages)

For users who want to **compose** BBS-styled announcements/messages (rather than only converting legacy `.ans` files), supporting classic printable BBS markup codes and compiling them into the same internal ANSI/cell canvas is a killer feature.

#### A. Mystic / Renegade Pipe Codes (`|00`–`|31`)
Uses **DOS/VGA color index order** (0–15 from §1.2.2 — *not* ANSI SGR order!):
- **`|00`–`|07`**: Standard foreground colors (`0`=Black, `1`=Blue, `2`=Green, `3`=Cyan, `4`=Red, `5`=Magenta, `6`=Brown, `7`=Light Gray).
- **`|08`–`|15`**: Bright foreground colors (`8`=Dark Gray, `9`=Bright Blue, `10`=Bright Green, `11`=Bright Cyan, `12`=Bright Red, `13`=Bright Magenta, `14`=Yellow, `15`=Bright White).
- **`|16`–`|23`**: Standard background colors (`bg = code - 16`, `0`–`7`).
- **`|24`–`|31`**: Bright iCE background colors (`bg = code - 16`, `8`–`15`; or blinking dark BG when `--blink` is active).
- **`||`**: Escaped literal `|` character.
- Unrecognized `|xx` sequences pass through literally so normal pipes in prose/tables don't break.

#### B. PCBoard `@X` Codes (`@X<bg><fg>`)
Compact 4-character hex code setting background and foreground simultaneously (also DOS/VGA BGR index order):
- Syntax: `@X` followed by 2 hex digits `[0-9A-Fa-f][0-9A-Fa-f]`:
  - First digit = Background (`0`–`7` standard; `8`–`F` = iCE bright BG or blink).
  - Second digit = Foreground (`0`–`F`).
- Examples: `@X07` (normal gray on black), `@X0F` (bright white on black), `@X1E` (yellow on blue), `@X4F` (bright white on red).
- Also used natively by `.pcb` files (`SAUCE DataType=1, FileType=4`).

#### C. Synchronet Ctrl-A Codes *(optional / secondary)*
Prefix `0x01` (`^A`) + single char (`k/r/g/y/b/m/c/w` FG, `0`–`7` BG, `H` high-intensity FG, `I` blink/iCE, `N` normal). Lower priority for human CLI authoring since `0x01` is non-printable, but easy to support when ingesting Synchronet `.msg`/`.asc` files.

---

### 2.3 CP437 Box-Drawing Frames & BBS Card Builder

Provide reusable composable frame primitives that work identically in **Unicode text mode** and **PNG/GIF bitmap mode**:

| Preset | Corners / Sides / Dividers | Vibe |
| :--- | :--- | :--- |
| `single` | `┌─┐ │ └─┘ ├┬┴┼┤` | Clean utility box / terminal table |
| `double` | `╔═╗ ║ ╚═╝ ╠╦╩╬╣` | Classic 90s BBS main menu / SysOp bulletin |
| `mixed-h` | `╒═╕ │ ╘═╛ ╞═╡` | Retro DOS dialog window (e.g., Norton / QBasic) |
| `mixed-v` | `╓─╖ ║ ╙─╜ ╟─╢` | Tall narrow info panel |
| `block` | `▄▀█▌▐` | Heavy ANSI art header / release `.nfo` frame |
| `shadow` | `double` or `single` + right/bottom `░`/`▒` drop-shadow | Iconic DOS/BBS floating modal dialog |

BBS message card anatomy (e.g., `ansi-engine compose --title "SYSTEM NOTICE" --style double --shadow`):
- Optional centered **banner header** (FIGlet or TDF)
- Top border with embedded title (`╔══[ SYSTEM NOTICE ]═══════════════════════╗`)
- Wrapped body with Pipe (`|14`) or PCBoard (`@X1E`) inline colors
- Optional key-value metadata section separated by `╠═══╣`
- Classic BBS footer bar (e.g., `[ 28800 BPS | CP437 | ANSI-BBS ]`)

---

### 2.4 Banner Fonts (FIGlet `.flf` & TheDraw `.TDF`)

1. **FIGlet `.flf` Fonts (Phase 1 — Easy & High Value)**:
   - Plain-text format (`flf2a<hardblank> <height> <baseline> <max_len> <old_layout> <comment_lines> ...`).
   - A clean, dependency-free parser + smushing engine is ~120 lines of code.
   - Bundle 3–5 compact permissive/public-domain `.flf` fonts (`small`, `standard`, `slant`, `ansi_shadow` / `block`) so BBS banners work offline with zero external `figlet` binary required (note: `figlet` and `toilet` are **not** installed on this machine).
2. **TheDraw `.TDF` Fonts (Phase 2 — Authentic BBS Secret Weapon)**:
   - Binary DOS format storing **multi-color CP437 block/outline/color glyphs** directly as `[char, vga_attr]` pairs.
   - Header magic: `0x13` + `"TheDraw FONTS file"` + `0x1A`, followed by font records (font name, font type `0`=Outline / `1`=Block / `2`=Color, spacing, block size, 94-entry `uint16 LE` offset table for ASCII `33`–`126`, then width/height + cell stream per glyph).
   - Gives authentic 90s multi-color gradient/3D ANSI banners straight out of a CLI flag!

---

### 2.5 Animated GIF Features & CRT Options

#### A. Authentic VGA Blink Animation (`--animate blink`)
- **Hardware rate**: IBM VGA text mode refreshes at `70.087 Hz` and divides VSYNC by `32` for attribute blink (`16` frames visible, `16` frames hidden) → **`2.19 Hz`** (`~228 ms` on / `~228 ms` off, i.e., `23` centiseconds per half-cycle in GIF). Offer `--blink-ms` (default `450`–`500 ms` half-cycle is often easier on modern eyes in chat clients, or `230 ms` for strict hardware accuracy).
- **Smart auto-trigger**: Only emit a 2-frame animated GIF if `ice_colors == false` **and** at least one cell on the canvas has `is_blinking == true` with a non-blank foreground glyph (`fg != bg`). Otherwise output a static PNG!
- **Size optimization**: Frame 0 = full canvas (blinking glyphs visible). Frame 1 = **dirty bounding-box sub-rect** covering only the blinking cells (rendered with `fg = bg`, i.e., solid background color), `Disposal = RestoreToPrevious` or full-rect swap. Result: tiny (~10–40 KB) crisp GIFs!

#### B. Simulated Baud-Rate Draw-In Animation (`--animate baud --baud 9600`)
Simulates watching an `.ans` file stream live over a vintage dial-up modem:
- **Throughput math (8N1 serial = 10 bits/byte)**: `bytes_per_sec = baud / 10`:
  - `2400 bps` = 240 B/s (classic slow draw)
  - `9600 bps` = 960 B/s (sweet spot for medium ANSI art)
  - `14400 bps` = 1,440 B/s
  - `28800 bps` = 2,880 B/s (great for tall art)
  - `57600 bps` = 5,760 B/s
- **GIF Browser Timing & Size Guardrails**:
  - **Never use GIF delay `< 2` centiseconds** (`0` or `1` cs = 0–10 ms): modern browsers/Electron apps (Slack & Mattermost desktop) clamp delays `< 2` cs to `10` cs (`100 ms`), ruining animation speed! Use **`4`–`6` cs** (`16.7–25 FPS`).
  - Step through the raw `.ans` byte stream at `chunk_bytes = (baud / 10) * (delay_cs / 100.0)` bytes per frame (finish any in-progress CSI sequence at chunk boundary so frames never glitch mid-escape).
  - **Dirty-rect delta encoding**: Each frame only encodes the changed bounding-box rectangle on top of the previous frame (`Disposal = None`), with a dedicated transparent palette index for unchanged pixels inside the dirty rect. For a 16-color ANSI art piece, palette index `16` can be the transparent skip color — keeping a 100-frame baud GIF under **100–400 KB**!
  - **Auto-cap & final hold**: Cap maximum frames (e.g., default `--max-frames 180` — auto-raise effective baud rate if a huge file would exceed it), add a generous final hold frame (`300`–`500` cs = 3–5 s) so viewers can admire the finished art, and support `--loop 0` (infinite) vs `--loop 1` (play once + hold).

#### C. CRT Aspect Ratio & Scanlines (`--aspect`, `--scanlines`)
- **Exact 4:3 CRT Pixel Aspect Ratio Math**:
  - 80×25 with **9×16** font = `720×400` mapped onto a 4:3 monitor → target height `720 × 3 / 4 = 540` → **vertical stretch `1.35×`** (`27:20`).
  - 80×25 with **8×16** font = `640×400` mapped onto a 4:3 monitor → target height `640 × 3 / 4 = 480` → **vertical stretch `1.20×`** (`6:5`).
  - Respect SAUCE `ANSiFlags` `AA` bits by default when `--aspect auto`: `01` → apply legacy stretch (`1.20×` or `1.35×`); `10` → keep `1:1` square pixels; `00` → default to `1:1` (or user override `--aspect legacy|square`).
- **Crisp Scaling Strategy**:
  - For square pixels: integer `@1x` or `@2x` nearest-neighbor scaling (zero blur, looks tack-sharp on Retina/HiDPI Slack & Mattermost previews).
  - For legacy aspect stretch: keep **horizontal strictly integer** (`1×` or `2×` nearest-neighbor) and apply clean area/box resampling **vertically only** (or exact `5×` H / `6×` V? Too big — vertical-only linear/area at `@2x` keeps vertical strokes razor-sharp while eliminating uneven nearest-neighbor row-doubling artifacts!).
- **Subtle CRT Scanlines (`--scanlines`)**:
  - Upscale vertically by `2×` and dim every alternate scanline row by `20%–30%` (e.g. `rgb * 0.75`). Avoid heavy barrel distortion/chromatic aberration by default — Slack/Mattermost inline previews scale images down to ~360–720 px wide, where subtle scanlines read great and heavy blur destroys legibility.

---

## 3. Pixel-Perfect CP437 Bitmap Font Rendering

### 3.1 Raw Bitmap Font Architecture (Zero Font-Engine Dependencies)

Classic PC/Amiga text-mode fonts require **no TrueType/FreeType/HarfBuzz** stack at all. A complete 256-glyph font is simply a flat raw byte array:
- **IBM VGA 8×16**: `256 × 16 = 4,096 bytes` (4 KB!)
- **IBM VGA 8×8 (`VGA50`)**: `256 × 8 = 2,048 bytes` (2 KB!)
- **Amiga Topaz 8×16**: `256 × 16 = 4,096 bytes` (4 KB!)

Each byte encodes one 8-pixel scanline of a glyph, MSB (`bit 7`) = leftmost pixel `x=0`, LSB (`bit 0`) = rightmost pixel `x=7`:

```text
pixel_on(glyph_code, x, y):
  row_byte = font_bytes[glyph_code * glyph_height + y]
  if x < 8:
      return (row_byte >> (7 - x)) & 1
  else:  // 9th column (x == 8) when 9-pixel mode is enabled
      if 0xC0 <= glyph_code <= 0xDF:  // VGA Attribute Controller 0x10 LGE bit: (code & 0xE0) == 0xC0
          return row_byte & 1         // duplicate 8th column (bit 0)
      return 0                        // blank background spacing column
```

> **Important 9-Pixel Hardware Nuance (`0xB0`–`0xB2` vs `0xC0`–`0xDF`):** Authentic IBM VGA hardware checks `(code & 0xE0) == 0xC0` — duplicating column 8 **only** for `0xC0`–`0xDF` (right-connecting box-drawing glyphs `└..┌` and solid blocks `█▄▌▐▀`). The shading blocks `░▒▓` (`0xB0`–`0xB2`) fall *outside* `0xC0`–`0xDF`, so in strict 9-pixel mode they have a 1-pixel vertical gap on column 9. That is why **8-pixel mode should be the default** when SAUCE `LS == 00` or `01`, and **9-pixel mode** activates when SAUCE `LS == 10` or `--9px` is passed!

### 3.2 Font Sources & Licensing Hygiene

| Font Source | Fonts Included | License | Recommendation |
| :--- | :--- | :--- | :--- |
| **`libansilove`** (`src/fonts.c` / `fonts.h`) | IBM VGA 8×16 (`pc_80x25`), VGA 8×8 (`pc_80x50`), Codepages 737/775/850/852/855/857/860/861/862/863/865/866/869, Amiga Topaz 1/1+/2/2+, MicroKnight, P0T-NOoDLE, mOsOul | **BSD-2-Clause** *(permissive; retain copyright notice)* | **Best choice.** Raw byte arrays, proven gold-standard accuracy, tiny (~4 KB/font), compatible with MIT/BSD/Apache repo licenses. |
| **VileR's Ultimate Oldschool PC Font Pack** (`int10h.org`) | Massive collection of authentic IBM/clone ROM fonts (TTF/OTF/FON/raw) | **CC BY-SA 4.0** *(copyleft ShareAlike)* | Avoid bundling directly if repo is MIT/BSD/Apache, due to ShareAlike obligations on derivative font data. Great as optional user-supplied external font support. |
| **Clean-room / US ROM Bitmap Status** | Raw IBM BIOS 8×16 / 8×8 VGA ROM bitmaps | Bitmap typeface patterns are not copyrightable in the US (37 CFR § 202.1(e)); FreeDOS / SeaBIOS / `libansilove` distribute under permissive/FOSS terms | Embed `libansilove` BSD-2-Clause raw arrays (IBM VGA 8×16, IBM VGA 8×8, Amiga Topaz 2+ 8×16) with full attribution in `THIRD_PARTY_LICENSES`. |

### 3.3 Indexed-Palette PNG & GIF Rendering Strategy

| Canvas Color Depth | PNG Format | GIF Format | Typical Size (80×50 art) |
| :--- | :--- | :--- | :---: |
| **16-color VGA** (99% of classic `.ans`/`.asc`) | **4-bit / 8-bit Indexed Palette PNG** (exact 16-color VGA palette) | **Native 16-color (+1 transparent index) LZW GIF** — zero quantization loss! | **4–18 KB** PNG; **10–35 KB** 2-frame blink GIF |
| **256-color xterm** | **8-bit Indexed Palette PNG** (exact used colors ≤256) | **Native ≤256-color GIF** | **12–40 KB** PNG |
| **24-bit TrueColor** (`38;2` / PabloDraw `CSI t`) | **24-bit RGB PNG** (lossless) | Quantize to 256-color palette only if animated GIF requested | **30–120 KB** PNG |

**Why Palette-Indexed Rendering Wins:**
- **Razor-sharp edges** with zero anti-aliasing halo or JPEG/quantization artifacts.
- **Tiny file sizes** that upload instantaneously to Slack (`files.getUploadURLExternal`) and Mattermost (`/api/v4/files`), and stay far beneath animated GIF size caps.
- **Trivial blink frame synthesis**: for 2-frame blink GIFs, palette/cell swaps are practically instant.
- **Solid opaque dark background (`#000000`)** by default (with optional `--padding 16` dark border frame): prevents Slack/Mattermost light-mode themes from making dark ANSI art look washed out or jagged at the edges.

---

## 4. Local Machine Environment & Tech Stack Recommendation

### 4.1 Read-Only Local Environment Inventory

Inspected on **macOS 14.8.7 (Apple Silicon `arm64`, Darwin 23.6.0)**. Workspace `/Users/jstillwa/git/github.com/jstillwa/ansi_engine` is currently empty.

| Tool / Runtime | Status | Version / Path | Notes |
| :--- | :---: | :--- | :--- |
| **`go`** | Installed | **`go1.27.4 darwin/arm64`** (`/opt/homebrew/bin/go`) | Stdlib includes `image/png`, `image/gif`, `net/http`, `embed`, `testing`. |
| **`python3`** | Installed | **`Python 3.15.2`** (`/opt/homebrew/bin/python3`) | Default Python is 3.15; **no** 3rd-party packages (`PIL`, `pytest`, `httpx`, `numpy`) installed globally. |
| **`uv`** | Installed | **`uv 0.5.29`** (`/Users/jstillwa/.local/bin/uv`) | Local CPythons already cached: **3.9.6, 3.10.16, 3.11.12, 3.12.16, 3.13.18, 3.14.6, 3.15.2**. |
| **`node` / `npm`** | Installed | **`v26.13.0`** / **`npm 11.20.0`** (via `fnm`) | Also **`pnpm 12.4.2`**. |
| **`bun`** | Installed | **`1.4.4`** (`/opt/homebrew/bin/bun`) | Fast TS runtime + single-file bundler. |
| **`deno`** | Installed | **`2.9.8`** | Installed. |
| **`cargo` / `rustc`** | Installed | **`1.100.1`** (Homebrew) | Full Rust toolchain installed. |
| **`git` / `gh`** | Installed | **`git 2.39.5`** / **`gh 2.103.3`** | Ready when repo initialization begins. |
| **`ffmpeg`** | Installed | **`9.0.2`** (`/opt/homebrew/bin/ffmpeg`) | Useful for inspection/optional video export, not needed for core PNG/GIF. |
| **`magick`** | Installed | **ImageMagick `7.1.2-35`** | Useful for verification; avoid runtime dependency. |
| **`brew`** | Installed | **`7.0.17`** | — |
| `ansilove`, `figlet`, `toilet`, `viu`, `chafa`, `poetry`, `yarn` | **Not installed** | — | Engine should be self-contained (bundled bitmap & `.flf` fonts). |

---

### 4.2 Tech Stack Comparison Matrix

| Criterion | **Go (`go1.27.4`)** | **Python (`uv` + 3.12/3.13)** | **TypeScript (`Node 26` / `Bun 1.4`)** | **Rust (`1.100.1`)** |
| :--- | :--- | :--- | :--- | :--- |
| **Core Engine External Deps** | **Zero** (`image/png`, `image/gif`, `net/http`, `mime/multipart`, `embed`, `encoding/json`, `testing` all in stdlib!) | Medium (`Pillow`, `httpx` or `urllib`, `pytest`, `click`/`typer`) — must fetch wheels via `uv` (pin `<=3.13` to avoid 3.15 C-extension wheel lag) | Small–Medium (`pngjs`, `gifenc`, `vitest`/`bun test`) — pure JS avoids native `sharp`/`canvas` issues | Many crates (`png`, `gif`, `clap`, `serde`, `reqwest`, `tokio`) |
| **Animated Baud-Rate GIF Speed** | **Blazing fast** (~10–40 ms for 150 frames; native `gif.GIF` with per-frame `image.Paletted` sub-rects & `Disposal`!) | Fast with `bytearray` + `Pillow` `Image.frombytes`, slower if doing Python pixel loops | Fast (`Uint8Array` + `gifenc` works well in Bun/Node) | Blazing fast |
| **CLI Distribution** | Single static binary (`ansi-engine`), ~5 ms startup, cross-compilable | Needs venv / `uvx` / `pipx`, ~80–150 ms startup | Needs Node/Bun or `bun build --compile` | Single static binary |
| **Library Reusability** | Clean Go packages (`pkg/ansi`, `pkg/render`, `pkg/slack`, `pkg/mattermost`) | Best if users script in Python / Slack Bolt / Jupyter | **Best if also building a Mattermost React webapp plugin** (shared parser/renderer!) | Great Rust crate, higher barrier for casual scripts |
| **Local Offline Readiness** | **100% ready immediately** (zero package downloads needed!) | Needs `uv` network install of `Pillow`/`pytest` | Needs `npm`/`bun` install for `pngjs`/`gifenc` | Needs `cargo` crate downloads |
| **Testing & Golden Images** | Built-in `go test`, fast sub-second feedback | Excellent with `pytest` | Very good with `bun test` / `vitest` | Excellent with `cargo test` |

---

### 4.3 Recommended Stack & Architecture

#### Primary Recommendation: **Go (`go1.27.4`) — Zero-Dependency Stdlib Core**
For a rock-solid, self-contained, well-tested **CLI + library + Slack/Mattermost poster**, **Go** is the cleanest engineering fit on this machine:
1. **Zero external dependencies required for the entire product**: `//go:embed` embeds the 4 KB bitmap fonts and FIGlet `.flf` files directly into the binary; `image/png` writes exact 4-bit/8-bit paletted PNGs; `image/gif.EncodeAll` supports multi-frame animated GIFs with exact palettes, per-frame delays, `Disposal` modes, and sub-rectangle delta frames; `net/http` + `mime/multipart` handles Slack (`files.getUploadURLExternal` + `files.completeUploadExternal` + `chat.postMessage`) and Mattermost (`/api/v4/files` + `/api/v4/posts` + Incoming Webhooks).
2. **Instant builds & tests** (`go test ./...` in <1 s) with zero virtualenv, C-compiler, or Python 3.15 wheel friction.
3. **Performance**: Renders 150-frame baud-rate GIFs and CRT scanline passes in milliseconds with low memory usage.

#### Strong Alternatives (Depending on Coordinator / Platform Scope)
- **Choose Python (`uv` + Python 3.12/3.13 + `Pillow` + `pytest`)** if the primary audience wants a Python library to import into Python Slack/Mattermost bots or prefers Python's rapid prototyping & Pillow's built-in Lanczos/WebP support. *(Pin `requires-python = ">=3.12,<3.14"` in `pyproject.toml` and run via `uv` since local global `python3` is 3.15.2.)*
- **Choose TypeScript (`Bun 1.4` / `Node 26` + `pngjs` + `gifenc`)** *only if* a Mattermost custom post-type React webapp plugin (`registerPostTypeComponent`) or browser live-preview UI is in scope for v1, enabling a single shared ANSI/SAUCE parser across CLI and browser `<canvas>`.

#### Clean Modular Architecture (Stack-Agnostic Blueprint)

```text
ansi_engine/
├── cmd/ansi-engine/          # CLI entrypoint (convert, compose, inspect, post)
├── pkg/
│   ├── cp437/                # 256-entry CP437 <-> Unicode mapping + UTF-8/Latin-1 auto-detect
│   ├── sauce/                # SAUCE 00.5 + COMNT reader/writer + ANSiFlags bitfields
│   ├── ansi/                 # CSI/SGR/PabloDraw-t/pending-wrap parser -> Canvas (cells + frames)
│   ├── bbs/                  # Pipe codes (|00-|31), PCBoard (@X), box frames, FIGlet (.flf) banners
│   ├── font/                 # Embedded BSD-2-Clause raw bitmaps (VGA 8x16, 8x8, Topaz 8x16) + 9px LGE
│   ├── render/
│   │   ├── text.go           # Unicode text/code-block emitter (trim/wrap/emoji-safe options)
│   │   ├── png.go            # Palette-indexed & RGB PNG renderer (+ @2x, padding, CRT aspect/scanlines)
│   │   └── gif.go            # 2-frame VGA blink GIF + dirty-rect baud-rate draw-in GIF
│   ├── slack/                # Slack payload builder (Block Kit, cards, files.getUploadURLExternal)
│   └── mattermost/           # Mattermost payload builder (Markdown, attachments, KaTeX, /api/v4/files)
└── testdata/                 # Synthetic & golden .ans/.asc/.nfo/.diz + SAUCE fixtures
```
