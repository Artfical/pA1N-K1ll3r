#!/bin/sh
# Build a disk whose MBR comes from internal/disk, boot it in QEMU and expect the boot sector to run.
set -e
cd "$(dirname "$0")/.."
T=$(mktemp -d)
nasm -f bin test/vbr.asm -o "$T/vbr.bin"
PK_IMG="$T/disk.img" PK_VBR="$T/vbr.bin" go test ./internal/disk -run TestWriteBootImage -count=1 >/dev/null
timeout 20 qemu-system-x86_64 -drive file="$T/disk.img",format=raw -display none -serial file:"$T/serial" -no-reboot || true
grep -q VBR-REACHED "$T/serial" && echo "boot test: OK" || { echo "boot test: FAILED"; exit 1; }
rm -rf "$T"
