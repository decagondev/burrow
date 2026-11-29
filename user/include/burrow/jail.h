/* burrow/jail.h - Burrow's NAT call for jails (W39-S07, kernel/proc/natcall.go):
 * call 0x4012 with a struct burrow_nat, CAP_NET_ADMIN's, in the caller's
 * network namespace. Docs: docs/04-plan/waves/WAVE-39-jails.md (S07). */
#ifndef BURROW_JAIL_H
#define BURROW_JAIL_H

#include <stdint.h>

#define SYS_burrow_nat      0x4012
#define BURROW_NAT_MASQ      1   /* addr/prefix leaving by ifname take ifname's address */
#define BURROW_NAT_FORWARD   2   /* TCP port of the namespace's addresses to to:to_port */
#define BURROW_NAT_UNFORWARD 3   /* the forward of port, gone */
#define BURROW_NAT_CLEAR     4   /* everything, gone */

struct burrow_nat {
    uint32_t op;
    uint32_t prefix;
    uint8_t  addr[4];
    char     ifname[16];
    uint16_t port;
    uint16_t to_port;
    uint8_t  to[4];
};

_Static_assert(sizeof(struct burrow_nat) == 36, "struct burrow_nat is 36 bytes, as natcall.go reads it");

#endif
