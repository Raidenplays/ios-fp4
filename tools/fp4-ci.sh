#!/bin/bash
# Build the Fairphone 4 images from a kernel and test what can be tested
# without a phone. Used by .github/workflows/fp4.yml; also runs locally.
#
#   tools/fp4-ci.sh KERNEL_DIR OUT_DIR
#
# KERNEL_DIR holds kernel.development.sweet from the kernel build (it may be
# empty or missing: then only the probe is built and checked).
#
# OUT_DIR/images   fp4-probe.img, and with a kernel fp4-xnu-boot.img
# OUT_DIR/results  summary.txt plus the QEMU boot test (fb.png, fb.txt, ...):
#                  small text and pictures, safe to publish
#
# The phone image is built WITHOUT the /sweet-ufs device-tree node, so that
# kernel has no storage driver and cannot touch the phone's partitions.
set -uo pipefail
cd "$(dirname "$0")/.."

KDIR=${1:?kernel dir}
OUT=$(mkdir -p "${2:?out dir}" && cd "$2" && pwd)
IMG=$OUT/images RES=$OUT/results
mkdir -p "$IMG" "$RES"
SUM=$RES/summary.txt
: > "$SUM"
say() { echo "$*" | tee -a "$SUM"; }
fail=0

# Kernel command lines. cpus=1 until the probe has confirmed all eight cores.
CMDLINE_PHONE='debug=0xc serial=3 cpus=1 keepsyms=1 -enable_kprintf_spam -noprogress wdt=-1'
CMDLINE_QEMU=$CMDLINE_PHONE

say "fp4-ci $(date -u +%Y-%m-%dT%H:%M:%SZ) commit $(git rev-parse --short HEAD 2>/dev/null || echo '?')"

# ---- 1. shim + probe image -------------------------------------------------
if shim/build.sh > "$RES/shim-build.log" 2>&1; then
	cp shim/out/fp4-probe.img "$IMG/"
	say "probe: built, sha256 $(sha256sum "$IMG/fp4-probe.img" | cut -c1-16)"
else
	say "probe: BUILD FAILED (see shim-build.log)"; fail=1
fi

# ---- 2. emulator desk checks of the shim (optional: needs unicorn) ----------
if [ $fail = 0 ] && python3 -c 'import unicorn, fdt, PIL' 2>/dev/null; then
	for mode in "" --gic --check-mmu --payload-test; do
		name=emu${mode:+-${mode#--}}
		if python3 tools/fp4-emu-test.py shim/out/fp4-probe.img "$OUT/$name" $mode > "$RES/$name.log" 2>&1; then
			say "shim $name: ok"
		else
			say "shim $name: FAILED (see $name.log)"; fail=1
		fi
	done
else
	say "shim emulator checks: skipped (unicorn/fdt/pillow not installed)"
fi

# ---- 3. kernel images -------------------------------------------------------
KERNEL=$(find "$KDIR" -maxdepth 1 -type f -name 'kernel.*.sweet' 2>/dev/null | sort | head -1)
if [ -z "$KERNEL" ]; then
	say "kernel: none in $KDIR (kernel build failed or was skipped)"
	[ -f "$KDIR/SHA256SUMS" ] && cat "$KDIR/SHA256SUMS" >> "$SUM"
	exit $((fail ? 1 : 3))
fi
say "kernel: $(basename "$KERNEL"), $(stat -c %s "$KERNEL") bytes, sha256 $(sha256sum "$KERNEL" | cut -c1-16)"

W=$OUT/work; mkdir -p "$W"
# Phone: upper DDR bank, no storage node.
python3 tools/mkadt.py "$W/fp4-phone.adt" --highmem 2> "$RES/mkadt-phone.log" \
	&& python3 tools/mkpayload.py "$KERNEL" "$W/fp4-phone.adt" "$W/payload-phone.bin" --cmdline "$CMDLINE_PHONE" > "$RES/mkpayload-phone.txt" 2>&1 \
	&& shim/build.sh "$W/payload-phone.bin" >> "$RES/shim-build.log" 2>&1 \
	&& cp shim/out/shim-boot.img "$IMG/fp4-xnu-boot.img"
if [ -f "$IMG/fp4-xnu-boot.img" ]; then
	say "phone image: fp4-xnu-boot.img, $(stat -c %s "$IMG/fp4-xnu-boot.img") bytes, sha256 $(sha256sum "$IMG/fp4-xnu-boot.img" | cut -c1-16)"
	say "  cmdline: $CMDLINE_PHONE"
	if python3 tools/mkadt.py "$W/x.adt" --highmem --dump 2>/dev/null | grep -q sweet-ufs; then
		say "  ERROR: the phone device tree contains /sweet-ufs"; fail=1
	else
		say "  device tree has no /sweet-ufs node: this kernel cannot touch storage"
	fi
else
	say "phone image: BUILD FAILED (see mkpayload-phone.txt, shim-build.log)"; fail=1
fi

# ---- 4. QEMU boot test ------------------------------------------------------
if command -v qemu-system-aarch64 >/dev/null; then
	Q=$RES/qemu; mkdir -p "$Q"
	python3 tools/mkadt.py "$W/fp4-qemu.adt" --qemu 2> "$RES/mkadt-qemu.log" \
		&& python3 tools/mkpayload.py "$KERNEL" "$W/fp4-qemu.adt" "$W/payload-qemu.bin" --cmdline "$CMDLINE_QEMU" > "$RES/mkpayload-qemu.txt" 2>&1
	if [ -f "$W/payload-qemu.bin" ]; then
		# --kernel lets the tool read the screen back as text; fall back to a picture only.
		python3 tools/qemu-sweet.py "$W/payload-qemu.bin" "$W/qemu" --secs "${QEMU_SECS:-60}" --kernel "$KERNEL" > "$Q/run.log" 2>&1
		rc=$?
		if [ ! -f "$W/qemu/fb.png" ]; then
			python3 tools/qemu-sweet.py "$W/payload-qemu.bin" "$W/qemu" --secs "${QEMU_SECS:-60}" >> "$Q/run.log" 2>&1
			rc=$?
		fi
		for f in fb.png fb.txt result.json regs.txt serial.txt; do
			[ -f "$W/qemu/$f" ] && cp "$W/qemu/$f" "$Q/"
		done
		[ -f "$W/qemu/qemu.log" ] && tail -n 300 "$W/qemu/qemu.log" > "$Q/qemu.log.tail"
		say "qemu: exit $rc, result $(tr -d '\n ' < "$Q/result.json" 2>/dev/null || echo none)"
		if [ -f "$Q/fb.txt" ]; then
			say "qemu screen: $(grep -c . "$Q/fb.txt") lines of text; last lines:"
			grep . "$Q/fb.txt" | tail -n 12 | sed 's/^/    /' | tee -a "$SUM"
		fi
	else
		say "qemu: payload build failed (see mkpayload-qemu.txt)"; fail=1
	fi
else
	say "qemu: skipped (qemu-system-aarch64 not installed)"
fi

exit $fail
