# Third-party material

## Fonts (bundled, embedded in the binary)

| Files | Font | Copyright | Licence |
|---|---|---|---|
| `internal/render/fonts/Inter-*.ttf` | Inter | Copyright (c) 2016 The Inter Project Authors (https://github.com/rsms/inter) | SIL Open Font License 1.1, `internal/render/fonts/OFL-Inter.txt` |
| `internal/render/fonts/JetBrainsMono-*.ttf` | JetBrains Mono | Copyright 2020 The JetBrains Mono Project Authors (https://github.com/JetBrains/JetBrainsMono) | SIL Open Font License 1.1, `internal/render/fonts/OFL-JetBrainsMono.txt` |

The font files are unmodified. The MIT licence of this repository does not apply to them.

## Go modules (not bundled; fetched at build time)

| Module | Why | Licence |
|---|---|---|
| `golang.org/x/image` | parses the fonts and draws text (`font/opentype`) | BSD-3-Clause |
| `golang.org/x/sys` | serial port settings (termios) and `statfs` for disk usage | BSD-3-Clause |
| `golang.org/x/text` | indirect, required by `golang.org/x/image` | BSD-3-Clause |

## Protocol reference: turing-smart-screen-python

The serial protocol of the "revision A" panel is not documented by its maker. `internal/lcd` was written
with [turing-smart-screen-python](https://github.com/mathoudebine/turing-smart-screen-python)
(Copyright (C) 2021 Matthieu Houdebine, GPL-3.0-or-later) as the reference for that protocol, namely
`library/lcd/lcd_comm_rev_a.py`, and then checked against a real panel.

What `internal/lcd` shares with that file is the protocol itself:

- the command bytes (reset 101, screen off 108, screen on 109, brightness 110, orientation 121, bitmap 197);
- the 6-byte command header: four 10-bit coordinates packed into five bytes, then the command byte;
- the 16-byte orientation packet (orientation + 100, then width and height as two bytes each);
- the inverted brightness scale (0 = brightest, 255 = darkest) and its rounding;
- pixel data as little-endian RGB565, sent in chunks of 8 × panel width bytes;
- the serial settings (115200 baud, RTS/CTS) and the roughly 5 seconds a panel needs after a reset.

No file, class, function body or comment of that project is included. The Go code has its own structure
(pure packet encoders, a display type with reopen/back-off/reset-before-reuse, rotation, a changed-tile
differ) and none of the reference's (update queue, model detection, port auto-detection, image handling).
The header packing (`EncodeCmd`, four 10-bit fields in one 40-bit word) and the brightness byte
(`EncodeBrightness`, integer arithmetic) are written in deskpanel's own form; tests pin their output to
fixed byte vectors checked on the panel.

On that basis this repository is published under the MIT licence. If you are the author of the reference
project and see it differently, please open an issue.
