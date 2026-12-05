"""Board constants for the tools: Fairphone 4 (FP4), Qualcomm SM7225 "lagoon".

The same numbers live in shim/board.h (shim) and, for the kernel's early
console, in xnu/patches/0900-fp4-early-framebuffer.patch. Sources for each
value: docs/FP4_HARDWARE.md.
"""

# Splash framebuffer the bootloader leaves scanned out (cont_splash_region), a8r8g8b8.
FB_BASE = 0xa0000000
FB_W, FB_H = 1080, 2340
FB_STRIDE = FB_W * 4
# What the kernel's framebuffer console maps: the visible frame only, rounded
# to 16K pages (0x9a4000). The reserved region is 0x2300000 (35 MB), but the
# kernel's early I/O page tables are sized from the frame itself
# (arm_vm_init.c: 2 MB + frame + 10 MB per 256 MB of RAM), and mapping all
# 35 MB ran off their end: "pmap_map_bd_with_options: no PTE" in QEMU, CI run 2.
FB_SIZE = (FB_STRIDE * FB_H + 0x3fff) & ~0x3fff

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
