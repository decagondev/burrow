/* mix.c - the C half of clib (W54-S02). */
unsigned burrow_mix(unsigned a, unsigned b) { return a ^ (b * 31u); }
const char *burrow_name(void) { return "gcc"; }
