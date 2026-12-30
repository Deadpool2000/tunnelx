#!/usr/bin/env bash
set -euo pipefail

VERSION="${VERSION:-0.1.0-dev}"
COMMIT="${COMMIT:-unknown}"
DATE="${DATE:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"
LDFLAGS="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.buildDate=${DATE}"

OUT_DIR="${OUT_DIR:-dist}"
rm -rf "${OUT_DIR}"
mkdir -p "${OUT_DIR}"

TARGETS=(
  "linux amd64"
  "linux arm64"
  "darwin amd64"
  "darwin arm64"
  "windows amd64"
  "windows arm64"
)

for target in "${TARGETS[@]}"; do
  read -r GOOS GOARCH <<< "${target}"
  EXT=""
  if [[ "${GOOS}" == "windows" ]]; then
    EXT=".exe"
  fi
  OUT_FILE="${OUT_DIR}/tunnelx-${GOOS}-${GOARCH}${EXT}"
  echo "Building ${OUT_FILE}..."
  CGO_ENABLED=0 GOOS="${GOOS}" GOARCH="${GOARCH}" go build -trimpath -ldflags "${LDFLAGS}" -o "${OUT_FILE}" ./cmd/tunnelx
done

(
  cd "${OUT_DIR}"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum tunnelx-* > checksums.txt
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 tunnelx-* > checksums.txt
  fi
)

echo "Built artifacts in ${OUT_DIR}:"
ls -lh "${OUT_DIR}"
