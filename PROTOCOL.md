# Glorious Model O protocols

Status: transcribed, not yet checked on hardware by odd. No code is copied; the Go code is written from the sources below.

| Family | Devices | Source |
|---|---|---|
| SinoWealth (wired) | Model O / O- `258A:0036`, Model O Eternal `3794:A000` | [libratbag](https://github.com/libratbag/libratbag) `src/driver-sinowealth.c` (MIT) |
| Core (wireless generation) | Model O Wireless `2011`/`2022`, O- Wireless `2013`/`2024`, O Pro Wireless `2015`/`2027`, Model O 2 PRO `2019`/`2033`, O 2 PRO 4K/8K `201B`/`2035` (VID `258A`, cable/receiver) | [glorious-web-launcher](https://github.com/m24ih/glorious-web-launcher) `hid/sinowealth.rs` and device data extracted from Glorious CORE (MIT); [mxw](https://github.com/korkje/mxw) (MIT) |

Not covered, no open protocol description found: Model O 2 Wireless (PixArt, `093A:822A` cable, `822B` Bluetooth, `822D` receiver), Model O 2 Wired (`320F:823A`) and the newer wired Model O revision (`320F:8888`). They need a capture of Glorious CORE traffic.

## SinoWealth (wired)

Feature reports:

- `5` (6 bytes): commands `[5, cmd, args...]`; the answer is read back as feature report 5. `0x01` firmware (bytes 2..5, often ASCII such as `V103`), `0x02` active profile (byte 2, 1-based; write `[5, 2, n]` to switch).
- `4` (or `6` on "long" firmware, when the descriptor has feature report 6): the configuration block. Send command `0x11` / `0x21` / `0x31` (profile 1/2/3), then get feature report 4 with a 520-byte buffer; the mouse returns 123..167 bytes. Write the whole block back as report 4 with byte 1 = the same command and byte 3 = block size − 8.

Block offsets:

| Offset | Content |
|---|---|
| 9 | sensor: `0x06` PMW3360, `0x0E` PMW3327, `0x0B` PAW3325, `0x0F` PMW3389, `0x08` PMW3212 |
| 10 | low nibble polling rate (1 = 125, 2 = 250, 3 = 500, 4 = 1000 Hz), high nibble flags (`0x8` = separate X/Y DPI) |
| 11 | low nibble stage count, high nibble active stage (1-based, counting enabled slots only) |
| 12 | disabled slots bitmask |
| 13..28 | 8 DPI bytes, or 8 X/Y pairs with the X/Y flag |
| 29..52 | stage colours |
| 129 | lift-off: 1 = 2 mm, 2 = 3 mm, `0xFF` = set by a separate command (long blocks only) |

DPI byte: `dpi / 100 − 1` for PMW3360, PMW3327 and PAW3325, `dpi / 100` otherwise. Model O max: 12000.

## Core

Unnumbered 64-byte feature reports on the vendor collection usage page `0xFFFF`, usage `0`. Request:

```
[report 0, 0, 0, target, len, category, opcode, payload...]
target 2 = mouse (also through the receiver), 0 = receiver
```

Read the answer with get feature report 0 about 80 ms later (the receiver relays over the radio). Without the report ID byte: `[status, ..., opcode echo at 5, payload from 6]`. Status `0xA1` ok, `0xA0` busy, `0xA2` failure, `0xA3` unsupported, `0xA4` mouse not reachable. Writes are not acknowledged; read the value back.

| Category / opcode | Payload | Answer |
|---|---|---|
| 0 / `0x81` firmware | `0, 0, 0` | `+6..+9` version bytes |
| 0 / `0x83` battery | `0, 0` | `+6` charging, `+7` percent (0 means 1) |
| 0 / `0x85` profile | `0` | `+6` active profile (1-based) |
| 1 / `0x81` DPI stages | `profile, 0` | `+7` count, then 4 bytes per stage `[xHi, xLo, yHi, yLo]` |
| 1 / `0x82` active stage | `profile, 0` | `+7` stage (1-based) |
| 1 / `0x80` polling rate | `profile, 0` | `+6` selector |
| 1 / `0x88` lift-off | `profile, 0` | `+6` or `+7`: 1 or 2 mm |
| 1 / `0x01` set DPI stages | `profile, count, stages...` | |
| 1 / `0x00` set polling | `selector` (`0x0A` with `profile, selector` on the O 2 PRO generation) | |
| 1 / `0x08` set lift-off | `mm` (`profile, mm` on the O 2 PRO generation) | |

Polling selector: 125 = `0x08`, 250 = `0x04`, 500 = `0x02`, 1000 = `0x01`, 2000 = `0x20`, 4000 = `0x40`, 8000 = `0x80`.
