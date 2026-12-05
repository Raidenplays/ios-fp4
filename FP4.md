# iOS 16 on the Fairphone 4

A port of [ios-sweet](https://github.com/dipa-studio/ios-sweet) (Apple's open-source XNU kernel plus the real iOS 16 userland, on a Redmi Note 10 Pro) to the Fairphone 4. The FP4's Snapdragon 750G (SM7225, "lagoon") is a close relative of the Redmi's 732G: same interrupt controller, timer, storage controller and reset registers at the same addresses. The upstream README still describes the Redmi; this file tracks the FP4.

## Where it stands

| Stage | What it proves | State |
| --- | --- | --- |
| 1. Probe | Our own code runs on the phone and can draw; CPU features, RAM layout, all 8 cores, interrupts | image built, checked in an emulator, **waiting for its first run on a phone** |
| 2. Kernel console | XNU builds for the FP4 and prints its boot log on the screen | builds in CI and boots in QEMU as far as "waiting for a root device"; **not tried on a phone yet** |
| 3. Storage and root | UFS driver reads `userdata`; iOS root image; launchd starts | |
| 4. Display and GUI | SpringBoard draws at 1080x2340 | |
| 5. Input | Himax touchscreen over I2C; power and volume keys | |
| 6. All cores | The two Cortex-A77s as well as the six A55s | |

Stages 1 and 2 never write to the phone's storage. Stage 3 is the first one that does: it overwrites `userdata`, which erases Android's data.

## Stage 1: the probe

`fp4-probe.img` is a tiny program dressed up as an Android boot image. The bootloader loads it into RAM believing it is a Linux kernel; it paints the screen and reports what it finds. It shows four screens, then sends the phone back to fastboot by itself:

| Screen | Stays | What to look for |
| --- | --- | --- |
| Colour bands | 4 s | Red, green, blue, white from the top. Any other order means the pixel format is not what we assumed |
| 1/3 boot facts | 30 s | CPU ID registers, RAM banks, where the bootloader put our data |
| 2/3 cores | 30 s | One pair of lines per core. `ret=00000000` means the core started |
| 3/3 mmu, gic, timer | 70 s | `VTIMER irqs=` should be about `0000001E` (30 timer interrupts in 300 ms) |

A blue screen is the shim's own crash report: photograph it, it names the stage and the faulting address. It stays up for 40 seconds.

### Running it

The bootloader has to be unlocked ([Fairphone's instructions](https://support.fairphone.com/hc/en-us/articles/10492476238865)). Unlocking wipes the phone. Only the first unlock (`fastboot flashing unlock`) is needed here; nothing in this project touches the critical partitions.

The easy way is the runner, which needs no typing after it starts (Windows: `fp4run.exe`; see [runner/README.md](runner/README.md)):

```
fp4run.exe
```

It sends the phone to the bootloader, checks that it is an unlocked Fairphone 4, loads the probe, waits, and writes `fp4run-report.txt`. Because each outcome of the probe takes a different time, the runner can tell a clean run from a crash on screen 1, 2 or 3 without anyone watching.

By hand it is two commands:

```sh
fastboot oem device-info          # "Device unlocked: true"?
fastboot boot fp4-probe.img       # loads into RAM only; nothing is flashed
```

Film the screen or photograph each of the three text screens. Every number on them feeds the next stage:

- `MEM` banks decide where the kernel is loaded.
- `VENDRD size/mod8` decides how the kernel payload is packed (see `tools/mkblob.py`).
- `mmfr0` on each core says whether it supports the 16K pages iOS 16 needs. On the Redmi Note 12 the small cores did not.
- `pfr0` on each core says where 32-bit code can run, which matters for the later iOS 6 work.

If the phone sits on the fastboot screen, reboots, or shows nothing, note exactly what happened and at which point. Holding Power for 10 to 15 seconds forces a restart.

**Do not re-lock the bootloader casually.** On the FP4, locking with anything but a clean stock install, or when `fastboot flashing get_unlock_ability` does not return 1, has bricked phones.

### If `fastboot boot` rejects the image

The image uses boot header v3, the format of the FP4's own `boot.img`: the device tree comes from the phone's `vendor_boot` partition, so nothing device-specific is baked in. If the bootloader refuses it, the fallback is ios-sweet's layout: a v2 image carrying the stock device tree (`lagoon.dtb` from `vendor_boot`).

## Stage 2: the kernel

The kernel is built by GitHub Actions (`.github/workflows/fp4.yml`) on every push to `fp4` that touches `xnu/patches/`, `shim/` or `tools/`:

1. **kernel** (macOS runner, about 40 minutes, cached by patch series): upstream's recipe plus this fork's `09xx` patches. A numbered patch that fails to apply stops the build instead of being skipped. GitHub retired the macOS 14 runners (and with them Xcode 15) on 2026-11-02, so this builds on `macos-15` with Xcode 16.0; `0901` adds the `IORPC.kernelContent` member that Xcode 16's `iig` expects. Upstream's `xnu.yml` still names `macos-14` and no longer starts.
2. **image** (Linux, a few minutes): builds the shim, runs the emulator desk checks, packs `fp4-xnu-boot.img`, and boots the same kernel in QEMU twice for a minute each: once in the small low-memory window, once where the phone image puts it (above 4 GiB). A panic on screen, or not reaching the wait for a root device, fails the run.

Where the results go:

| What | Where |
| --- | --- |
| `fp4-xnu-boot.img`, `fp4-probe.img`, `fp4run.exe` | the run's **fp4-images** artifact (Actions tab) |
| Summary, compile errors, the QEMU screen as picture and text | branch `ci-results`, folder `latest/` |
| The kernel itself, full build log | artifacts only, never committed |

What is FP4-specific in the kernel so far is only the early debug console's framebuffer (address `0xa0000000`, 2340 lines). Interrupt controller, timer and core start-up come from the device tree that `tools/mkadt.py` generates, and those addresses match the Redmi. Board numbers for the tools are in `tools/board.py`.

Two choices differ from upstream on purpose:

- **Memory.** The kernel gets the DDR bank above 4 GiB (`0x100000000`, 3 GiB). The Redmi's low window (`0xb0000000` + 1.2 GiB) would run through the FP4's TrustZone region at `0xc0000000`.
- **Storage.** The device tree has no `/sweet-ufs` node unless `tools/mkadt.py --ufs` is passed, so this kernel has no storage driver and cannot read or write the phone's partitions. It will print its boot log and then wait for a root device that never comes; that is the expected end of stage 2.

Running it on the phone is the same as the probe: `fp4run.exe -image fp4-xnu-boot.img` (no timing verdict for this image; the screen is the result).

## Building

```sh
sudo apt install clang lld llvm python3      # or gcc-aarch64-linux-gnu
shim/build.sh                                # -> shim/out/fp4-probe.img
sudo apt install golang-go
runner/build.sh                              # -> runner/out/fp4run.exe and fp4run
```

Desk check without a phone (runs the image in the Unicorn CPU emulator and saves each screen as a PNG):

```sh
pip install unicorn fdt pillow
tools/fp4-emu-test.py shim/out/fp4-probe.img /tmp/screens
tools/fp4-emu-test.py shim/out/fp4-probe.img /tmp/screens --gic
tools/fp4-emu-test.py shim/out/fp4-probe.img /tmp/screens --check-mmu
```

The emulator checks logic and layout. It has no 16K pages, no interrupt controller and no exception delivery, so the MMU switch-on, the timer interrupt and the panic screen are only proven on the phone.

## What changed from ios-sweet so far

| File | Change |
| --- | --- |
| `shim/board.h` | New. Every FP4 address in one place (framebuffer `0xa0000000`, 1080x2340) |
| `shim/shim.c` | Probe flow for the FP4: bands, boot facts, cores, MMU/GIC |
| `shim/fdt.c` | Generic property lookup; reads the RAM banks |
| `shim/initrd.c` | New. Finds our data behind the vendor ramdisk (boot header v3) |
| `shim/loader.c` | Uses `initrd.c` to find the xnu payload |
| `shim/build.sh` | Builds with clang/lld or gcc; packs a v3 image |
| `tools/mkbootimg3.py`, `tools/mkblob.py` | New. Boot image and ramdisk packers, no external tools |
| `tools/fp4-emu-test.py` | New. Emulator desk check |
| `runner/` | New. `fp4run`, the PC-side program that runs an image on the phone unattended |
| `xnu/patches/0900-fp4-early-framebuffer.patch` | New. Early kernel console on the FP4's framebuffer; board constants in `SWEET.h` |
| `xnu/patches/0901-xcode16-iorpc-kernelcontent.patch` | New. Lets the kernel build with Xcode 16, the oldest Xcode GitHub still hosts |
| `tools/board.py`, `tools/mkadt.py`, `tools/qemu-sweet.py` | FP4 framebuffer and memory windows; storage node opt-in (`--ufs`) |
| `shim/loader.c` | Shifts a payload that lands at an odd address behind the vendor ramdisk |
| `tools/fp4-ci.sh`, `.github/workflows/fp4.yml` | New. Image build, QEMU boot test, results branch |

Hardware facts and where each one comes from: [docs/FP4_HARDWARE.md](docs/FP4_HARDWARE.md).

## Credits

All of the hard work is upstream: ios-sweet by dipa-studio (MIT), on top of Apple's XNU (APSL). Apple's iOS files are not in this repository and never will be; later stages fetch them from Apple.

## Handoff

Observed means seen in a tool's output; nothing below has been observed on a real Fairphone 4 yet.

- **2026-12-04, stage 1.** Probe image builds (clang/lld locally). Observed in the Unicorn emulator: all screens draw, the blob is found behind a fake vendor ramdisk at an odd offset, PSCI CPU_ON for 7 cores, 16K page tables correct, clean reset after 136.7 s of delays. Not observed anywhere: the MMU actually switching on, a real interrupt, the panic screen, `fastboot boot` accepting a header v3 image on the FP4.
- **2026-12-04, stage 2 prep.** All 81 upstream patches plus `0900` apply cleanly to xnu-8796.141.3 (checked locally with `git apply`). The loader's alignment shift passes a host test (1407 cases) and an emulator test with a stand-in kernel. The kernel has not been compiled with the FP4 patch yet: the first CI run does that. The gcc build of the shim (what CI uses) has not been run either; locally only clang was available.
- **2026-12-04, CI run 1** (commit `ba26095`). Kernel job cancelled before it started: "The configuration 'macos-14-arm64-us-default' is not supported" (image retired). Image job observed working: the gcc-built shim passes all four emulator checks, `fp4run` builds, the artifact uploads, and `ci-results` is written.
- **2026-12-04, Xcode 16.** Moved the kernel job to `macos-15` / Xcode 16.0 and added `0901-xcode16-iorpc-kernelcontent.patch`. Whether xnu-8796 plus the series compiles with Xcode 16's clang and SDK is not known yet; expect further compile fixes, each as a new `09xx` patch. `kernel-build-errors.txt` on `ci-results` lists them after a failed run.
- **2026-12-05, CI run 2** (commit `f55b575`). Observed: the kernel compiles on `macos-15` with Xcode 16.0 using `0900` + `0901` and nothing else ("XNU Build Done", 8 minutes). In QEMU it ran through early stage 17 on the FP4 framebuffer, then panicked in `fbcon_probe` (`pmap_map_bd_with_options: no PTE`): the 35 MB framebuffer mapping was larger than the early I/O page tables. Fixed in `tools/board.py` (map the visible frame, 0x9a4000).
- **2026-12-05, CI run 3** (commit `442cb20`). Observed in QEMU (low window, one CPU): full kernel start-up on the FP4 device tree, `SWEET FB: AppleCLCD 1080x2340 stride 4320 at 0xa0000000`, no panic, ends at `Waiting on ... IOMedia ... Apple_HFS`, which is the expected end of stage 2 because the device tree has no storage node. QEMU has its own interrupt controller and none of the phone's firmware, so this says nothing yet about the real GIC, the real framebuffer or the memory map.
- **2026-12-05, CI run 4** (commit `60cf6ab`, run id 47468956820). Observed in QEMU: the same clean boot to `Waiting on ... IOMedia` with the kernel at the phone image's location (`phys_base=0x100000000`, 3 GiB) as well as in the low window. This run's `fp4-images` artifact holds the current `fp4-xnu-boot.img`.
- **Guesses to confirm with the probe:** RAM exists at `0x100000000`..`0x1c0000000` on both the 6 GB and 8 GB FP4; the bootloader's framebuffer is at `0xa0000000` in a8r8g8b8; both core types support 16K pages.
- **Next, on the phone:** run the probe (`fp4run.exe`) and film the three screens; then `fp4run.exe -image fp4-xnu-boot.img -timeout 1m` and film the kernel's boot log. The kernel never returns to fastboot by itself: hold Power for 10 to 15 seconds afterwards.
- **Next, in the tree:** stage 3 needs the user's go-ahead before anything is built with `--ufs`.

