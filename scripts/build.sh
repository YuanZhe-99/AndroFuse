#!/bin/bash
# Builds AndroFuse Windows packages (`windows/amd64` and `windows/arm64`) with `mygo build`.
#
#   scripts/build.sh
#   scripts/build.sh windows/amd64 windows/arm64
#
# When CORE_PREBUILT=1 is set (CI release pipeline), the script expects
# `resources/<goos>-<goarch>/bin/androfuse_core.dll` to already exist and focuses on
# Go helpers, PE verification (INV-10), Ed25519 bundle signing (`tools/sign`),
# license packaging, and `go tool mygo build`.
set -euo pipefail
cd "$(dirname "$0")/.."

targets=("$@")
if [ ${#targets[@]} -eq 0 ]; then
	targets=("$(go env GOOS)/$(go env GOARCH)")
fi

rust_target() {
	case "$1" in
	windows/amd64) echo x86_64-pc-windows-msvc ;;
	windows/arm64) echo aarch64-pc-windows-msvc ;;
	*) echo "unsupported target $1" >&2; exit 1 ;;
	esac
}

version=$(sed -n 's/^const Version = "\(.*\)"/\1/p' internal/version/version.go)
mkdir -p resources/licenses build
cp LICENSE THIRD_PARTY_NOTICES.md resources/licenses/

# Ship the same-version Companion APK in companion/ next to androfuse.exe (the release workflow
# downloads it there; locally it comes from `go run ./tools/buildapk`).
apk="build/AndroFuse-$version-android-arm64.apk"
if [ -f "$apk" ]; then
	mkdir -p resources/windows/companion
	cp "$apk" resources/windows/companion/
fi

# Bundle minimal official Google platform-tools (adb.exe + USB DLLs + NOTICE.txt) alongside
# androfuse.exe in resources/windows/platform-tools/ so fresh consumer PCs work out of the box
# without mixing external binaries into bin/ where tools/checkpe enforces native PE headers.
pt_dir="resources/windows/platform-tools"
if [ ! -f "$pt_dir/adb.exe" ]; then
	pt_zip=".dev/cache/platform-tools-latest-windows.zip"
	if [ ! -f "$pt_zip" ] && command -v curl >/dev/null 2>&1; then
		mkdir -p .dev/cache
		curl -fsSL "https://dl.google.com/android/repository/platform-tools-latest-windows.zip" -o "$pt_zip.tmp" && mv "$pt_zip.tmp" "$pt_zip" || rm -f "$pt_zip.tmp"
	fi
	if [ -f "$pt_zip" ] && command -v unzip >/dev/null 2>&1; then
		rm -rf "$pt_dir.tmp"
		mkdir -p "$pt_dir.tmp" "$pt_dir"
		unzip -oqj "$pt_zip" \
			"platform-tools/adb.exe" \
			"platform-tools/AdbWinApi.dll" \
			"platform-tools/AdbWinUsbApi.dll" \
			"platform-tools/NOTICE.txt" \
			-d "$pt_dir.tmp"
		unzip -oqj "$pt_zip" "platform-tools/libwinpthread-1.dll" -d "$pt_dir.tmp" >/dev/null 2>&1 || true
		rm -rf "$pt_dir"
		mv "$pt_dir.tmp" "$pt_dir"
	fi
fi

# Ship the pinned, SHA-256-verified scrcpy-server next to androfuse.exe: every ADB mirror and the
# Enhanced mode daemon push it to phones, so a package without it cannot show any phone screen.
srv="scrcpy-server-v5.0.1"
if [ ! -f ".dev/cache/$srv" ] || [ ! -f ".dev/cache/scrcpy-source-v5.0.1.zip" ]; then
	go run ./tools/fetchdeps
fi
mkdir -p resources/windows
cp ".dev/cache/$srv" "resources/windows/$srv"

# Build shared UID 2000 DeX / icon helper JAR if javac/d8 are present (or keep existing build artifact).
if command -v javac >/dev/null 2>&1 && [ -n "${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}" ]; then
	go run ./tools/builddex
fi
test -f build/androfuse-dex-helper.jar || { echo "missing build/androfuse-dex-helper.jar (go run ./tools/builddex)" >&2; exit 1; }
test -f build/androfuse-app-server.jar && test -f resources/licenses/scrcpy-LICENSE.txt || { echo "rebuild the app server and notices with go run ./tools/builddex" >&2; exit 1; }

for t in "${targets[@]}"; do
	goos=${t%/*}
	goarch=${t#*/}
	if [ "$goos" != "windows" ]; then
		echo "skipping non-Windows desktop target $t" >&2
		continue
	fi
	bin="resources/$goos-$goarch/bin"
	mkdir -p "$bin"

	if [ -z "${CORE_PREBUILT:-}" ]; then
		rt=$(rust_target "$t")
		rustup target add "$rt" >/dev/null
		cargo build --release --manifest-path core/Cargo.toml --target "$rt"
		cp "core/target/$rt/release/androfuse_core.dll" "$bin/androfuse_core.dll"
	fi
	test -f "$bin/androfuse_core.dll" || { echo "missing $bin/androfuse_core.dll" >&2; exit 1; }

	CGO_ENABLED=0 GOOS=windows GOARCH="$goarch" go build -trimpath -ldflags="-s -w" -o "$bin/androfuse-svc.exe" ./cmd/androfuse-svc
	cp build/androfuse-dex-helper.jar "$bin/androfuse-dex-helper.jar"
	cp build/androfuse-app-server.jar "$bin/androfuse-app-server.jar"

	# Enforce native PE machine verification (`INV-10`).
	go run ./tools/checkpe -dir "$bin" -arch "$goarch"

	# Sign helper bundles (bundle.json + bundle.sig) matching Kyokai's Ed25519 format.
	if [ -n "${ANDROFUSE_SIGNING_KEY:-}" ]; then
		go run ./tools/sign bundle -dir "$bin" -version "$version"
	fi
done

go tool mygo build -platform "$(IFS=,; echo "${targets[*]}")"
