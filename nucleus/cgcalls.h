/* cgcalls.h - the cpu cgroups' nucleus calls (W39-S05, cgcalls.c). */
#ifndef BURROW_CGCALLS_H
#define BURROW_CGCALLS_H

#include <stdint.h>

long cgroup_set(uint32_t id, uint32_t weight, int64_t quota_ns, uint64_t period_ns);
long cgroup_move(uint32_t tid, uint32_t id);
long cgroup_destroy(uint32_t id);
long cgroup_stat(uint32_t id, uint64_t *out);   /* usage, periods, throttled periods, throttled ns */

#endif
