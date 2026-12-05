#pragma once
#include <stdint.h>

/*
 * The FP4 boots Android boot image header v3: ABL takes the device tree and a
 * "vendor ramdisk" from the phone's own vendor_boot partition and puts the
 * ramdisk of our boot image directly behind it in memory. /chosen then
 * describes one ramdisk: [vendor ramdisk][our blob].
 *
 * So that the shim can find its own data without knowing the vendor
 * ramdisk's size, tools/mkblob.py ends every blob with a 16-byte trailer:
 *
 *     "FP4TAIL1"  u64 little-endian size of the blob in front of the trailer
 */
#define INITRD_TAIL_MAGIC	"FP4TAIL1"
#define INITRD_TAIL_SIZE	16

struct initrd_info {
	uint64_t rd_start, rd_end;	/* what /chosen says */
	uint64_t blob, blob_size;	/* our data; blob == 0 when not found */
	uint32_t tail_slack;		/* bytes between the trailer and rd_end */
};

/* Returns 1 if /chosen has an initrd (fills rd_*), and sets blob when the trailer is found. */
int initrd_find(uintptr_t dtb, struct initrd_info *out);

/* Byte-wise helpers: safe on any alignment with the MMU off. */
uint64_t rd_le64(uintptr_t a);
uint64_t rd_be64(uintptr_t a);
int bytes_eq(uintptr_t a, const char *magic, int n);
