#!/usr/bin/env bash
set -euo pipefail

PKG="audio-studio"
VER="0.2.1"
REV="1"
ARCH="arm64"
DEB_NAME="${PKG}_${VER}-${REV}_${ARCH}.deb"

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

echo "[1/5] Running tests..."
go test -race ./...

echo "[2/5] Ensuring screenshots and 256x256 icon exist..."
if [[ ! -f "assets/images/audio-studio-icon.png" ]]; then
  go run ./cmd/shots -out assets/screenshots -scale 1 -icon assets/images/audio-studio-icon.png
fi

echo "[3/5] Cross-compiling ${ARCH} binary..."
mkdir -p dist
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o "dist/${PKG}" ./cmd/audio-studio

echo "[4/5] Staging Debian package..."
STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT

mkdir -p "$STAGE/DEBIAN"
mkdir -p "$STAGE/usr/share/APPLaunch/bin"
mkdir -p "$STAGE/usr/share/APPLaunch/applications"
mkdir -p "$STAGE/usr/share/APPLaunch/share/images"

install -m 0755 "dist/${PKG}" "$STAGE/usr/share/APPLaunch/bin/${PKG}"
install -m 0644 "assets/images/audio-studio-icon.png" "$STAGE/usr/share/APPLaunch/share/images/audio-studio-icon.png"

cat > "$STAGE/usr/share/APPLaunch/applications/${PKG}.desktop" <<EOF
[Desktop Entry]
Type=Application
Name=Audio Studio
Comment=96 kHz acoustic spectrum, anomaly watch, SoundNet-2D ML & ultrasonic lab
Exec=/usr/share/APPLaunch/bin/${PKG}
Terminal=false
Sysplause=true
Icon=share/images/audio-studio-icon.png
Categories=AudioVideo;Utility;
StartupNotify=false
EOF
chmod 0644 "$STAGE/usr/share/APPLaunch/applications/${PKG}.desktop"

SIZE_KB="$(du -sk "$STAGE/usr" | awk '{print $1}')"
cat > "$STAGE/DEBIAN/control" <<EOF
Package: ${PKG}
Version: ${VER}-${REV}
Section: sound
Priority: optional
Architecture: ${ARCH}
Installed-Size: ${SIZE_KB}
Maintainer: Zhenya <61760187+igenexxx@users.noreply.github.com>
Description: 96 kHz acoustic spectrum, anomaly watch, SoundNet-2D ML & ultrasonic lab
 Audio Studio unlocks CardputerZero's ES8389 audio codec for real-time
 FFT/Log-RTA/Mel spectrograms, 96 kHz ultrasonic inspection (18-48 kHz),
 YIN chromatic pitch tuning, DTMF/hum/alarm decoding, pre-trigger anomaly
 WAV recording, on-device INT8 SoundNet-2D & AnomalyAE-2D neural models,
 32D Few-Shot custom sound matching, speaker tone generator, and opt-in MCP.
EOF

echo "[5/5] Building dist/${DEB_NAME}..."
dpkg-deb --root-owner-group --build "$STAGE" "dist/${DEB_NAME}"
ls -lh "dist/${DEB_NAME}"
