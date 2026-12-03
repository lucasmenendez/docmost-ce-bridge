#!/usr/bin/env sh
set -eu

: "${VERSION:?set VERSION, for example 0.1.0}"
COMMIT="${COMMIT:-unknown}"
OUT="${OUT:-dist}"

ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
cd "$ROOT"

rm -rf "$OUT"
mkdir -p "$OUT"

LDFLAGS="-s -w \
-X github.com/lucasmenendez/docmost-ce-bridge/internal/version.Version=${VERSION} \
-X github.com/lucasmenendez/docmost-ce-bridge/internal/version.Commit=${COMMIT}"

build() {
	os=$1
	arch=$2
	label=$3
	goarm=${4:-}
	go386=${5:-}

	name="docmost-bridge_${VERSION}_${os}_${label}"
	ext=""
	if [ "$os" = "windows" ]; then
		ext=".exe"
	fi

	env CGO_ENABLED=0 \
		GOOS="$os" GOARCH="$arch" GOARM="$goarm" GO386="$go386" \
		GOAMD64=v1 GOARM64=v8.0 \
		go build -trimpath -buildvcs=false -ldflags "$LDFLAGS" \
		-o "$OUT/${name}${ext}" ./cmd/docmost-bridge

	if [ "$os" = "windows" ]; then
		(cd "$OUT" && zip -q "${name}.zip" "${name}${ext}" && rm "${name}${ext}")
	else
		(cd "$OUT" && tar -czf "${name}.tar.gz" "${name}${ext}" && rm "${name}${ext}")
	fi
}

build linux amd64 amd64
build linux arm64 arm64
build linux arm armv7 7
build linux arm armv6 6
build linux 386 386 "" softfloat
build linux riscv64 riscv64
build linux ppc64le ppc64le
build linux s390x s390x
build darwin amd64 amd64
build darwin arm64 arm64
build windows amd64 amd64
build windows arm64 arm64

if command -v sha256sum >/dev/null 2>&1; then
	(cd "$OUT" && sha256sum ./*.tar.gz ./*.zip > checksums.sha256)
else
	(cd "$OUT" && shasum -a 256 ./*.tar.gz ./*.zip > checksums.sha256)
fi

echo "release artifacts written to ${OUT}/"
