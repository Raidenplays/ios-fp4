# Fairphone 4 hardware facts

Read from the phone's hardware descriptions (device trees), not measured yet. "Linux" is mainline Linux (`arch/arm64/boot/dts/qcom/`); "Android" is the phone's own kernel tree as published by LineageOS (`android_kernel_fairphone_sm7225`, `arch/arm64/boot/dts/vendor/qcom/`). The probe image confirms the ones marked *probe* on the real phone.

## Same as the Redmi Note 10 Pro (ios-sweet)

| What | Value | Source |
| --- | --- | --- |
| SoC | SM7225 "lagoon", SM6350 family; `qcom,msm-id = <434 0x10000>, <459 0x10000>` | Android `lagoon.dtsi:22` |
| Cores | 8, MPIDR `0x000`..`0x700` (Aff1 = core number); cpu0-5 small, cpu6-7 big | Android `lagoon.dtsi` `cpu@0`..`cpu@700`; *probe* |
| Core start | PSCI through `smc` | Linux `sm6350.dtsi:508` ; *probe* |
| Interrupt controller | GICv3, distributor `0x17a00000`, redistributors `0x17a60000` (8 x `0x20000`) | Linux `sm6350.dtsi:3161` ; *probe* |
| Timer | 19.2 MHz; virtual timer PPI 3 = INTID 19, physical PPI 2 = INTID 18 | Linux `sm6350.dtsi:3847` ; *probe* |
| Restart reason | IMEM `0x146aa000` + `0x65c` | Android `lagoon.dtsi:970` |
| PS_HOLD | `0x0c264000` | Android `lagoon.dtsi:1546` |
| Storage | UFS host controller `0x01d84000` | Linux `sm6350.dtsi:1147` |

## Different from the Redmi

| What | Fairphone 4 | Redmi Note 10 Pro | Source |
| --- | --- | --- | --- |
| Splash framebuffer | `0xa0000000`, region `0x2300000` | `0x9c000000` | Android `lagoon.dtsi:449`; Linux `sm7225-fairphone-fp4.dts:51` ; *probe* |
| Panel | 1080 x 2340, 32-bit a8r8g8b8, video mode | 1080 x 2400 | Linux `sm7225-fairphone-fp4.dts:51` ; *probe* |
| Big cores | 2 x Cortex-A77 | 2 x Cortex-A76 | Linux `sm7225.dtsi` (Kryo 570) ; *probe* |
| Boot image | header v3: device tree and a vendor ramdisk come from `vendor_boot` | header v2: device tree inside `boot.img` | *probe* (`VENDRD` line) |
| Board overlay | `qcom,board-id = <8 0x20>`, applied by the bootloader from `dtbo` onto `lagoon.dtb` | | Android `lagoon-mtp-overlay_fp4.dts:10` |
| Touchscreen | Himax HX83112A (built into the display driver chip), I2C address `0x48` on QUP SE8 at `0x988000`; interrupt TLMM GPIO 22, reset TLMM GPIO 21 | Goodix GT9896, I2C `0x5d` on SE7 | Android `lagoon-fp4.dtsi:230` |
| Second display type | The device tree also carries a FocalTech FT8716U panel; a phone with that module needs a different touch driver | | Android `lagoon-fp4.dtsi:2` |
| Volume up | PM6350 GPIO 2, active low | PM6150L GPIO 2 | Android `lagoon-mtp.dtsi:18` |
| Debug UART | QUP SE9 at `0x98c000` (`serial0`) | none (wired as SPI) | Linux `sm7225-fairphone-fp4.dts:40`, `sm6350.dtsi:1062` |

## Still to be read from the phone

The probe's first screen answers these:

- RAM banks (`MEM` lines). ios-sweet loads the kernel into the bank above 4 GiB (`0x100000000`); the FP4's layout decides `PHYS_BASE` and `HIGH_PHYS_BASE` in `tools/mkadt.py`.
- Size of the vendor ramdisk and the alignment of our data behind it (`VENDRD size= mod8=`).
- 16K page support per core (`mmfr0`, bits 23:20) and 32-bit support per core (`pfr0`, bits 3:0 for user mode, 7:4 for kernel mode).
