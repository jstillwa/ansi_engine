# Changelog

All notable changes to `ansi_engine` are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed

- Switched project license from MIT to Apache-2.0 and added a `NOTICE` attribution file.

## [0.1.0] - 2026-12-20

### Added

- **CP437, Amiga, and SAUCE 00.5 Parsing (`pkg/cp437`, `pkg/sauce`, `pkg/ansi`)**:
  - Full IBM CP437 and Amiga ISO-8859-1 conversion tables, reverse encoding, and encoding auto-detection.
  - SAUCE 00.5 and `COMNT` metadata reader, stripper, and writer.
  - Streaming VT100/ANSI/BBS parser supporting CSI cursor movement, 16-color IBM VGA (including `#AA5500` brown), non-iCE blink vs. iCE bright backgrounds (`BG 8-15`), 256-color xterm, and 24-bit TrueColor, plus ANSI re-serialization.
- **Embedded Bitmap and FIGlet Fonts (`pkg/font`, `pkg/figlet`)**:
  - Embedded BSD-licensed IBM VGA `8x16` and `8x8` bitmap fonts (with 9-pixel line-graphics extension) and Amiga Topaz 2+.
  - Zero-dependency FIGfont v2 parser and smushing renderer with bundled `standard`, `small`, `slant`, and `banner` fonts.
  - Full upstream attribution and SHA-256 checksums in [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md).
- **BBS Bulletin Composer and Interactive Menus (`pkg/bbs`)**:
  - Inline markup parsers for Mystic/Renegade pipe codes (`|00`-`|31`), PCBoard (`@X<bg><fg>`), and Synchronet Ctrl-A.
  - Five VGA color themes (`classic-bbs`, `amber`, `green-crt`, `ice-blue`, `cyber`), CP437 box frames, drop shadows, metadata fields, and FIGlet banners.
  - Multi-screen interactive CRT menu composer with lightbar selection and hotkey navigation.
- **Image, Animation, Text, and Mosaic Rendering (`pkg/render`)**:
  - Palette-indexed and TrueColor PNG renderer with scaling, opaque CRT bezel, optional legacy 4:3 aspect correction, and CRT scanlines.
  - Two-frame dirty-rect VGA blink GIF renderer and baud-rate modem draw-in GIF renderer enforcing Mattermost's `33,177,600` pixel-frame limit and browser delay floor (`>= 2 cs`).
  - Clean Unicode text export, Unicode square and custom VGA emoji mosaics, and 16-color VGA custom emoji PNG pack generator.
- **Slack and Mattermost Adapters (`pkg/slack`, `pkg/mattermost`)**:
  - Slack 3-step external file upload (`files.getUploadURLExternal` -> upload -> `files.completeUploadExternal`), Block Kit media/card/menu builders, `ModalView` support, Incoming Webhook client, and offline `DryRunPlan`.
  - Mattermost `/api/v4/files` + `/api/v4/posts` client, Webhook client, ```` ```ascii ```` text/card chunking (`<= 16,383` runes), opt-in KaTeX output, and single-round-trip interactive menu `ActionUpdateResponse`.
- **CLI, Local Menu Server, and Examples (`cmd/ansi-engine`, `examples/`)**:
  - `ansi-engine` CLI with `inspect`, `render`, `compose`, `menu`, `serve-menu`, `emoji-pack`, and `send` subcommands.
  - Local `serve-menu` HTTP server with browser CRT demo, ETag-cached `GET /menu.png`, `POST /slack/actions`, and `POST /mattermost/actions`.
  - Showcase artwork and specs: `welcome.ans`, `ice_cyber.ans`, `file_id.diz`, and `bbs_menu.json`.

[Unreleased]: https://github.com/jstillwa/ansi_engine/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/jstillwa/ansi_engine/releases/tag/v0.1.0
