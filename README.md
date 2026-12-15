# Touch POS

An offline touchscreen till for small cafés. The touchscreen runs one page in Chrome, and a 6 MB companion program prints the receipts, writes the daily PDF report and keeps the backups. No internet, no database server, no runtime to install. It is in daily use at a café since December 2026.

**Website and live demo:** https://mt24learning.github.io/offline-touch-pos/

![The sale screen: the six most-sold items, categories with pictures, a keypad for any amount and the ticket with its Encaisser button](docs/screenshots/01-sale.png)

The interface is in French, as it is at the counter. The demo café, its menu and its prices are fictitious.

## Built to stay up all day

Touch POS was written to replace a heavier till that froze when it was left open for hours. Every part that could hang now has a deadline or a way back.

- **A watchdog on the window.** The page checks in every 30 seconds. If it falls silent for three minutes, the companion reopens the window. Time spent in Windows sleep is not counted as a freeze, and the window is reopened at most five times an hour.
- **Printing with a deadline.** Receipts go to the printer as raw ESC/POS bytes from a separate goroutine, with a 10-second limit. A jammed or unplugged printer shows a message and a reprint button; the sale is already saved.
- **Atomic saves, retried.** Every data file is written to a temporary file, flushed to disk and renamed over the old one. A failed save is retried every 8 seconds while the till keeps working.
- **Nothing lost on a restart.** The ticket being typed survives a reload or a power cut, the day stays open until someone closes it, and the program starts with Windows.
- **No sleep, no removable disk.** The installer turns off Windows sleep on mains power. The program and its data live on the computer's own disk; a USB stick only ever carries a copy.
- **A backup at every closing.** Closing the day writes a local backup (the last 60 are kept), and one tap copies everything to a USB stick.

## What the person at the counter does

| Task | How |
|---|---|
| Sell | Tap items (the six most sold are at the top), or type any amount on the keypad, then **Encaisser**. Items can have a fixed price, a choice of prices, or a free price. |
| Change the menu | **Modifier le menu**: change a price, add a category with a picture, add or delete a product, with an on-screen keyboard. |
| Check the day | **Journal**: every ticket, totals, sales by product. A wrong ticket is struck out, stays visible and is no longer counted. |
| Close the day | **Clôturer la journée**: a PDF report in the desktop folder *Rapports Touch POS*, a printed summary and a backup. The next sale opens a new service number. |
| Settings | **Réglages**: choose the printer, print a test ticket, pick the accent code page that prints correctly, customer ticket and owner copy, USB backup. |

| | |
|---|---|
| ![Journal of the day](docs/screenshots/07-journal.png) | ![New category with an on-screen keyboard](docs/screenshots/06-new-category.png) |
| ![Day closed, PDF report saved](docs/screenshots/08-closed.png) | ![Settings: printer, accents, backups](docs/screenshots/09-settings.png) |

## Install on a till

Requirements: Windows 10 or 11, Google Chrome or Microsoft Edge, an ESC/POS receipt printer installed as a Windows printer, and a touchscreen of 1024 × 768 or larger (the screen scales to fit).

1. Download [`Touch-POS-1.1.0-windows.zip`](download/Touch-POS-1.1.0-windows.zip) (3 MB) and copy its `Touch POS` folder to a USB stick.
2. On the till, double-click `Install-Touch-POS.bat`. It copies the program to `%USERPROFILE%\Touch POS`, adds a desktop icon, starts it with Windows and turns off sleep on mains power. An update never touches the `Data` folder.
3. Open Touch POS, go to **Réglages** and print a test ticket. Tap the number of the line whose accents print correctly.
4. Replace the example menu from the screen. The shop name, receipt footer and currency are set in `Data\settings.json`:

```json
{ "shopName": "Café du Coin", "footer": "Merci de votre visite", "currency": "DH", "printer": "", "codepage": "ascii", "columns": 48 }
```

An empty `printer` uses the Windows default printer. `columns` is 48 for 80 mm paper and 32 for 58 mm paper.

## How it works

```
 Chrome app window (kiosk)          TouchPOS.exe (Go, standard library only)        Thermal printer
 app/index.html            <-- HTTP 127.0.0.1:8024 -->  serves the page,          -- RAW job via -->   ESC/POS
 plain JavaScript, pdf-lib                              keeps Data\*.json,           winspool.drv
                                                        watches the window
```

The page does everything a person sees. The companion does what a browser may not do: talk to the printer, write files and open folders. It only answers requests addressed to `127.0.0.1:8024`, and only one copy runs at a time.

| Endpoint | Purpose |
|---|---|
| `GET/PUT /api/data/<name>` | Read or atomically write `Data\<name>.json` (menu, settings, open service, day archives) |
| `POST /api/print?printer=` | Send raw bytes to a Windows print queue, with a 10 s deadline |
| `GET /api/printers` | List the installed printers and the default one |
| `PUT /api/file/images/<name>`, `PUT /api/file/Reports/<name>` | Store a category picture or a PDF report |
| `POST /api/backup[?drive=]` | Copy the data to `Data\Backups` or to a USB stick |
| `GET /api/drives`, `GET /api/open`, `GET /api/ping`, `GET /api/quit` | USB sticks, open a folder, heartbeat, quit |

Folders on the till:

```
Touch POS\
  TouchPOS.exe, touchpos.ico
  app\                the till page (replaced by updates)
  Seed\               the starting menu and pictures, copied once on first start
  Data\               menu.json, settings.json, service.json, one archive per closed day,
                      images\, Backups\, touchpos.log   (never touched by updates)
Desktop\Rapports Touch POS\   one PDF report per day
```

## Build from source

Go 1.24 or later is the only build dependency for the program; Python 3 regenerates the demo page.

```bash
./build.sh            # dist/Touch POS/ and dist/Touch-POS-<version>-windows.zip
./build.sh --release  # also replaces the package in download/
```

or just the program:

```bash
cd companion
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o TouchPOS.exe .
```

On Linux or macOS, `go build` makes a development build that writes print jobs to `Data/last-print-*.bin`. Run it with `TOUCHPOS_NO_WINDOW=1` to serve the page without opening a window.

The end-to-end test builds that development program and drives the page with Playwright through sales, menu editing, ticket deletion, day closing, settings and backups:

```bash
pip install playwright && python -m playwright install chromium
python tests/e2e.py               # --shots refreshes docs/screenshots/
```

## Repository layout

```
index.html      project website (GitHub Pages)
app/            the till page, its font and pdf-lib
companion/      the Windows companion program (Go)
seed/           the example menu, settings and category pictures
installer/      Install-Touch-POS.bat, Read-Me-First.txt, icon
demo/           the browser demo: shim.js stands in for the companion; till.html is generated
tests/          end-to-end test
tools/          build helpers: demo page, category pictures, icon, social preview
docs/           screenshots
download/       the Windows package linked from the website
```

## Licence

Code under the [MIT licence](LICENSE). The Archivo font is under the SIL Open Font License 1.1 (`app/fonts/`), and pdf-lib under the MIT licence (`app/lib/`). The category pictures are original drawings made for this project.

Built by **Mohammed Tahri** ([LinkedIn](https://www.linkedin.com/in/mohammed-tahri24), [MT24Learning](https://github.com/MT24Learning)), signature MT24–O.5.5.
