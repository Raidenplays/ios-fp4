#!/usr/bin/env python3
"""Run an FP4 shim boot image in the Unicorn CPU emulator and save its screens.

This is a desk check, not a phone: it hands the shim what the FP4's bootloader
is expected to hand it (a device tree in x0, RAM banks, a vendor ramdisk with
our ramdisk behind it, a framebuffer at 0xa0000000), fakes PSCI and the
counter, and writes a PNG each time the shim settles on a screen. It catches
logic and layout mistakes before a round trip to the phone. It cannot tell
whether the real hardware behaves as assumed; that is what the probe is for.

    pip install unicorn fdt pillow
    tools/fp4-emu-test.py shim/out/fp4-probe.img out-dir [--gic] [--check-mmu] [--payload-test]

--gic        pretend the GICv3 system-register interface exists (no interrupts
             are delivered, so the timer test reports irqs=0)
--check-mmu  Unicorn's CPU has no 16K page support, so by default the fake
             core says so and the shim skips its MMU test. With this flag the
             core claims 16K: the shim builds its page tables, the emulator
             stops when the MMU is switched on, and the tables are checked
             here instead (image cacheable, framebuffer write-combining,
             everything else Device memory).

--payload-test  put a small stand-in "kernel" payload behind the vendor
             ramdisk (at an odd offset) and check that the loader finds it,
             aligns it, copies it to its physical address intact, fills in
             boot_args, and jumps to it. Needs clang, ld.lld and llvm-objcopy.

Unicorn does not deliver exceptions to the guest, so the shim's exception
vectors and panic screen are not exercised.
"""
import argparse
import os
import struct
import subprocess
import sys

import fdt
from PIL import Image
from unicorn import Uc, UcError, UC_ARCH_ARM64, UC_MODE_ARM, UC_HOOK_INTR, UC_HOOK_INSN, UC_HOOK_MEM_WRITE
from unicorn import UC_HOOK_MEM_UNMAPPED
from unicorn import arm64_const as A

FB, FB_W, FB_H = 0xA0000000, 1080, 2340
FB_REGION = 0x02300000
KERNEL_ADDR = 0x80080000
FDT_ADDR = 0x83000000
RD_ADDR = 0x84000000
VENDOR_RD_SIZE = 13_631_491  # deliberately odd: our blob lands unaligned
IMEM_RESTART = 0x146AA65C
SMC0 = 0xD4000003

# What the fake cores report: 6 x Cortex-A55, 2 x Cortex-A77 (values illustrative)
MIDR = [0x412FD050] * 6 + [0x411FD0D0] * 2
PFR0 = 0x0000000001112222
MMFR0_16K = 0x0000000000101122   # TGran16 = 1
MMFR0_NO16K = 0x0000000000001122


def sysreg(op0, op1, crn, crm, op2):
    return (op0, op1, crn, crm, op2)


CNTVCT = sysreg(3, 3, 14, 0, 2)
CNTFRQ = sysreg(3, 3, 14, 0, 0)
MIDR_EL1 = sysreg(3, 0, 0, 0, 0)
MPIDR_EL1 = sysreg(3, 0, 0, 0, 5)
ID_PFR0 = sysreg(3, 0, 0, 4, 0)
ID_MMFR0 = sysreg(3, 0, 0, 7, 0)
ICC_SRE = sysreg(3, 0, 12, 12, 5)


def unpack_v3(img):
    assert img[:8] == b"ANDROID!" and struct.unpack_from("<I", img, 40)[0] == 3, "not a v3 boot image"
    ks, rs = struct.unpack_from("<II", img, 8)
    koff = 4096
    roff = koff + (ks + 4095) // 4096 * 4096
    return img[koff:koff + ks], img[roff:roff + rs]


def make_fdt(rd_start, rd_end):
    root = fdt.Node("/")
    root.append(fdt.PropWords("#address-cells", 2))
    root.append(fdt.PropWords("#size-cells", 2))
    mem = fdt.Node("memory")
    mem.append(fdt.PropStrings("device_type", "memory"))
    # three banks, the way Qualcomm bootloaders usually split 6 GB
    mem.append(fdt.PropWords("reg", 0x0, 0x80000000, 0x0, 0x3BB00000,
                             0x0, 0xC0000000, 0x0, 0xC0000000,
                             0x1, 0x80000000, 0x0, 0x80000000))
    chosen = fdt.Node("chosen")
    chosen.append(fdt.PropStrings("bootargs", "console=null androidboot.hardware=qcom " + "x" * 400))
    chosen.append(fdt.PropWords("linux,initrd-start", rd_start >> 32, rd_start & 0xFFFFFFFF))
    chosen.append(fdt.PropWords("linux,initrd-end", rd_end >> 32, rd_end & 0xFFFFFFFF))
    root.append(mem)
    root.append(chosen)
    tree = fdt.FDT()
    tree.root = root
    return tree.to_dtb(version=17)


TEST_PHYS, TEST_MEM = 0x86000000, 0x01000000
TEST_VIRT = 0xFFFFFFF007000000
GREEN, RED = 0xFF00FF00, 0xFFFF0000


def mix(words):
    acc = 0
    for w in words:
        acc = (acc + w) & (2**64 - 1)
        acc ^= (acc << 7) & (2**64 - 1)
    return acc


def test_payload(tmpdir):
    """A SWEETXNU payload (tools/mkpayload.py layout) whose "kernel" checksums its
    own data, checks boot_args, paints a green or red square and resets."""
    words = [(i * 0x9E3779B97F4A7C15 + 0x1234567) & (2**64 - 1) for i in range(4096)]
    src = f"""
        .text
        .globl _start
    _start:
        mov x20, x0                  // boot_args (physical)
        ldr x1, [x20, #40]           // Video.v_baseAddr
        adr x2, pattern
        mov x3, #{len(words)}
        mov x4, #0
    1:  ldr x5, [x2], #8
        add x4, x4, x5
        eor x4, x4, x4, lsl #7
        subs x3, x3, #1
        b.ne 1b
        ldr x6, expected
        cmp x4, x6
        b.ne bad
        ldr x5, [x20, #16]           // physBase
        ldr x6, want_phys
        cmp x5, x6
        b.ne bad
        ldr x5, [x20, #8]            // virtBase
        ldr x6, want_virt
        cmp x5, x6
        b.ne bad
        ldr x5, bss                  // must have been zeroed by the loader
        cbnz x5, bad
        ldr w7, green
        b paint
    bad:
        ldr w7, red
    paint:
        mov x3, #64
    2:  str w7, [x1], #4
        subs x3, x3, #1
        b.ne 2b
        ldr x0, reset_fn
        smc #0
    3:  b 3b
        .balign 8
    expected:  .quad {mix(words):#x}
    want_phys: .quad {TEST_PHYS:#x}
    want_virt: .quad {TEST_VIRT:#x}
    reset_fn:  .quad 0x84000009
    green:     .long {GREEN:#x}
    red:       .long {RED:#x}
    pattern:
    """ + "\n".join(f"        .quad {w:#x}" for w in words) + """
        .bss
        .balign 8
    bss: .skip 4096
    """
    asm, obj, elf, raw = (os.path.join(tmpdir, n) for n in ("k.S", "k.o", "k.elf", "k.bin"))
    with open(asm, "w") as f:
        f.write(src)
    subprocess.run(["clang", "--target=aarch64-none-elf", "-c", asm, "-o", obj], check=True)
    subprocess.run(["ld.lld", "-static", "-Ttext=0", "-N", "-e", "_start", obj, "-o", elf], check=True)
    subprocess.run(["llvm-objcopy", "-O", "binary", "-j", ".text", elf, raw], check=True)
    with open(raw, "rb") as f:
        code = f.read()
    seg_va = TEST_VIRT + 0x4000
    vmsize = (len(code) + 4096 + 0x3FFF) & ~0x3FFF          # code + bss, 16K pages
    kernel_end = seg_va + vmsize
    adt = b"FAKEADT!" * 4
    out = bytearray(0x2A8 + 32)
    seg_off = len(out)
    out += code
    out += bytes(-len(out) & 0xF)
    adt_off = len(out)
    out += adt
    out += bytes(-len(out) & 0xF)
    struct.pack_into("<8sII", out, 0, b"SWEETXNU", 1, 1)
    struct.pack_into("<7Q", out, 0x10, TEST_VIRT, seg_va, adt_off, len(adt), kernel_end, TEST_PHYS, TEST_MEM)
    out[0x48:0x48 + 9] = b"emu-test\0"
    struct.pack_into("<4Q", out, 0x2A8, seg_va, vmsize, seg_off, len(code))
    return bytes(out), dict(code=code, adt=adt, seg_pa=seg_va - TEST_VIRT + TEST_PHYS,
                            adt_pa=kernel_end - TEST_VIRT + TEST_PHYS)


def symbols(elf):
    out = subprocess.run(["llvm-nm", elf], capture_output=True, text=True, check=True).stdout
    return {name: int(addr, 16) for addr, _, name in (l.split() for l in out.splitlines() if len(l.split()) == 3)}


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("image")
    ap.add_argument("outdir")
    ap.add_argument("--elf", default=None, help="shim.elf for the 'stage' symbol (default: next to the image)")
    ap.add_argument("--gic", action="store_true")
    ap.add_argument("--check-mmu", action="store_true")
    ap.add_argument("--payload-test", action="store_true")
    args = ap.parse_args()
    os.makedirs(args.outdir, exist_ok=True)

    with open(args.image, "rb") as f:
        kernel, ramdisk = unpack_v3(f.read())
    elf = args.elf or os.path.join(os.path.dirname(args.image), "shim.elf")
    stage_addr = KERNEL_ADDR + symbols(elf)["stage"]

    vendor_rd = b"\x1f\x8b\x08\x00" + bytes(VENDOR_RD_SIZE - 4)
    payload_info = None
    if args.payload_test:
        sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
        import mkblob
        payload, payload_info = test_payload(args.outdir)
        ramdisk = mkblob.wrap(payload)
    initrd = vendor_rd + ramdisk
    dtb = make_fdt(RD_ADDR, RD_ADDR + len(initrd))

    uc = Uc(UC_ARCH_ARM64, UC_MODE_ARM)
    uc.ctl_set_cpu_model(A.UC_CPU_ARM64_MAX)
    uc.mem_map(0x80000000, 0x08000000)          # low RAM: kernel, fdt, initrd
    uc.mem_map(FB, FB_REGION)                   # splash framebuffer
    uc.mem_map(0x17A00000, 0x00200000)          # GIC distributor + redistributors
    uc.mem_map(0x146AA000, 0x1000)              # IMEM (restart reason)
    uc.mem_map(0x0C264000, 0x1000)              # PS_HOLD
    uc.mem_write(KERNEL_ADDR, kernel)
    uc.mem_write(FDT_ADDR, dtb)
    uc.mem_write(RD_ADDR, initrd)
    # "Last" bit in the 8th redistributor's GICR_TYPER, affinity = core << 8
    for i in range(8):
        typer = (i << 8) << 32 | (0x10 if i == 7 else 0)
        uc.mem_write(0x17A60000 + i * 0x20000 + 8, struct.pack("<Q", typer))

    state = {"cpu": 0, "ticks": 0, "saved": None, "shots": 0, "done": False, "smc": 0, "log": []}

    def cstr(addr):
        if not addr:
            return ""
        s = bytes(uc.mem_read(addr, 64))
        return s.split(b"\0")[0].decode("ascii", "replace")

    def shot(name):
        raw = bytes(uc.mem_read(FB, FB_W * FB_H * 4))
        img = Image.frombuffer("RGBA", (FB_W, FB_H), raw, "raw", "BGRA", 0, 1).convert("RGB")
        path = os.path.join(args.outdir, f"{state['shots']}-{name.replace(' ', '_')}.png")
        img.save(path)
        state["shots"] += 1
        print("screen saved:", path)

    def hook_mrs(uc, reg, cp, _):
        key = (cp.op0, cp.op1, cp.crn, cp.crm, cp.op2)
        val = None
        if key == CNTVCT:
            state["ticks"] += 19200  # 1 ms per read
            val = state["ticks"]
        elif key == CNTFRQ:
            val = 19200000
        elif key == MIDR_EL1:
            val = MIDR[state["cpu"]]
        elif key == MPIDR_EL1:
            val = 0x80000000 | state["cpu"] << 8
        elif key == ID_PFR0:
            val = PFR0
        elif key == ID_MMFR0:
            val = MMFR0_16K if args.check_mmu else MMFR0_NO16K
        elif key == ICC_SRE:
            val = 1 if args.gic else 0
        elif is_icc(cp):
            val = 0x3FF if (cp.crm, cp.op2) in ((12, 0), (12, 2)) else 0  # IAR1/HPPIR1: spurious
        if val is None:
            return 0
        uc.reg_write(reg, val)
        if is_icc(cp):
            skip_unknown(uc)
        return 1

    def is_icc(cp):
        # GICv3 CPU interface: ICC_*_EL1 (S3_0_C12_C{8,11,12}_x) and ICC_PMR_EL1 (S3_0_C4_C6_0)
        return cp.op0 == 3 and cp.op1 == 0 and (cp.crn == 12 and cp.crm in (8, 11, 12)
                                                or (cp.crn, cp.crm, cp.op2) == (4, 6, 0))

    def skip_unknown(uc):
        # Unicorn has no GIC CPU interface. For a register it does not know,
        # "skip" alone re-runs the same instruction, so step over it by hand.
        uc.reg_write(A.UC_ARM64_REG_PC, uc.reg_read(A.UC_ARM64_REG_PC) + 4)

    def hook_msr(uc, reg, cp, _):
        # no GIC CPU interface or timers here: swallow writes to them
        if is_icc(cp):
            skip_unknown(uc)
            return 1
        if cp.op0 == 3 and cp.crn == 14:
            return 1
        return 0

    def psci(fn, x1, x2, x3):
        if fn == 0x84000000:
            return 0x00010001          # PSCI 1.1
        if fn == 0x80000000:
            return 0x00010002          # SMCCC 1.2
        return 0xFFFFFFFFFFFFFFFF      # NOT_SUPPORTED

    def hook_intr(uc, intno, _):
        pc = uc.reg_read(A.UC_ARM64_REG_PC)
        insn = struct.unpack("<I", bytes(uc.mem_read(pc, 4)))[0]
        if insn != SMC0:
            insn_prev = struct.unpack("<I", bytes(uc.mem_read(pc - 4, 4)))[0]
            if insn_prev != SMC0:
                state["log"].append(f"exception {intno} at {pc:#x} (stage {cstr(struct.unpack('<Q', bytes(uc.mem_read(stage_addr, 8)))[0])})")
                uc.emu_stop()
                return
            pc -= 4
        state["smc"] += 1
        fn, x1, x2, x3 = (uc.reg_read(r) for r in (A.UC_ARM64_REG_X0, A.UC_ARM64_REG_X1, A.UC_ARM64_REG_X2, A.UC_ARM64_REG_X3))
        if fn == 0xC4000003:  # CPU_ON(target mpidr, entry, context): run that core until it powers off
            state["saved"] = (uc.context_save(), pc + 4)
            state["cpu"] = (x1 >> 8) & 0xFF
            uc.reg_write(A.UC_ARM64_REG_X0, x3)
            uc.reg_write(A.UC_ARM64_REG_PC, x2)
            return
        if fn == 0x84000002 and state["saved"]:  # CPU_OFF on a secondary: back to the boot core
            ctx, ret_pc = state["saved"]
            uc.context_restore(ctx)
            state["saved"], state["cpu"] = None, 0
            uc.reg_write(A.UC_ARM64_REG_X0, 0)
            uc.reg_write(A.UC_ARM64_REG_PC, ret_pc)
            return
        if fn == 0x84000009:  # SYSTEM_RESET
            state["done"] = True
            uc.emu_stop()
            return
        uc.reg_write(A.UC_ARM64_REG_X0, psci(fn, x1, x2, x3))
        uc.reg_write(A.UC_ARM64_REG_PC, pc + 4)

    def hook_stage(uc, access, addr, size, value, _):
        name = cstr(value)
        print(f"stage -> {name:14s} t={state['ticks'] / 19200000:7.1f}s", flush=True)
        # the previous screen is complete when the shim moves on from it
        if name in ("facts", "hold 1", "hold 2", "done"):
            shot({"facts": "bands", "hold 1": "facts", "hold 2": "cores", "done": "mmu-gic-partial"}[name])

    def hook_restart(uc, access, addr, size, value, _):
        state["log"].append(f"restart reason <- {value:#x} at t={state['ticks'] / 19200000:.1f}s (delays only: drawing takes no emulated time)")
        shot("final")

    def hook_unmapped(uc, access, addr, size, value, _):
        pc = uc.reg_read(A.UC_ARM64_REG_PC)
        state["log"].append(f"unmapped access {addr:#x} size {size} at pc {pc:#x}")
        return False

    uc.hook_add(UC_HOOK_INSN, hook_mrs, None, 1, 0, A.UC_ARM64_INS_MRS)
    uc.hook_add(UC_HOOK_INSN, hook_msr, None, 1, 0, A.UC_ARM64_INS_MSR)
    uc.hook_add(UC_HOOK_INTR, hook_intr)
    uc.hook_add(UC_HOOK_MEM_WRITE, hook_stage, None, stage_addr, stage_addr + 7)
    uc.hook_add(UC_HOOK_MEM_WRITE, hook_restart, None, IMEM_RESTART, IMEM_RESTART + 3)
    uc.hook_add(UC_HOOK_MEM_UNMAPPED, hook_unmapped)

    # ABL's hand-off: EL1h, interrupts masked, MMU off, x0 = device tree
    uc.reg_write(A.UC_ARM64_REG_X0, FDT_ADDR)
    uc.reg_write(A.UC_ARM64_REG_PSTATE, 0x3C5)
    pc = KERNEL_ADDR
    try:
        while not state["done"]:
            uc.emu_start(pc, 0, count=0)
            new_pc = uc.reg_read(A.UC_ARM64_REG_PC)
            if state["done"] or new_pc == pc and not state["saved"]:
                break
            pc = new_pc
            if state["log"] and state["log"][-1].startswith(("exception", "unmapped")):
                break
    except UcError as e:
        state["log"].append(f"emulator stopped: {e} at pc {uc.reg_read(A.UC_ARM64_REG_PC):#x}")
        shot("crash")
    for line in state["log"]:
        print(line)
    print(f"smc calls: {state['smc']}, screens: {state['shots']}, clean reset: {state['done']}")
    if args.check_mmu:
        sys.exit(0 if check_tables(uc, len(kernel)) else 1)
    if payload_info:
        shot("payload")
        px = struct.unpack("<I", bytes(uc.mem_read(FB, 4)))[0]
        checks = [
            ("the stand-in kernel ran and reset the phone", state["done"]),
            ("kernel segment copied intact to its physical address",
             bytes(uc.mem_read(payload_info["seg_pa"], len(payload_info["code"]))) == payload_info["code"]),
            ("device tree copied behind the kernel",
             bytes(uc.mem_read(payload_info["adt_pa"], len(payload_info["adt"]))) == payload_info["adt"]),
            ("checksum, boot_args and zeroed bss verified by the kernel itself (green square)", px == GREEN),
        ]
        for what, ok in checks:
            print(("ok   " if ok else "FAIL ") + what)
        sys.exit(0 if all(ok for _, ok in checks) else 1)
    sys.exit(0 if state["done"] else 1)


def check_tables(uc, image_size):
    """Walk the 16K-granule tables the shim left in TTBR0 (T0SZ=28: L2 blocks of 32 MB, L3 pages)."""
    rq = lambda a: struct.unpack("<Q", bytes(uc.mem_read(a, 8)))[0]
    ttbr = uc.reg_read(A.UC_ARM64_REG_TTBR0_EL1)
    ok = True

    def expect(what, cond):
        nonlocal ok
        ok &= bool(cond)
        print(("ok   " if cond else "FAIL ") + what)

    attr = lambda d: (d >> 2) & 7          # MAIR index: 0 Device, 1 Normal WB, 2 Normal NC
    out = lambda d: d & 0x0000FFFFFFFFC000
    expect(f"TTBR0 {ttbr:#x} is 16K aligned and inside the image",
           ttbr % 0x4000 == 0 and KERNEL_ADDR <= ttbr < KERNEL_ADDR + image_size)
    blocks = [rq(ttbr + 8 * i) for i in range(2048)]
    img_blk, fb_blk = KERNEL_ADDR >> 25, FB >> 25
    expect("framebuffer block: identity, Normal non-cacheable, never executable",
           blocks[fb_blk] & 3 == 1 and out(blocks[fb_blk]) == FB & ~0x1FFFFFF and attr(blocks[fb_blk]) == 2
           and blocks[fb_blk] >> 53 & 3 == 3)
    others = [i for i in range(256) if i not in (img_blk, fb_blk)]
    expect("every other block in the first 8 GB: identity, Device memory, never executable",
           all(blocks[i] & 3 == 1 and out(blocks[i]) == i << 25 and attr(blocks[i]) == 0
               and blocks[i] >> 53 & 3 == 3 for i in others))
    expect("nothing mapped above 8 GB", not any(blocks[256:]))
    expect("image block points at an L3 table", blocks[img_blk] & 3 == 3)
    l3 = out(blocks[img_blk])
    pages = [rq(l3 + 8 * i) for i in range(2048)]
    lo, hi = KERNEL_ADDR & ~0x3FFF, (KERNEL_ADDR + image_size + 0x3FFF) & ~0x3FFF
    mine = [i for i in range(2048) if lo <= (img_blk << 25) + (i << 14) < hi]
    expect(f"{len(mine)} image pages: identity, Normal write-back, executable at EL1",
           all(pages[i] & 3 == 3 and out(pages[i]) == (img_blk << 25) + (i << 14) and attr(pages[i]) == 1
               and pages[i] >> 53 & 1 == 0 for i in mine))
    expect("rest of the image's block stays Device memory",
           all(pages[i] & 3 == 3 and attr(pages[i]) == 0 for i in range(2048) if i not in mine))
    return ok


if __name__ == "__main__":
    main()
