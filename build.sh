#!/usr/bin/env bash
# Builds the Windows package in dist/Touch POS/ and its zip, then refreshes the browser demo.
# Needs Go 1.24 or later (stdlib only, no downloads) and Python 3.  MT24–O.5.5
set -euo pipefail
cd "$(dirname "$0")"
VERSION=$(sed -n 's/.*version *= *"\([0-9.]*\)".*/\1/p' companion/main.go)
OUT="dist/Touch POS"
rm -rf dist && mkdir -p "$OUT"

(cd companion && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
  go build -trimpath -ldflags "-s -w -H windowsgui" -o "../$OUT/TouchPOS.exe" .)

cp -r app "$OUT/app"
cp -r seed "$OUT/Seed"
cp installer/Install-Touch-POS.bat installer/Read-Me-First.txt installer/touchpos.ico "$OUT/"

python3 tools/build-demo.py
(cd dist && zip -qr "Touch-POS-$VERSION-windows.zip" "Touch POS")
echo "Built $OUT and dist/Touch-POS-$VERSION-windows.zip"
