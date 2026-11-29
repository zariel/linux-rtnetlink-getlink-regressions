// SPDX-License-Identifier: GPL-2.0
/*
 * nlnetns: can a full RTM_GETLINK for an ifindex in one network namespace be
 * answered with the device as it is in another namespace?
 *
 * Since e896e5c0734b ("rtnetlink: do not acquire RTNL in rtnl_getlink() with
 * RTEXT_FILTER_NAME_ONLY", v7.2), rtnl_getlink() looks the device up in the
 * target netns under RCU, and only then takes RTNL to fill a full reply. Once
 * it holds RTNL it checks only that the device is still registered. A move to
 * another netns (__dev_change_net_namespace()) runs under RTNL and leaves
 * reg_state at NETREG_REGISTERED, so a request that found the device and then
 * slept on RTNL for the length of a move fills its reply from the device in
 * its new netns. Before that commit the lookup and the fill shared one RTNL
 * hold.
 *
 * The program runs in netns A and creates a second netns B. Threads:
 *  - main, the mover: moves the dummy link nlnetns0 from A to B and back, in
 *    a loop. Each move passes IFLA_NEW_IFINDEX, so the device has ifindex X
 *    whenever it is in A and X + 1000 whenever it is in B.
 *  - flooders (-f): each has its own socket in A, sends a full RTM_GETLINK
 *    for ifindex X, and reads the answer before it sends the next request.
 *
 * Violation: an RTM_NEWLINK reply whose ifi_index is not X. Every request
 * asks netns A for ifindex X, and the device carries another ifindex only
 * while it is in B, so such a reply was filled from the device in B.
 *
 * Why a correct kernel cannot produce this: listing a device in a netns,
 * unlisting it and changing its ifindex all happen under RTNL. When the
 * lookup and the fill share one RTNL hold, a device found in A under
 * ifindex X is still in A with ifindex X when the reply is filled, and a
 * request that arrives while the device is in B finds nothing and gets
 * -ENODEV. The private namespaces mean nothing else creates or moves links.
 * -ENODEV answers are expected on every kernel and are only counted.
 *
 * Build: cc -O2 -Wall -Wextra -pthread -o nlnetns nlnetns.c
 * Run:   unshare -Urn ./nlnetns [-t SECONDS] [-f FLOODERS]
 * Exit:  0 no violations, 1 violations, 125 the run gave no verdict (usage,
 *        setup or netlink failure, or an answer that did not arrive in
 *        time), so "git bisect run" skips that commit.
 */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <linux/if_link.h>
#include <linux/netlink.h>
#include <linux/rtnetlink.h>
#include <net/if.h>
#include <pthread.h>
#include <sched.h>
#include <stdatomic.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/time.h>
#include <sys/utsname.h>
#include <time.h>
#include <unistd.h>

#define DEV "nlnetns0"
#define PEER_OFFSET 1000 /* ifindex in B minus ifindex in A */
#define SKIP 125         /* exit status: no verdict; "git bisect run" skips the commit */

static int ifindex; /* X: the device's ifindex while it is in A */
static atomic_int stop;
static atomic_ulong requests, enodev, foreign;

static void die(const char *what)
{
	fprintf(stderr, "nlnetns: %s: %s\n", what, strerror(errno));
	exit(SKIP);
}

/* A NETLINK_ROUTE socket in the calling thread's current netns. */
static int nlsock(void)
{
	int fd = socket(AF_NETLINK, SOCK_RAW | SOCK_CLOEXEC, NETLINK_ROUTE);
	struct timeval tv = { 10, 0 };
	struct sockaddr_nl sa = { .nl_family = AF_NETLINK };

	if (fd < 0)
		die("socket");
	setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv));
	if (bind(fd, (void *)&sa, sizeof(sa)))
		die("bind");
	return fd;
}

static int netns_fd(void)
{
	int fd = open("/proc/thread-self/ns/net", O_RDONLY | O_CLOEXEC);

	if (fd < 0)
		die("open /proc/thread-self/ns/net");
	return fd;
}

/* Send one rtnetlink request: ifinfomsg for ifindex, then optional attributes. */
static void request(int fd, int type, int flags, unsigned seq, int idx,
		    const void *attrs, int alen)
{
	struct { struct nlmsghdr h; struct ifinfomsg i; char a[64]; } m = {0};

	m.h.nlmsg_type = type;
	m.h.nlmsg_flags = NLM_F_REQUEST | flags;
	m.h.nlmsg_seq = seq;
	m.i.ifi_index = idx;
	if (alen)
		memcpy(m.a, attrs, alen);
	m.h.nlmsg_len = NLMSG_LENGTH(sizeof(m.i)) + alen;
	if (send(fd, &m, m.h.nlmsg_len, 0) < 0)
		die("send");
}

/* Wait for the ack of a request on fd. */
static void wait_ack(int fd, const char *what)
{
	char buf[4096];
	struct nlmsghdr *h = (void *)buf;

	if (recv(fd, buf, sizeof(buf), 0) < 0)
		die(what);
	if (h->nlmsg_type != NLMSG_ERROR || ((struct nlmsgerr *)NLMSG_DATA(h))->error) {
		errno = h->nlmsg_type == NLMSG_ERROR ? -((struct nlmsgerr *)NLMSG_DATA(h))->error : EPROTO;
		die(what);
	}
}

/*
 * Move the device, known as ifindex idx in the netns of socket fd, to the
 * netns behind ns, where it gets ifindex new_idx. The ack arrives after the
 * move is complete.
 */
static void move(int fd, int idx, int ns, int new_idx)
{
	struct { struct rtattr n; int ns; struct rtattr i; int idx; } a = {
		{ RTA_LENGTH(sizeof(int)), IFLA_NET_NS_FD }, ns,
		{ RTA_LENGTH(sizeof(int)), IFLA_NEW_IFINDEX }, new_idx };

	request(fd, RTM_SETLINK, NLM_F_ACK, 0, idx, &a, sizeof(a));
	wait_ack(fd, "move");
}

/*
 * Requester: asks netns A for ifindex X with a full RTM_GETLINK (no
 * IFLA_EXT_MASK, so not RTEXT_FILTER_NAME_ONLY) and applies the oracle from
 * the header comment to the answer. The socket has no group membership and
 * one request outstanding, so the next message on it is that answer.
 */
static void *flooder(void *arg)
{
	char buf[1 << 15];
	struct nlmsghdr *h = (void *)buf;
	unsigned seq = 0;
	int fd = nlsock();

	(void)arg;
	while (!atomic_load(&stop)) {
		int n;

		request(fd, RTM_GETLINK, 0, ++seq, ifindex, NULL, 0);
		n = recv(fd, buf, sizeof(buf), 0);
		if (n < 0)
			die("recv GETLINK answer");
		if (!NLMSG_OK(h, n) || h->nlmsg_seq != seq) {
			errno = EPROTO;
			die("GETLINK answer");
		}
		atomic_fetch_add(&requests, 1);

		if (h->nlmsg_type == NLMSG_ERROR) {
			errno = -((struct nlmsgerr *)NLMSG_DATA(h))->error;
			if (errno != ENODEV)
				die("GETLINK");
			atomic_fetch_add(&enodev, 1);
		} else if (h->nlmsg_type == RTM_NEWLINK) {
			int got = ((struct ifinfomsg *)NLMSG_DATA(h))->ifi_index;

			if (got != ifindex && atomic_fetch_add(&foreign, 1) < 5)
				printf("GETLINK for ifindex %d answered with ifindex %d (the device in the other netns)\n",
				       ifindex, got);
		} else {
			errno = EPROTO;
			die("GETLINK answer type");
		}
	}
	close(fd);
	return NULL;
}

static double since(struct timespec *t)
{
	struct timespec now;

	clock_gettime(CLOCK_MONOTONIC, &now);
	return (now.tv_sec - t->tv_sec) * 1e3 + (now.tv_nsec - t->tv_nsec) / 1e6;
}

int main(int argc, char **argv)
{
	int opt, nflood = 4, seconds = 30, moves = 0;
	int ns_a, ns_b, ctl_a, ctl_b;
	struct timespec start;
	struct utsname u;
	pthread_t *fl;

	while ((opt = getopt(argc, argv, "t:f:")) != -1) {
		if (opt == 't') seconds = atoi(optarg);
		else if (opt == 'f') nflood = atoi(optarg);
		else { fprintf(stderr, "usage: %s [-t SECONDS] [-f FLOODERS]\n", argv[0]); return SKIP; }
	}
	if (nflood < 1)
		nflood = 1;

	/*
	 * Create netns B and return to A. A socket stays in the netns it was
	 * created in, so ctl_b is opened while this thread is in B. This runs
	 * before any thread exists, so every thread starts in A.
	 */
	ns_a = netns_fd();
	if (unshare(CLONE_NEWNET))
		die("unshare(CLONE_NEWNET)");
	ns_b = netns_fd();
	ctl_b = nlsock();
	if (setns(ns_a, CLONE_NEWNET))
		die("setns back to the first netns");
	ctl_a = nlsock();

	/* Create the dummy link in A and find its index there. */
	{
		struct { struct rtattr n; char name[12]; struct rtattr li; struct rtattr k; char kind[8]; } a = {
			{ RTA_LENGTH(sizeof(DEV)), IFLA_IFNAME }, DEV,
			{ RTA_LENGTH(RTA_LENGTH(6)), IFLA_LINKINFO | NLA_F_NESTED },
			{ RTA_LENGTH(6), IFLA_INFO_KIND }, "dummy" };

		request(ctl_a, RTM_NEWLINK, NLM_F_ACK | NLM_F_CREATE | NLM_F_EXCL, 0, 0, &a, sizeof(a));
		wait_ack(ctl_a, "create " DEV);
	}
	if (!(ifindex = if_nametoindex(DEV)))
		die("if_nametoindex");

	if (!(fl = calloc(nflood, sizeof(*fl))))
		die("calloc");
	for (int i = 0; i < nflood; i++)
		if ((errno = pthread_create(&fl[i], NULL, flooder, NULL)))
			die("pthread_create");

	clock_gettime(CLOCK_MONOTONIC, &start);
	while (since(&start) < seconds * 1e3) {
		move(ctl_a, ifindex, ns_b, ifindex + PEER_OFFSET);
		move(ctl_b, ifindex + PEER_OFFSET, ns_a, ifindex);
		moves += 2;
	}

	/* The device is back in A. Every flooder request gets an answer, so the joins end. */
	atomic_store(&stop, 1);
	for (int i = 0; i < nflood; i++)
		pthread_join(fl[i], NULL);
	request(ctl_a, RTM_DELLINK, NLM_F_ACK, 0, ifindex, NULL, 0);
	wait_ack(ctl_a, "delete " DEV);
	free(fl);

	uname(&u);
	printf("%s: %d moves, %lu requests (%lu ENODEV), %lu violations\n", u.release, moves,
	       atomic_load(&requests), atomic_load(&enodev), atomic_load(&foreign));
	return atomic_load(&foreign) ? 1 : 0;
}
