# Third-Party Licenses

`ansi_engine` embeds third-party bitmap font tables and FIGlet `.flf` banner fonts directly in the binary via `//go:embed`. All bundled third-party assets are verified permissive-licensed (BSD-2-Clause and BSD-3-Clause).

---

## 1. libansilove Raw Bitmap Fonts (`pkg/font/data/*.bin`)

- **Upstream Repository:** https://github.com/ansilove/libansilove
- **Pinned Commit:** `f50220ebb8bcfbe932dff0503a5134758a1864f0`
- **License:** BSD-2-Clause (`SPDX-License-Identifier: BSD-2-Clause`)
- **Upstream License URL:** https://github.com/ansilove/libansilove/blob/f50220ebb8bcfbe932dff0503a5134758a1864f0/LICENSE

### Bundled Files

| Local File | Upstream Source | Dimensions / Size | SHA-256 |
| :--- | :--- | :---: | :--- |
| `pkg/font/data/vga8x16.bin` | `src/fonts/font_pc_80x25.h` (`IBM VGA` / CP437) | 8×16 (4,096 bytes) | `ff3640ffffdd774ec56ee7ecacf7bce8324a67071155ade07f4c6380fa879025` |
| `pkg/font/data/vga8x8.bin` | `src/fonts/font_pc_80x50.h` (`IBM VGA50` / CP437) | 8×8 (2,048 bytes) | `b8c58a575869ca4f1e8faf94cdd55781f89bdc1db64575d6ef38c4575bb04f0f` |
| `pkg/font/data/topaz8x16.bin` | `src/fonts/font_amiga_topaz_1200_plus.h` (`Amiga Topaz 2+` / ISO-8859-1) | 8×16 (4,096 bytes) | `60e9f94ca39ee4a688920c6cc96496af0ad10fa21b3cc7971aae18383d8a1437` |

### Full License Text (BSD-2-Clause)

```text
Copyright (c) 2011-2026, Stefan Vogt, Brian Cassidy, and Frederic Cambus
All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are met:

  * Redistributions of source code must retain the above copyright
    notice, this list of conditions and the following disclaimer.

  * Redistributions in binary form must reproduce the above copyright
    notice, this list of conditions and the following disclaimer in the
    documentation and/or other materials provided with the distribution.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS"
AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE
IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE
ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS
BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR
CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF
SUBSTITUTE GOODS OR SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS
INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN
CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE)
ARISING IN ANY WAY OUT OF THE USE OF THIS SOFTWARE, EVEN IF ADVISED OF THE
POSSIBILITY OF SUCH DAMAGE.
```

---

## 2. FIGlet Banner Fonts (`pkg/figlet/fonts/*.flf`)

- **Upstream Repository:** https://github.com/cmatsuoka/figlet (Official FIGlet 2.2.5 distribution)
- **Pinned Commit:** `202a0a8110650a943f1125f536b3bb455cf72ee1`
- **License:** BSD-3-Clause (`SPDX-License-Identifier: BSD-3-Clause`)
- **Upstream License URL:** https://github.com/cmatsuoka/figlet/blob/202a0a8110650a943f1125f536b3bb455cf72ee1/LICENSE

### Bundled Files

| Local File | Upstream Source | Authors / Modifiers (from font headers) | Size | SHA-256 |
| :--- | :--- | :--- | :---: | :--- |
| `pkg/figlet/fonts/standard.flf` | `fonts/standard.flf` | Glenn Chappell & Ian Chai (3/93); modified by John Cowan, Paul Burton (12/96), Patrick Gillespie (2012-05) | 28,521 bytes | `42df7980ad15f73699b0272633882811e3b6b79699e67cd79f40893d2fe310c1` |
| `pkg/figlet/fonts/small.flf` | `fonts/small.flf` | Glenn Chappell (4/93); modified by Paul Burton (12/96) | 12,235 bytes | `c275f3cf053af2eec87804fe60ad5cc865dbb25ea65d5cbbe09a27f332c714f0` |
| `pkg/figlet/fonts/slant.flf` | `fonts/slant.flf` | Glenn Chappell (3/93); modified by Paul Burton (12/96) | 15,520 bytes | `776d70bf97e03e5753690bad342eb02f989b12571b018fa87dd3a67c8d16dc42` |
| `pkg/figlet/fonts/banner.flf` | `fonts/banner.flf` | Ryan Youck (8/94), Katakana by Vinney Thai, Cyrillic from koi8x8 BDF; merged by John Cowan; modified by Paul Burton (12/96) | 31,897 bytes | `7312d534e44dbc1d5768ea34e588a8c58aad1842faa9bd721a472db561cb2522` |

### Full License Text (BSD-3-Clause)

```text
Copyright (C) 1991, 1993, 1994 Glenn Chappell and Ian Chai
Copyright (C) 1996, 1997, 1998, 1999, 2000, 2001 John Cowan
Copyright (C) 2002 Christiaan Keet
Copyright (C) 2011 Claudio Matsuoka
All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions
are met:

1. Redistributions of source code must retain the above copyright
   notice, this list of conditions and the following disclaimer.
2. Redistributions in binary form must reproduce the above copyright
   notice, this list of conditions and the following disclaimer in the
   documentation and/or other materials provided with the distribution.
3. Neither the name of the copyright holders nor the names of their
   contributors may be used to endorse or promote products derived
   from this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS
FOR A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE
COPYRIGHT HOLDERS OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT,
INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING,
BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS
OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND
ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY,
OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF
THE USE OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH
DAMAGE.
```
