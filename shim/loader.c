/*
 * Milestone 4: act as iBoot for xnu.
 *
 * mkpayload.py already resolved the kernel's chained fixups and built the
 * ADT, so this only has to: find the payload in the ABL ramdisk, copy the
 * segments to phys_base + (vmaddr - virt_base), place the ADT and
 * boot_args behind the kernel, and jump to the entry point with the MMU
 * and caches off, x0 = boot_args (physical).
 */
#include <stdint.h>
#include "console.h"
#include "fdt.h"
#include "initrd.h"
#include "loader.h"

#define BOOT_LINE_LENGTH	608
#define PAGE_16K		0x4000UL

struct payload_seg {
	uint64_t vmaddr, vmsize, file_off, file_size;
};

struct payload {
	char magic[8];
	uint32_t version, nsegs;
	uint64_t virt_base, entry_va, adt_off, adt_size, kernel_end;
	uint64_t phys_base, mem_size;
	char cmdline[BOOT_LINE_LENGTH];
	struct payload_seg segs[];
};

/* pexpert/pexpert/arm64/boot.h, Revision/Version 2 */
struct boot_video {
	uint64_t v_baseAddr, v_display, v_rowBytes, v_width, v_height, v_depth;
};

struct boot_args {
	uint16_t Revision, Version;
	uint64_t virtBase, physBase, memSize, topOfKernelData;
	struct boot_video Video;
	uint32_t machineType;
	uint64_t deviceTreeP;
	uint32_t deviceTreeLength;
	char CommandLine[BOOT_LINE_LENGTH];
	uint64_t bootFlags, memSizeActual;
};

_Static_assert(__builtin_offsetof(struct payload, segs) == 0x2a8, "payload header layout");
_Static_assert(__builtin_offsetof(struct boot_args, Video) == 40, "boot_args layout");
_Static_assert(__builtin_offsetof(struct boot_args, CommandLine) == 108, "boot_args layout");
_Static_assert(sizeof(struct boot_args) == 736, "boot_args layout");

/* MMU off: everything is Device memory, so copy in aligned 8-byte words. */
static void copy64(uintptr_t dst, uintptr_t src, uint64_t n)
{
	volatile uint64_t *d = (volatile uint64_t *)dst;
	volatile const uint64_t *s = (volatile const uint64_t *)src;
	for (uint64_t i = 0; i < (n + 7) / 8; i++)
		d[i] = s[i];
}

static void zero64(uintptr_t dst, uint64_t n)
{
	volatile uint64_t *d = (volatile uint64_t *)dst;
	for (uint64_t i = 0; i < n / 8; i++)
		d[i] = 0;
}

/*
 * Move n bytes down by k = src - dst bytes (1..7) so that they start on an
 * 8-byte boundary. dst is aligned, so the loads and stores of the main loop
 * are aligned: each output word is the top of one input word joined to the
 * bottom of the next. The loop stops while the "next" word still lies inside
 * the data, and the rest is finished byte by byte, so nothing past the end is
 * read. Moving down in ascending order never overwrites unread input.
 */
static void align_down(uintptr_t dst, uintptr_t src, uint64_t n)
{
	uint64_t k = src - dst;
	unsigned shift = (unsigned)k * 8;
	volatile uint64_t *w = (volatile uint64_t *)dst;
	uint64_t words = (k + n) / 8;	/* whole aligned words that hold data */
	uint64_t done = 0;

	if (words >= 2) {
		uint64_t cur = w[0];
		for (uint64_t i = 0; i + 1 < words; i++) {
			uint64_t next = w[i + 1];
			w[i] = cur >> shift | next << (64 - shift);
			cur = next;
		}
		done = (words - 1) * 8;
	}
	volatile uint8_t *d = (volatile uint8_t *)dst;
	volatile const uint8_t *s8 = (volatile const uint8_t *)src;
	for (uint64_t b = done; b < n; b++)
		d[b] = s8[b];
}

typedef void (*xnu_entry_t)(uint64_t boot_args_pa);

const char *loader_boot(uintptr_t dtb)
{
	struct initrd_info rd;

	if (!initrd_find(dtb, &rd))
		return "no initrd in /chosen";
	con_hex2("INITRD", "lo=", rd.rd_start, "hi=", rd.rd_end);

	/*
	 * FP4 (boot image v3): our blob sits behind the vendor ramdisk, found
	 * through its trailer. Without a trailer fall back to the start of the
	 * ramdisk, which is where a v2 image (ios-sweet's layout) puts it.
	 */
	uint64_t rd_start = rd.blob ? rd.blob : rd.rd_start;
	uint64_t rd_end = rd.rd_end;

	if (!bytes_eq(rd_start, "SWEETXNU", 8))
		return "no SWEETXNU payload";
	/*
	 * The copy loops below use aligned 8-byte loads (MMU off = Device
	 * memory), but behind a vendor ramdisk of arbitrary size the payload can
	 * start at any byte. Shift it down onto the boundary; this overwrites at
	 * most the last 7 bytes of the vendor ramdisk, which nobody reads.
	 */
	if (rd_start & 7) {
		if (!rd.blob)
			return "payload not 8-byte aligned";
		con_hex2("ALIGN", "by=", rd_start & 7, "size=", rd.blob_size);
		align_down(rd_start & ~7UL, rd_start, rd.blob_size);
		rd_start &= ~7UL;
	}
	const struct payload *p = (const struct payload *)rd_start;
	if (p->version != 1 || (p->adt_off & 7))
		return "bad payload header";

	uint64_t pa_of_va_base = p->phys_base - p->virt_base;	/* pa = va + this */
	con_hex2("PHYS", "base=", p->phys_base, "size=", p->mem_size);
	con_hex("VIRT", p->virt_base);
	con_hex("ENTRY", p->entry_va);

	/* The payload must not overlap where the kernel goes. */
	if (rd_end > p->phys_base && rd_start < p->phys_base + p->mem_size)
		return "ramdisk overlaps kernel memory";

	for (uint32_t i = 0; i < p->nsegs; i++) {
		const struct payload_seg *s = &p->segs[i];
		uintptr_t dst = s->vmaddr + pa_of_va_base;
		copy64(dst, rd_start + s->file_off, s->file_size);
		if (s->vmsize > s->file_size)
			zero64(dst + ((s->file_size + 7) & ~7UL), s->vmsize - ((s->file_size + 7) & ~7UL));
	}
	con_hex2("SEGS", "n=", p->nsegs, "end=", p->kernel_end + pa_of_va_base);

	/* ADT, then boot_args, behind the kernel; everything below topOfKernelData is ours. */
	uintptr_t adt_pa = p->kernel_end + pa_of_va_base;
	copy64(adt_pa, rd_start + p->adt_off, p->adt_size);
	uintptr_t ba_pa = (adt_pa + p->adt_size + PAGE_16K - 1) & ~(PAGE_16K - 1);
	uintptr_t top = ba_pa + PAGE_16K;

	zero64(ba_pa, PAGE_16K);
	volatile struct boot_args *ba = (volatile struct boot_args *)ba_pa;
	ba->Revision = 2;
	ba->Version = 2;
	ba->virtBase = p->virt_base;
	ba->physBase = p->phys_base;
	ba->memSize = p->mem_size;
	ba->topOfKernelData = top;
	ba->Video.v_baseAddr = FB_BASE;
	ba->Video.v_display = 1;
	ba->Video.v_rowBytes = FB_STRIDE;
	ba->Video.v_width = FB_W;
	ba->Video.v_height = FB_H;
	ba->Video.v_depth = 32;
	ba->deviceTreeP = adt_pa - pa_of_va_base;	/* xnu reads it with the MMU on: a VA */
	ba->deviceTreeLength = (uint32_t)p->adt_size;
	for (int i = 0; i < BOOT_LINE_LENGTH; i++)
		ba->CommandLine[i] = p->cmdline[i];
	ba->memSizeActual = p->mem_size;
	con_hex2("BOOTARG", "pa=", ba_pa, "top=", top);

	uintptr_t entry_pa = p->entry_va + pa_of_va_base;
	con_hex("JUMP", entry_pa);
	con_str("XNU", "jumping (fbcon clears screen)");

	/* Everything was written with the MMU and caches off; drop any stale I-cache lines too. */
	__asm__ volatile("dsb sy; ic iallu; dsb sy; isb" ::: "memory");
	((xnu_entry_t)entry_pa)(ba_pa);
	return "xnu returned";
}
