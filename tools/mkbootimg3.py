#!/usr/bin/env python3
"""Pack an Android boot image, header version 3 (what the Fairphone 4 boots).

A v3 image holds only a kernel and a ramdisk. The device tree, load addresses
and the vendor ramdisk come from the phone's own vendor_boot partition, so
nothing device-specific has to be copied into the image.

    mkbootimg3.py --kernel Image --ramdisk blob.bin -o shim-boot.img

Layout (4096-byte pages): header | kernel | ramdisk.
Header: magic "ANDROID!", u32 kernel_size, u32 ramdisk_size, u32 os_version,
u32 header_size (1580), u32 reserved[4], u32 header_version (3), cmdline[1536].
"""
import argparse
import struct

PAGE = 4096
HEADER_SIZE = 1580
CMDLINE_SIZE = 1536


def pad(b: bytes) -> bytes:
    return b + bytes(-len(b) % PAGE)


def os_version(version: str, patch: str) -> int:
    """A.B.C and YYYY-MM packed as Android does; '' for both means 0 (unspecified)."""
    if not version and not patch:
        return 0
    a, b, c = (int(x) for x in (version.split(".") + ["0", "0"])[:3])
    y, m = (int(x) for x in patch.split("-")[:2])
    return (a << 14 | b << 7 | c) << 11 | (y - 2000) << 4 | m


def pack(kernel: bytes, ramdisk: bytes, cmdline: bytes = b"", osv: int = 0) -> bytes:
    if len(cmdline) >= CMDLINE_SIZE:
        raise ValueError("cmdline too long")
    hdr = struct.pack(
        "<8sIIII4II",
        b"ANDROID!", len(kernel), len(ramdisk), osv, HEADER_SIZE, 0, 0, 0, 0, 3,
    ) + cmdline.ljust(CMDLINE_SIZE, b"\0")
    assert len(hdr) == HEADER_SIZE
    return pad(hdr) + pad(kernel) + pad(ramdisk)


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--kernel", required=True)
    ap.add_argument("--ramdisk", required=True)
    ap.add_argument("--cmdline", default="")
    ap.add_argument("--os-version", default="", help="e.g. 15.0.0 (with --os-patch-level)")
    ap.add_argument("--os-patch-level", default="", help="e.g. 2026-11")
    ap.add_argument("-o", "--output", required=True)
    args = ap.parse_args()
    with open(args.kernel, "rb") as f:
        kernel = f.read()
    with open(args.ramdisk, "rb") as f:
        ramdisk = f.read()
    if kernel[0x38:0x3C] != b"ARM\x64":
        raise SystemExit("kernel has no arm64 Image header: the bootloader would reject it")
    img = pack(kernel, ramdisk, args.cmdline.encode(), os_version(args.os_version, args.os_patch_level))
    with open(args.output, "wb") as f:
        f.write(img)
    print(f"{args.output}: v3, kernel {len(kernel)}, ramdisk {len(ramdisk)}, total {len(img)} bytes")


if __name__ == "__main__":
    main()
