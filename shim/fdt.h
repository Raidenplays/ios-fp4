#pragma once
#include <stdint.h>

/* 1 if `fdt` points at a flattened device tree. */
int fdt_valid(uintptr_t fdt);
uint32_t fdt_totalsize(uintptr_t fdt);

/*
 * Find a property. `node` is "" for the root node itself, or the name of a
 * direct child of the root ("chosen", "memory"); a child also matches when
 * its name is `node` followed by '@' ("memory@80000000"). On success returns
 * 1 and sets *val (pointer to the big-endian value) and *len (bytes).
 */
int fdt_prop(uintptr_t fdt, const char *node, const char *prop, uintptr_t *val, uint32_t *len);

/* Read a u32/u64 (cell-size agnostic) property of /chosen. Returns 0 if absent. */
int fdt_chosen_u64(uintptr_t fdt, const char *prop, uint64_t *out);

/* Read `cells` (1 or 2) big-endian 32-bit cells at `p` as one number. */
uint64_t fdt_cells(uintptr_t p, int cells);
