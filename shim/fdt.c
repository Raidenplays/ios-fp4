/*
 * Just enough flattened-device-tree parsing to read what ABL put in the
 * live tree: /chosen (initrd location) and /memory (RAM banks).
 * Big-endian, 4-byte aligned tokens.
 */
#include "fdt.h"

#define FDT_MAGIC	0xd00dfeed
#define FDT_BEGIN_NODE	1
#define FDT_END_NODE	2
#define FDT_PROP	3
#define FDT_NOP		4
#define FDT_END		9

static uint32_t be32(uintptr_t a)
{
	return __builtin_bswap32(*(volatile uint32_t *)a);
}

static int streq(const char *a, const char *b)
{
	while (*a && *a == *b)
		a++, b++;
	return *a == *b;
}

/* `name` is exactly `node`, or `node` followed by a unit address. */
static int node_match(const char *name, const char *node)
{
	while (*node && *name == *node)
		name++, node++;
	return !*node && (!*name || *name == '@');
}

static uintptr_t align4(uintptr_t a)
{
	return (a + 3) & ~3UL;
}

static uintptr_t skip_str(uintptr_t p)
{
	/* byte loads are fine on Device memory as long as they are aligned to 1 */
	while (*(volatile char *)p)
		p++;
	return p + 1;
}

int fdt_valid(uintptr_t fdt)
{
	return fdt && !(fdt & 3) && be32(fdt) == FDT_MAGIC;
}

uint32_t fdt_totalsize(uintptr_t fdt)
{
	return fdt_valid(fdt) ? be32(fdt + 4) : 0;
}

uint64_t fdt_cells(uintptr_t p, int cells)
{
	uint64_t v = 0;
	for (int i = 0; i < cells; i++)
		v = v << 32 | be32(p + 4 * i);
	return v;
}

int fdt_prop(uintptr_t fdt, const char *node, const char *prop, uintptr_t *val, uint32_t *len)
{
	if (!fdt_valid(fdt))
		return 0;
	uintptr_t p = fdt + be32(fdt + 8);		/* off_dt_struct */
	uintptr_t end = p + be32(fdt + 36);		/* size_dt_struct */
	uintptr_t strings = fdt + be32(fdt + 12);	/* off_dt_strings */
	int want_depth = *node ? 2 : 1;			/* root is depth 1 */
	int depth = 0, in_node = 0;

	while (p < end) {
		uint32_t tok = be32(p);
		p += 4;
		switch (tok) {
		case FDT_BEGIN_NODE: {
			const char *name = (const char *)p;
			depth++;
			if (depth == want_depth)
				in_node = *node ? node_match(name, node) : 1;
			p = align4(skip_str(p));
			break;
		}
		case FDT_END_NODE:
			if (depth == want_depth)
				in_node = 0;
			depth--;
			break;
		case FDT_PROP: {
			uint32_t plen = be32(p), nameoff = be32(p + 4);
			uintptr_t pval = p + 8;
			if (in_node && depth == want_depth &&
			    streq((const char *)(strings + nameoff), prop)) {
				*val = pval;
				*len = plen;
				return 1;
			}
			p = align4(pval + plen);
			break;
		}
		case FDT_NOP:
			break;
		default:	/* FDT_END or garbage */
			return 0;
		}
	}
	return 0;
}

int fdt_chosen_u64(uintptr_t fdt, const char *prop, uint64_t *out)
{
	uintptr_t val;
	uint32_t len;

	if (!fdt_prop(fdt, "chosen", prop, &val, &len) || (len != 4 && len != 8))
		return 0;
	*out = fdt_cells(val, len / 4);
	return 1;
}
