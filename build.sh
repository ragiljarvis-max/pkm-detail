#!/usr/bin/env bash
# build.sh — dua artefak wajib: Linux statis (glibc-free) + Windows portable.
set -e
cd "$(dirname "$0")"

case "${1:-}" in
clean)
  rm -rf pkm-detail pkm-detail_*_portable.exe
  echo "bersih."
  exit 0
  ;;
esac

VERSION=$(grep -oP 'AppVersion\s*=\s*"\K[^"]+' version.go)
OUT="bin/V${VERSION}"
mkdir -p "$OUT"

STAMP="$(date +%Y-%m-%d.%H:%M:%S)"
LDFLAGS="-s -w -X main.BuildStamp=$STAMP"

echo "==> linux/amd64 (statis, bebas glibc)"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -buildvcs=false -ldflags "$LDFLAGS" \
  -o "${OUT}/pkm-detail_V${VERSION}_linux-amd64" .

echo "==> windows/amd64 (portable, tanpa jendela cmd)"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
  go build -trimpath -buildvcs=false -ldflags "-H=windowsgui $LDFLAGS" \
  -o "${OUT}/pkm-detail_V${VERSION}_portable.exe" .

echo "==> guard glibc"
BIN="${OUT}/pkm-detail_V${VERSION}_linux-amd64"
if ! file "$BIN" | grep -q 'statically linked'; then
  echo "GAGAL: binary tidak statis" >&2; exit 1
fi
if ldd "$BIN" 2>&1 | grep -q 'not a dynamic executable'; then
  :
else
  echo "GAGAL: binary menyentuh dynamic library" >&2; exit 1
fi
if ! go version -m "$BIN" | grep -q 'CGO_ENABLED=0'; then
  echo "GAGAL: CGO_ENABLED bukan 0" >&2; exit 1
fi

echo "==> checksum"
( cd "$OUT" && sha256sum pkm-detail_* > sha256sums.txt )

echo ""
echo "selesai: $OUT"
ls -lh "$OUT"
echo "versi: $("$BIN" --version)"
