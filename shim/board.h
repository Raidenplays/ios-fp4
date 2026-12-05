/*
 * Board constants: Fairphone 4 (FP4), Qualcomm SM7225 "lagoon" (SM6350 family).
 *
 * Every value here was read from the phone's own hardware descriptions, not
 * guessed; docs/FP4_HARDWARE.md lists the file and line for each one.
 * ios-sweet (Redmi Note 10 Pro, SM7150) used the same GIC, timer, IMEM and
 * PSHOLD addresses; only the framebuffer differs.
 */
#pragma once

#define BOARD_NAME		"fp4"

/* Splash framebuffer the bootloader (ABL) leaves scanned out. a8r8g8b8. */
#define FB_BASE			0xa0000000UL	/* cont_splash_region */
#define FB_W			1080
#define FB_H			2340
#define FB_STRIDE		(FB_W * 4)
#define FB_REGION_SIZE		0x02300000UL

/* GICv3 */
#define GICD_BASE		0x17a00000UL
#define GICR_BASE		0x17a60000UL
#define GICR_SIZE		0x100000UL	/* 8 redistributors x 0x20000 */

/* arm,armv8-timer: <GIC_PPI 3> virtual, <GIC_PPI 2> non-secure physical */
#define VTIMER_INTID		19
#define PTIMER_INTID		18
#define TIMER_HZ_FALLBACK	19200000UL	/* if CNTFRQ_EL0 reads 0 */

/* Reset: restart reason in IMEM, then PSCI SYSTEM_RESET (PS_HOLD as a fallback) */
#define IMEM_RESTART_REASON	0x146aa65cUL	/* qcom,msm-imem@146aa000 + 0x65c */
#define RESTART_BOOTLOADER	0x77665500U
#define PSHOLD			0x0c264000UL

/* 6 x Cortex-A55 (cpu0-5) + 2 x Cortex-A77 (cpu6-7); MPIDR Aff1 = core number */
#define NR_CPUS			8
