/*
 * Locate our blob behind the vendor ramdisk (see initrd.h).
 *
 * With the MMU off every load is a Device-memory access, and the blob can sit
 * at any byte offset, so everything here reads single bytes.
 */
#include "fdt.h"
#include "initrd.h"

#define TAIL_SEARCH	0x10000	/* ABL may round the end up or append padding */

static uint8_t rd8(uintptr_t a)
{
	return *(volatile uint8_t *)a;
}

uint64_t rd_le64(uintptr_t a)
{
	uint64_t v = 0;
	for (int i = 7; i >= 0; i--)
		v = v << 8 | rd8(a + i);
	return v;
}

uint64_t rd_be64(uintptr_t a)
{
	uint64_t v = 0;
	for (int i = 0; i < 8; i++)
		v = v << 8 | rd8(a + i);
	return v;
}

int bytes_eq(uintptr_t a, const char *magic, int n)
{
	for (int i = 0; i < n; i++)
		if (rd8(a + i) != (uint8_t)magic[i])
			return 0;
	return 1;
}

int initrd_find(uintptr_t dtb, struct initrd_info *out)
{
	out->rd_start = out->rd_end = out->blob = out->blob_size = 0;
	out->tail_slack = 0;
	if (!fdt_chosen_u64(dtb, "linux,initrd-start", &out->rd_start) ||
	    !fdt_chosen_u64(dtb, "linux,initrd-end", &out->rd_end))
		return 0;
	if (out->rd_end <= out->rd_start || out->rd_end - out->rd_start < INITRD_TAIL_SIZE)
		return 1;

	uint64_t len = out->rd_end - out->rd_start;
	for (uint32_t slack = 0; slack < TAIL_SEARCH && slack + INITRD_TAIL_SIZE <= len; slack++) {
		uintptr_t tail = out->rd_end - INITRD_TAIL_SIZE - slack;
		if (!bytes_eq(tail, INITRD_TAIL_MAGIC, 8))
			continue;
		uint64_t size = rd_le64(tail + 8);
		if (size > tail - out->rd_start)
			continue;	/* not ours: would start before the ramdisk */
		out->blob = tail - size;
		out->blob_size = size;
		out->tail_slack = slack;
		break;
	}
	return 1;
}
