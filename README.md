<p align="center"><img src="assets/brand/Tenso-icon-192.png" width="96" alt="Tenso"></p>

# Tenso 転送

Send books to a jailbroken Kindle over Wi-Fi. Tenso runs a small web server on the Kindle with its own
touch screen for Start, Stop and Settings. Open the address on your phone, enter the PIN, and upload
EPUB, PDF, MOBI and other book files into any folder.

![Tenso on the Kindle](docs/screenshots/overview.png)

## Features

- **On-device app** with Start/Stop buttons, the address and PIN on screen, and a Settings page.
- **Phone web page**: upload files or whole folders, choose the upload folder, set it as the default,
  search, sort, rename, move, delete (multi-select), download, see free space.
- **Automatic PIN**, regenerated on every start. A phone can be remembered for 90 days; the Kindle can
  forget all saved devices. Five wrong PINs lock the login for a minute.
- **Settings:** default folder, book-only or any file type, port, keep screen awake, stop when idle.
- **No dependencies on the Kindle**: one static Go binary (standard library only), no KUAL, no FBInk.
  The screen is drawn directly to the e-ink framebuffer, following the approach of
  [KindleTweaks/jobman](https://github.com/KindleTweaks/jobman) and its slint backend.

## Requirements

A jailbroken Kindle that runs `.sh` files from the library (Véra with SH Integration). Developed for the
11th-gen (2024) Kindle; other models should work, but the e-ink and touch code has **not been tested on real
hardware yet**. Please [open an issue](https://github.com/nopan-studio/tenso/issues) with `tenso/gui.log` if something misbehaves.

## Install

Download `Tenso-<version>.zip` from the [Releases](https://github.com/nopan-studio/tenso/releases) page (or build it, below), connect the Kindle by USB and copy:

| From the zip | To the Kindle |
|---|---|
| `documents/Tenso.sh` and `documents/Tenso.sh.sdr/` | `documents/` |
| `tenso/` | the root of the Kindle drive (`/mnt/us/tenso/`) |

Eject and tap **Tenso** in the library. Tap **Start Tenso**, open the address shown on your phone
(same Wi-Fi) and enter the PIN.

If you see a blank white screen: press the power button once (this closes Tenso and returns to the home screen),
then send `tenso/gui.log` and `tenso/launcher.log`. They record which display update method the Kindle accepted.

Logs: `tenso/launcher.log`, `tenso/gui.log`, `tenso/server.log`. If the screen is ever stuck, hold the power
button for 40 seconds.

## Build

```sh
git clone https://github.com/nopan-studio/tenso.git && cd tenso
make test      # go vet + unit tests
make package   # cross-compiles for ARM/ARM64 and writes Tenso-<version>.zip
```

Needs Go 1.22+, Python 3 with Pillow and numpy, and `zip`. The binary is built with `CGO_ENABLED=0`.

### Layout

| Path | What |
|---|---|
| `src/` | Go program: web server (`main.go`), controller (`ctl.go`), settings (`config.go`), trusted devices (`trusted.go`), e-ink + touch (`display.go`, `gui.go`), screens (`ui.go`), web page (`web/index.html`) |
| `launcher/Tenso.sh.in` | Library launcher template (the cover is embedded at build time) |
| `art/` | Procedural brush-ink renderer, cover, logo and on-device UI asset generators |
| `assets/brand/` | Cover, logo and app icon |
| `tools/build_launcher.py` | Writes the launcher and its `.sdr/icon.png` cover |
| `docs/screenshots/` | On-device screens (rendered by the built-in test display) |

### Regenerating artwork

`make art` needs these fonts installed: Noto Serif CJK Bold, Noto Sans CJK Bold, DejaVu Sans Mono Bold and
Fira Sans (Regular, SemiBold). Cover and icon sizes: cover 1000x1500 (2:3, like a book cover).

### Testing the screens without a Kindle

```sh
cd src && go build -o /tmp/tenso .
TENSO_DIR=/tmp/t TENSO_BOOKS=/tmp/books TENSO_SCREEN=1072x1448 TENSO_SHOTS=/tmp/shot TENSO_STDIN_TAPS=1 /tmp/tenso gui
# every redraw is written to /tmp/shot<N>.png; type "x y" lines on stdin to tap
```

## Security notes

- The server serves the Kindle's whole user storage (`/mnt/us`). Hidden (`.`) folders and `.sdr` folders are
  not listed. Only empty folders can be deleted; files can be.
- Keep the PIN on. With "All files" enabled, anyone who gets in could upload scripts; "Books only" is the default.
- Path traversal is blocked server-side, uploads never overwrite (a ` (1)` suffix is added), and the PIN
  login is rate-limited.

## Command line

`tenso start | stop | status` control the server without the screen, and `tenso serve -addr :8080 -root /mnt/us -pin 1234`
runs it in the foreground.

## License

MIT. Fira Sans is used for the on-device text under the SIL Open Font License; Noto fonts likewise.
