#!/usr/bin/env python3
"""Wrap a file as the ramdisk of an FP4 boot image.

The FP4 boots Android boot image header v3: the bootloader puts the ramdisk of
our image directly behind the vendor ramdisk from the phone's vendor_boot
partition. The shim finds our data through a 16-byte trailer at the very end:

    "FP4TAIL1"  u64 little-endian size of the data in front of the trailer

Usage:
    mkblob.py --probe OUT            marker blob for the probe image
    mkblob.py PAYLOAD OUT [--pad N]  an xnu payload from mkpayload.py

--pad N puts N zero bytes in front (not counted in the trailer). The shim
needs the payload 8-byte aligned in memory, so N = (8 - VENDRD mod8) % 8,
with "mod8" as printed on the probe's first screen.
"""
import argparse
import struct

TAIL_MAGIC = b"FP4TAIL1"
PROBE_MAGIC = b"FP4PROBE"


def wrap(data: bytes, pad: int = 0) -> bytes:
    return bytes(pad) + data + TAIL_MAGIC + struct.pack("<Q", len(data))


def probe_blob() -> bytes:
    # Marker plus a counting pattern, so a wrong offset is obvious in a dump.
    return PROBE_MAGIC + bytes(i & 0xFF for i in range(4096 - len(PROBE_MAGIC)))


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--probe", action="store_true", help="write the probe marker blob")
    ap.add_argument("--pad", type=int, default=0, help="zero bytes in front of the data")
    ap.add_argument("files", nargs="+", help="[PAYLOAD] OUT")
    args = ap.parse_args()
    if not 0 <= args.pad < 4096:
        ap.error("--pad must be 0..4095")
    if args.probe:
        if len(args.files) != 1:
            ap.error("--probe takes only OUT")
        data, out = probe_blob(), args.files[0]
    else:
        if len(args.files) != 2:
            ap.error("need PAYLOAD and OUT")
        with open(args.files[0], "rb") as f:
            data = f.read()
        out = args.files[1]
    blob = wrap(data, args.pad)
    with open(out, "wb") as f:
        f.write(blob)
    print(f"{out}: {len(data)} bytes of data, pad {args.pad}, {len(blob)} bytes total")


if __name__ == "__main__":
    main()
