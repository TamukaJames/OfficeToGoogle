#!/usr/bin/env bash
# Builds dist/OfficeToGoogle.exe (works on Linux, macOS or Windows with Go 1.22+ and Node.js).
# Optional: set GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET to build your client ID in.
set -euo pipefail
VERSION="${VERSION:-1.0.0}"
LDFLAGS="-s -w -H windowsgui"
if [[ -n "${GOOGLE_CLIENT_ID:-}" ]]; then
  LDFLAGS+=" -X main.builtinClientID=${GOOGLE_CLIENT_ID} -X main.builtinClientSecret=${GOOGLE_CLIENT_SECRET:-}"
fi
mkdir -p dist
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS" -o dist/OfficeToGoogle.exe .
[[ -d node_modules/resedit ]] || npm i --no-save resedit pe-library
node stamp.js dist/OfficeToGoogle.exe icons/app.ico "$VERSION"
