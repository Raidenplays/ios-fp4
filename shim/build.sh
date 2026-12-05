#!/bin/bash
# Build the FP4 shim and wrap it in an Android boot image (header v3).
#
#   shim/build.sh                 probe image   -> out/fp4-probe.img
#   shim/build.sh PAYLOAD [PAD]   xnu boot image -> out/shim-boot.img
#
# PAYLOAD comes from tools/mkpayload.py; PAD is the number of bytes that
# makes it 8-byte aligned behind the vendor ramdisk (see tools/mkblob.py).
#
# Toolchain: aarch64-linux-gnu-gcc if installed (sudo apt install
# gcc-aarch64-linux-gnu), otherwise clang + lld (sudo apt install clang lld llvm).
set -euo pipefail
cd "$(dirname "$0")"

SRCS="start.S shim.c console.c mmu.c fdt.c initrd.c loader.c ufs.c libc.c"
CFLAGS="-O2 -ffreestanding -nostdlib -fno-pic -mgeneral-regs-only -mstrict-align -fno-stack-protector -Wall -Wextra"

if [ -z "${USE_CLANG:-}" ] && command -v aarch64-linux-gnu-gcc >/dev/null; then
	CC="aarch64-linux-gnu-gcc"
	LINK="aarch64-linux-gnu-gcc $CFLAGS -static -T shim.ld -Wl,--build-id=none -Wl,--no-warn-rwx-segments -Wl,-N"
	OBJCOPY=aarch64-linux-gnu-objcopy; NM=aarch64-linux-gnu-nm; READELF=aarch64-linux-gnu-readelf
else
	# -fno-jump-tables: clang would otherwise turn a switch over strings into a
	# table of absolute pointers, which breaks at an arbitrary load address.
	CC="clang --target=aarch64-none-elf -fno-builtin -fno-jump-tables"
	LINK="ld.lld -static -T shim.ld --build-id=none -N"
	OBJCOPY=llvm-objcopy; NM=llvm-nm; READELF=llvm-readelf
fi

mkdir -p out
objs=""
for f in $SRCS; do
	$CC $CFLAGS -c "$f" -o "out/${f%.*}.o"
	objs="$objs out/${f%.*}.o"
done
# The image runs wherever ABL puts it with no relocation pass: only the
# header's image_size (start.o, linked at 0) may be an absolute address.
abs=$($READELF -r ${objs/out\/start.o/} | grep -c ABS64 || true)
[ "$abs" = 0 ] || { echo "error: $abs absolute relocations in C objects" >&2; exit 1; }
$LINK $objs -o out/shim.elf
$OBJCOPY -O binary out/shim.elf out/Image
# ABL copies the file; pad to image_size so .bss/stacks exist as zeroed bytes.
size=$((16#$($NM out/shim.elf | awk '$3=="_end"{print $1}')))
truncate -s "$size" out/Image

if [ -n "${1:-}" ]; then
	python3 ../tools/mkblob.py "$1" out/ramdisk.bin --pad "${2:-0}"
	img=out/shim-boot.img
else
	python3 ../tools/mkblob.py --probe out/ramdisk.bin
	img=out/fp4-probe.img
fi
python3 ../tools/mkbootimg3.py --kernel out/Image --ramdisk out/ramdisk.bin -o "$img"

# Host render of the console layout (optional).
if command -v gcc >/dev/null; then
	gcc -O1 -Wall -o out/host_test console.c host_test.c && ./out/host_test
fi
ls -l out/Image "$img"
