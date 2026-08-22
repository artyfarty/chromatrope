#!/usr/bin/env bash
# Build the television client.
#
# The sources live in this repository on the Linux filesystem, but the Android toolchain here is the
# Windows one — there is no JDK on the Linux side, and duplicating a gigabyte of Gradle caches to
# add one is not worth it. So the module is mirrored to an NTFS workspace that both sides can see,
# and Gradle runs as a Windows process against it.
#
#   ./scripts/build.sh [task]     # default: assembleDebug

set -euo pipefail

MODULE=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
WORKSPACE="${ASCR_TV_WORKSPACE:-/mnt/c/Users/artyfarty/StudioProjects/chromatrope-tv}"
TASK="${1:-assembleDebug}"

mkdir -p "$WORKSPACE"
# --delete keeps the workspace a mirror rather than an accumulation of past experiments, but the
# build output and Gradle's own state are the workspace's to keep.
rsync -a --delete \
	--exclude 'build/' --exclude '.gradle/' --exclude 'local.properties' \
	"$MODULE"/ "$WORKSPACE"/

# Point Gradle at the SDK without committing a machine-specific path to the repository.
SDK_WIN="${ASCR_ANDROID_SDK:-C:\\Users\\artyfarty\\AppData\\Local\\Android\\Sdk}"
printf 'sdk.dir=%s\n' "${SDK_WIN//\\/\\\\}" > "$WORKSPACE/local.properties"

echo "→ building $TASK in $WORKSPACE"
/mnt/c/Windows/System32/cmd.exe /c "cd /d $(wslpath -w "$WORKSPACE") && gradlew.bat $TASK" 2>&1 |
	sed 's/\r$//'

APK=$(find "$WORKSPACE/app/build/outputs/apk" -name '*.apk' -newermt '-5 minutes' | head -1)
[ -n "$APK" ] && echo "→ $APK"
