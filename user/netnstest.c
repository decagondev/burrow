/* netnstest.c - network namespaces and veth (W39-S06), as root: a new
 * namespace has lo alone; a veth pair made by rtnetlink (RTM_NEWLINK,
 * VETH_INFO_PEER), one end moved into a child's namespace (IFLA_NET_NS_PID),
 * addresses (RTM_NEWADDR) and links up; TCP echoes across the pair; the
 * same port is bound in both namespaces at once; the pair is gone once the
 * child's namespace ends (the other end too, as Linux); a user is refused.
 * Usage: netnstest (on Linux as root inside `unshare -n`, so the host's
 * network is untouched). Prints "netnstest: <case> ok|FAIL", then
 * "netnstest: ok" or "netnstest: FAIL". On the host's Linux and on Burrow.
 * Docs: docs/04-plan/waves/WAVE-39-jails.md (S06). */
#define _GNU_SOURCE
#include <arpa/inet.h>
#include <errno.h>
#include <linux/if_link.h>
#include <linux/netlink.h>
#include <linux/rtnetlink.h>
#include <linux/veth.h>
#include <net/if.h>
#include <netinet/in.h>
#include <sched.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/socket.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

static int failures;

#define NEED(x) do { if (!(x)) { printf("netnstest: line %d: errno %d\n", __LINE__, errno); fflush(stdout); return 1; } } while (0)

struct req { struct nlmsghdr n; char buf[512]; };

static void attr(struct nlmsghdr *n, int type, const void *data, int len) {
    struct rtattr *a = (struct rtattr *)((char *)n + NLMSG_ALIGN(n->nlmsg_len));
    a->rta_type = type;
    a->rta_len = RTA_LENGTH(len);
    if (len) memcpy(RTA_DATA(a), data, len);
    n->nlmsg_len = NLMSG_ALIGN(n->nlmsg_len) + RTA_ALIGN(a->rta_len);
}

static struct rtattr *nest(struct nlmsghdr *n, int type) {
    struct rtattr *a = (struct rtattr *)((char *)n + NLMSG_ALIGN(n->nlmsg_len));
    attr(n, type, 0, 0);
    return a;
}

static void end(struct nlmsghdr *n, struct rtattr *a) { a->rta_len = (char *)n + n->nlmsg_len - (char *)a; }

/* talk sends one request with NLM_F_ACK and returns the ack's error (0 ok). */
static int talk(struct nlmsghdr *n) {
    int fd = socket(AF_NETLINK, SOCK_RAW, NETLINK_ROUTE);
    if (fd < 0) return -errno;
    n->nlmsg_flags |= NLM_F_REQUEST | NLM_F_ACK;
    n->nlmsg_seq = 1;
    if (send(fd, n, n->nlmsg_len, 0) < 0) {
        close(fd);
        return -errno;
    }
    char b[4096];
    int len = recv(fd, b, sizeof b, 0), err = -EIO;
    struct nlmsghdr *h = (struct nlmsghdr *)b;
    if (len > 0 && NLMSG_OK(h, (unsigned)len) && h->nlmsg_type == NLMSG_ERROR) err = ((struct nlmsgerr *)NLMSG_DATA(h))->error;
    close(fd);
    return err;
}

static void link_msg(struct req *r, int type, int index) {
    memset(r, 0, sizeof *r);
    r->n.nlmsg_len = NLMSG_LENGTH(sizeof(struct ifinfomsg));
    r->n.nlmsg_type = type;
    struct ifinfomsg *i = NLMSG_DATA(&r->n);
    i->ifi_index = index;
}

static int make_veth(const char *a, const char *b) {
    struct req r;
    link_msg(&r, RTM_NEWLINK, 0);
    r.n.nlmsg_flags = NLM_F_CREATE | NLM_F_EXCL;
    attr(&r.n, IFLA_IFNAME, a, strlen(a) + 1);
    struct rtattr *li = nest(&r.n, IFLA_LINKINFO);
    attr(&r.n, IFLA_INFO_KIND, "veth", 4);
    struct rtattr *data = nest(&r.n, IFLA_INFO_DATA);
    struct rtattr *peer = nest(&r.n, VETH_INFO_PEER);
    r.n.nlmsg_len += sizeof(struct ifinfomsg); /* the peer's ifinfomsg, zeroed */
    attr(&r.n, IFLA_IFNAME, b, strlen(b) + 1);
    end(&r.n, peer);
    end(&r.n, data);
    end(&r.n, li);
    return talk(&r.n);
}

static int move_to(const char *name, pid_t pid) {
    struct req r;
    link_msg(&r, RTM_NEWLINK, if_nametoindex(name));
    uint32_t p = pid;
    attr(&r.n, IFLA_NET_NS_PID, &p, 4);
    return talk(&r.n);
}

static int up(const char *name) {
    struct req r;
    link_msg(&r, RTM_NEWLINK, if_nametoindex(name));
    struct ifinfomsg *i = NLMSG_DATA(&r.n);
    i->ifi_flags = IFF_UP;
    i->ifi_change = IFF_UP;
    return talk(&r.n);
}

static int address(const char *name, const char *ip) {
    struct req r;
    memset(&r, 0, sizeof r);
    r.n.nlmsg_len = NLMSG_LENGTH(sizeof(struct ifaddrmsg));
    r.n.nlmsg_type = RTM_NEWADDR;
    r.n.nlmsg_flags = NLM_F_CREATE | NLM_F_EXCL;
    struct ifaddrmsg *a = NLMSG_DATA(&r.n);
    a->ifa_family = AF_INET;
    a->ifa_prefixlen = 24;
    a->ifa_index = if_nametoindex(name);
    struct in_addr in;
    inet_pton(AF_INET, ip, &in);
    attr(&r.n, IFA_LOCAL, &in, 4);
    attr(&r.n, IFA_ADDRESS, &in, 4);
    return talk(&r.n);
}

static int count_links(void) {
    struct if_nameindex *l = if_nameindex();
    int n = 0;
    if (!l) return -1;
    while (l[n].if_index) n++;
    if_freenameindex(l);
    return n;
}

static int tcp_socket(const char *ip, int port, int listening) {
    int s = socket(AF_INET, SOCK_STREAM, 0);
    struct sockaddr_in a = {.sin_family = AF_INET, .sin_port = htons(port)};
    inet_pton(AF_INET, ip, &a.sin_addr);
    if (listening) {
        int one = 1;
        setsockopt(s, SOL_SOCKET, SO_REUSEADDR, &one, sizeof one);
        if (bind(s, (void *)&a, sizeof a) != 0 || listen(s, 4) != 0) return -1;
        return s;
    }
    for (int i = 0; i < 50; i++) {
        if (connect(s, (void *)&a, sizeof a) == 0) return s;
        struct timespec t = {0, 20000000};
        nanosleep(&t, 0);
        close(s);
        s = socket(AF_INET, SOCK_STREAM, 0);
    }
    return -1;
}

static int c_lo(void) {
    NEED(unshare(CLONE_NEWNET) == 0);
    NEED(if_nametoindex("lo") > 0 && count_links() == 1);
    return 0;
}

/* the child: its own namespace, then (once the end is moved) an address, an echo server */
static int child(int ready, int go) {
    char c;
    if (unshare(CLONE_NEWNET) != 0) return 2;
    write(ready, "u", 1);
    if (read(go, &c, 1) != 1) return 3;
    if (up("lo") != 0 || address("nt1", "10.77.0.2") != 0 || up("nt1") != 0) return 4;
    int same = tcp_socket("127.0.0.1", 7001, 1); /* the parent holds 7001 in its own namespace */
    int s = tcp_socket("10.77.0.2", 7000, 1);
    if (same < 0 || s < 0) return 5;
    write(ready, "l", 1);
    int conn = accept(s, 0, 0);
    char b[8];
    int n = read(conn, b, sizeof b);
    if (n > 0) write(conn, b, n);
    close(conn);
    read(go, &c, 1); /* stay until the parent has looked */
    return 0;
}

/* BUG-0139: a new link is down until it is brought up, as SIOCGIFFLAGS says
 * (busybox ip asks first and changes nothing when IFF_UP is already set) */
static int is_up(const char *name) {
    struct ifreq ifr;
    int s = socket(AF_INET, SOCK_DGRAM, 0);
    memset(&ifr, 0, sizeof ifr);
    strncpy(ifr.ifr_name, name, IFNAMSIZ - 1);
    int r = ioctl(s, SIOCGIFFLAGS, &ifr);
    close(s);
    return r == 0 ? (ifr.ifr_flags & IFF_UP) != 0 : -1;
}

static int c_veth(void) {
    int ready[2], go[2];
    NEED(pipe(ready) == 0 && pipe(go) == 0);
    NEED(make_veth("nt0", "nt1") == 0);
    NEED(is_up("nt0") == 0); /* BUG-0139 */
    NEED(if_nametoindex("nt0") > 0 && if_nametoindex("nt1") > 0);
    int held = tcp_socket("127.0.0.1", 7001, 1);
    NEED(held >= 0);
    pid_t kid = fork();
    if (kid == 0) _exit(child(ready[1], go[0]));
    char c;
    NEED(read(ready[0], &c, 1) == 1 && c == 'u');
    NEED(move_to("nt1", kid) == 0);
    NEED(if_nametoindex("nt1") == 0); /* gone from here */
    NEED(address("nt0", "10.77.0.1") == 0 && up("nt0") == 0);
    NEED(is_up("nt0") == 1); /* BUG-0139 */
    write(go[1], "g", 1);
    NEED(read(ready[0], &c, 1) == 1 && c == 'l');
    int s = tcp_socket("10.77.0.2", 7000, 0);
    NEED(s >= 0 && write(s, "echo", 4) == 4);
    char b[8] = {0};
    NEED(read(s, b, sizeof b) == 4 && memcmp(b, "echo", 4) == 0);
    close(s);
    write(go[1], "g", 1);
    int st;
    NEED(waitpid(kid, &st, 0) == kid && WIFEXITED(st) && WEXITSTATUS(st) == 0);
    for (int i = 0; i < 100 && if_nametoindex("nt0") > 0; i++) {
        struct timespec t = {0, 10000000};
        nanosleep(&t, 0);
    }
    NEED(if_nametoindex("nt0") == 0); /* the child's namespace ended: the pair with it */
    return 0;
}

static int c_user(void) {
    NEED(setresuid(1000, 1000, 1000) == 0);
    NEED(unshare(CLONE_NEWNET) != 0 && errno == EPERM);
    NEED(make_veth("nu0", "nu1") == -EPERM);
    return 0;
}

static void run(const char *name, int (*fn)(void)) {
    fflush(stdout);
    pid_t pid = fork();
    if (pid == 0) _exit(fn());
    int st = 0;
    waitpid(pid, &st, 0);
    int ok = WIFEXITED(st) && WEXITSTATUS(st) == 0;
    printf("netnstest: %s %s\n", name, ok ? "ok" : "FAIL");
    failures += !ok;
}

int main(void) {
    run("lo", c_lo);
    run("veth", c_veth);
    run("user", c_user);
    printf("netnstest: %s\n", failures ? "FAIL" : "ok");
    return failures != 0;
}
