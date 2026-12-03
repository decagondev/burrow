/* netmon.c - what `ip monitor` prints, for busybox has none (W42-S02):
 * joins rtnetlink's link, IPv4 address and IPv4 route groups and prints
 * one line per change, flushed at once:
 *   link eth1 up|down|gone
 *   addr add|del 10.0.2.15/24 dev eth1
 *   route add|del default|10.0.2.0/24 [via 10.0.2.2] dev eth1 [metric 200]
 * Usage: netmon [count] (stops after count lines; runs on otherwise).
 * On the host's Linux and on Burrow. Never changes anything.
 * Docs: docs/04-plan/waves/WAVE-42-usb-tethering.md (S02). */
#define _GNU_SOURCE
#include <arpa/inet.h>
#include <linux/netlink.h>
#include <linux/rtnetlink.h>
#include <net/if.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <unistd.h>

static void name_of(int index, char *out) {
    if (!if_indextoname((unsigned)index, out))
        snprintf(out, IF_NAMESIZE, "if%d", index);
}

static int link_line(struct nlmsghdr *h) {
    struct ifinfomsg *ifi = NLMSG_DATA(h);
    char name[IF_NAMESIZE] = "";
    int len = (int)IFLA_PAYLOAD(h);
    for (struct rtattr *a = IFLA_RTA(ifi); RTA_OK(a, len); a = RTA_NEXT(a, len))
        if (a->rta_type == IFLA_IFNAME)
            snprintf(name, sizeof name, "%s", (char *)RTA_DATA(a));
    if (!name[0])
        name_of(ifi->ifi_index, name);
    const char *state = h->nlmsg_type == RTM_DELLINK ? "gone" : (ifi->ifi_flags & IFF_RUNNING) ? "up" : "down";
    return printf("link %s %s\n", name, state);
}

static int addr_line(struct nlmsghdr *h) {
    struct ifaddrmsg *ifa = NLMSG_DATA(h);
    char ip[INET6_ADDRSTRLEN] = "?", name[IF_NAMESIZE] = "";
    int len = (int)IFA_PAYLOAD(h);
    for (struct rtattr *a = IFA_RTA(ifa); RTA_OK(a, len); a = RTA_NEXT(a, len)) {
        if (a->rta_type == IFA_LOCAL || (a->rta_type == IFA_ADDRESS && ip[0] == '?'))
            inet_ntop(ifa->ifa_family, RTA_DATA(a), ip, sizeof ip);
        if (a->rta_type == IFA_LABEL)
            snprintf(name, sizeof name, "%s", (char *)RTA_DATA(a));
    }
    if (!name[0])
        name_of((int)ifa->ifa_index, name);
    return printf("addr %s %s/%d dev %s\n", h->nlmsg_type == RTM_NEWADDR ? "add" : "del", ip, ifa->ifa_prefixlen, name);
}

static int route_line(struct nlmsghdr *h) {
    struct rtmsg *rt = NLMSG_DATA(h);
    char dst[INET6_ADDRSTRLEN + 4] = "default", via[INET6_ADDRSTRLEN] = "", name[IF_NAMESIZE] = "?";
    unsigned metric = 0;
    int len = (int)RTM_PAYLOAD(h);
    for (struct rtattr *a = RTM_RTA(rt); RTA_OK(a, len); a = RTA_NEXT(a, len)) {
        switch (a->rta_type) {
        case RTA_DST: {
            char ip[INET6_ADDRSTRLEN];
            inet_ntop(rt->rtm_family, RTA_DATA(a), ip, sizeof ip);
            snprintf(dst, sizeof dst, "%s/%d", ip, rt->rtm_dst_len);
            break;
        }
        case RTA_GATEWAY: inet_ntop(rt->rtm_family, RTA_DATA(a), via, sizeof via); break;
        case RTA_OIF: name_of(*(int *)RTA_DATA(a), name); break;
        case RTA_PRIORITY: metric = *(unsigned *)RTA_DATA(a); break;
        }
    }
    printf("route %s %s", h->nlmsg_type == RTM_NEWROUTE ? "add" : "del", dst);
    if (via[0])
        printf(" via %s", via);
    printf(" dev %s", name);
    if (metric)
        printf(" metric %u", metric);
    return printf("\n");
}

int main(int argc, char **argv) {
    long left = argc > 1 ? atol(argv[1]) : -1;
    int fd = socket(AF_NETLINK, SOCK_RAW | SOCK_CLOEXEC, NETLINK_ROUTE);
    struct sockaddr_nl sa = {.nl_family = AF_NETLINK, .nl_groups = RTMGRP_LINK | RTMGRP_IPV4_IFADDR | RTMGRP_IPV4_ROUTE};
    if (fd < 0 || bind(fd, (struct sockaddr *)&sa, sizeof sa) < 0) {
        perror("netmon: rtnetlink");
        return 1;
    }
    printf("netmon: listening\n");
    fflush(stdout);
    static char buf[16384];
    while (left != 0) {
        ssize_t n = recv(fd, buf, sizeof buf, 0);
        if (n < 0) {
            perror("netmon: recv");
            return 1;
        }
        for (struct nlmsghdr *h = (void *)buf; NLMSG_OK(h, (size_t)n) && left != 0; h = NLMSG_NEXT(h, n)) {
            int printed = 0;
            switch (h->nlmsg_type) {
            case RTM_NEWLINK: case RTM_DELLINK: printed = link_line(h); break;
            case RTM_NEWADDR: case RTM_DELADDR: printed = addr_line(h); break;
            case RTM_NEWROUTE: case RTM_DELROUTE:
                if (((struct rtmsg *)NLMSG_DATA(h))->rtm_table == RT_TABLE_MAIN)
                    printed = route_line(h);
                break;
            }
            if (printed > 0) {
                fflush(stdout);
                if (left > 0)
                    left--;
            }
        }
    }
    return 0;
}
