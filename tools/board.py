"""Board constants for the tools: Fairphone 4 (FP4), Qualcomm SM7225 "lagoon".

The same numbers live in shim/board.h (shim) and, for the kernel's early
console, in xnu/patches/0900-fp4-early-framebuffer.patch. Sources for each
value: docs/FP4_HARDWARE.md.
"""

# Splash framebuffer the bootloader leaves scanned out (cont_splash_region), a8r8g8b8.
FB_BASE, FB_SIZE = 0xa0000000, 0x2300000
FB_W, FB_H = 1080, 2340
FB_STRIDE = FB_W * 4

# Kernel-managed RAM. XNU maps everything from its own image up to
# base + size with cacheable blocks, so the window must not contain a region
# that TrustZone or the hypervisor protects.
#
# Low window, used for QEMU and as a fallback on the phone: the gap between the
# splash/dfps regions (end 0xa2400000, rounded up to a 32 MB block) and the
# TrustZone "removed_region" at 0xc0000000. The Redmi's window (0xb0000000 +
# 0x4d000000) would run straight through that region on the FP4.
LOW_PHYS_BASE, LOW_MEM_SIZE = 0xa4000000, 0x1c000000

# High window, the default on the phone: the DDR bank above 4 GiB, where the
# device tree has no fixed carve-outs. 3 GiB fits both the 6 GB and the 8 GB
# FP4 and stays clear of whatever the firmware keeps at the very top of RAM.
# The probe's MEM lines give the real size of this bank.
HIGH_PHYS_BASE, HIGH_MEM_SIZE = 0x100000000, 0xc0000000
