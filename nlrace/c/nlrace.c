// SPDX-License-Identifier: GPL-2.0
/*
 * nlrace: can the RTM_NEWLINK notification of a carrier change reach a
 * NETLINK_ROUTE socket before an RTM_GETLINK reply filled before that change?
 *
 * Since e896e5c0734b ("rtnetlink: do not acquire RTNL in rtnl_getlink() with
 * RTEXT_FILTER_NAME_ONLY", v7.2), rtnl_getlink() fills a full reply under
 * RTNL, calls rtnl_unlock(), and only then calls rtnl_unicast(). A carrier
 * change that takes RTNL in that window has its notification (linkwatch,
 * netif_state_change(), rtmsg_ifinfo(), rtnl_notify()) queued on the socket
 * first, so the older reply arrives last. A client that applies messages in
 * arrival order then keeps the old carrier. Before that commit, the fill and
 * the unicast happened under one RTNL hold.
 *
 * One socket S joins RTNLGRP_LINK and also sends the GETLINK requests, so
 * replies and notifications share one receive queue. Threads:
 *  - main, the carrier toggler: each round sets IFLA_CARRIER on the dummy
 *    link nlrace0 to the opposite value, using a socket of its own, keeps
 *    the flooders running until S has the notification of the new value
 *    (flooding stops after a spin limit, and the run stops if the
 *    notification is still missing 5 s later), waits up to 5 s for every
 *    reply, then applies the oracle.
 *  - flooders (-f): the requesters. They send RTM_GETLINK for nlrace0 on S,
 *    with at most about -f requests in flight. A request is counted in flight
 *    before it is sent, and is not sent once flooding has stopped, so the
 *    toggler's wait covers every request of the round.
 *  - receiver, the observer: it reads S and records whether the last
 *    RTM_NEWLINK of the round was a reply or a notification, and its carrier.
 *
 * Violation: a round counts as a violation when all of these hold:
 *  - the last message S received was a GETLINK reply;
 *  - that reply carries a carrier different from the value just set;
 *  - S had already received a notification that carries the value just set;
 *  - a fresh GETLINK on another socket confirms that value is current.
 *
 * Why a correct kernel cannot produce this: the change and its notification
 * both run under RTNL. The linkwatch work sends the notification, or
 * linkwatch_sync_dev() sends it at the start of a later rtnl_getlink(),
 * before that request fills its reply. So a reply that carries the old value
 * was filled before the change. Under one RTNL hold it is also queued before
 * the change, ahead of the notification, so it cannot be the last message.
 * The confirming read rules out a change after the round. This rests on
 * three assumptions:
 *  - only messages for nlrace0's ifindex count; the receiver ignores
 *    RTM_NEWLINK for any other link;
 *  - a round ends only after S has the notification of the value just set,
 *    so no round can take an earlier round's queued notification as its own;
 *    if it does not arrive, the run stops instead of starting another round;
 *  - the private network namespace means nothing else sends link
 *    notifications for nlrace0 or changes its carrier.
 *
 * A stale reply counts only when it is the last message of its round. A
 * fresher reply that arrives after it hides it, so the count is a lower
 * bound. With "-f 0" no reply is ever received and the count is 0 on any
 * kernel; that run checks only that the toggler and receiver work.
 *
 * Build: cc -O2 -Wall -Wextra -pthread -o nlrace nlrace.c
 * Run:   unshare -Urn ./nlrace [-t SECONDS] [-f FLOODERS]
 * Exit:  0 no violations, 1 violations, 125 the run gave no verdict (usage,
 *        setup or netlink failure, ENOBUFS, or a notification or reply that
 *        did not arrive in time), so "git bisect run" skips that commit.
 *        unshare itself exits 1 when it cannot create the namespaces, so a
 *        bisect script must check unshare separately (see README.md).
 */
#define _GNU_SOURCE
#include <errno.h>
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

#define DEV "nlrace0"
#define SKIP 125 /* exit status: no verdict; "git bisect run" skips the commit */

static int nflood = 2, seconds = 30, ifindex;
static int sub;                    /* subscriber socket S */
static atomic_int flooding, inflight, stop;
static atomic_uint seqno = 1;
/*
 * State of S for the current round, written by the receiver thread under mu.
 * The toggler also polls saw_notif without the lock.
 */
static pthread_mutex_t mu = PTHREAD_MUTEX_INITIALIZER;
static int last_reply = -1, last_carrier = -1;
static atomic_int saw_notif[2];
static unsigned last_seq;

static void die(const char *what)
{
	fprintf(stderr, "nlrace: %s: %s\n", what, strerror(errno));
	exit(SKIP);
}

/* Next flooder seq. Never 0, which marks a notification. */
static unsigned next_seq(void)
{
	unsigned s;

	while ((s = atomic_fetch_add(&seqno, 1)) == 0)
		;
	return s;
}

static int nlsock(int group)
{
	int fd = socket(AF_NETLINK, SOCK_RAW | SOCK_CLOEXEC, NETLINK_ROUTE);
	int big = 1 << 24;
	struct timeval tv = { 2, 0 };
	struct sockaddr_nl sa = { .nl_family = AF_NETLINK };

	if (fd < 0)
		die("socket");
	setsockopt(fd, SOL_SOCKET, SO_RCVBUFFORCE, &big, sizeof(big));
	setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv));
	if (bind(fd, (void *)&sa, sizeof(sa)))
		die("bind");
	if (group && setsockopt(fd, SOL_NETLINK, NETLINK_ADD_MEMBERSHIP, &group, sizeof(group)))
		die("join group");
	return fd;
}

/* Send one rtnetlink request: ifinfomsg for ifindex, then optional attributes. */
static void request(int fd, int type, int flags, unsigned seq, int idx,
		    unsigned ifi_flags, unsigned ifi_change, const void *attrs, int alen)
{
	struct { struct nlmsghdr h; struct ifinfomsg i; char a[128]; } m = {0};

	m.h.nlmsg_type = type;
	m.h.nlmsg_flags = NLM_F_REQUEST | flags;
	m.h.nlmsg_seq = seq;
	m.i.ifi_index = idx;
	m.i.ifi_flags = ifi_flags;
	m.i.ifi_change = ifi_change;
	if (alen)
		memcpy(m.a, attrs, alen);
	m.h.nlmsg_len = NLMSG_LENGTH(sizeof(m.i)) + alen;
	if (send(fd, &m, m.h.nlmsg_len, 0) < 0)
		die("send");
}

/* Carrier in an RTM_NEWLINK message, or -1 if it has none. */
static int carrier_of(struct nlmsghdr *h)
{
	struct ifinfomsg *i = NLMSG_DATA(h);
	struct rtattr *a = IFLA_RTA(i);
	int len = IFLA_PAYLOAD(h);

	for (; RTA_OK(a, len); a = RTA_NEXT(a, len))
		if (a->rta_type == IFLA_CARRIER)
			return *(unsigned char *)RTA_DATA(a);
	return -1;
}

/* Wait for the ack of a request on fd. */
static void wait_ack(int fd)
{
	char buf[4096];
	struct nlmsghdr *h = (void *)buf;

	if (recv(fd, buf, sizeof(buf), 0) < 0)
		die("recv ack");
	if (h->nlmsg_type != NLMSG_ERROR || ((struct nlmsgerr *)NLMSG_DATA(h))->error) {
		errno = h->nlmsg_type == NLMSG_ERROR ? -((struct nlmsgerr *)NLMSG_DATA(h))->error : EPROTO;
		die("netlink ack");
	}
}

static void set_carrier(int fd, int on)
{
	struct { struct rtattr a; unsigned char v; char pad[3]; } c = {
		{ RTA_LENGTH(1), IFLA_CARRIER }, on, {0} };

	request(fd, RTM_NEWLINK, NLM_F_ACK, 0, ifindex, 0, 0, &c, sizeof(c));
	wait_ack(fd);
}

/* The current carrier, read by a GETLINK on a socket that has no other traffic. */
static int true_carrier(int fd)
{
	char buf[8192];
	struct nlmsghdr *h = (void *)buf;

	request(fd, RTM_GETLINK, 0, 1, ifindex, 0, 0, NULL, 0);
	if (recv(fd, buf, sizeof(buf), 0) < 0)
		die("recv truth");
	return h->nlmsg_type == RTM_NEWLINK ? carrier_of(h) : -1;
}

/*
 * Observer: reads S and remembers the kind and carrier of the last RTM_NEWLINK
 * for nlrace0 of the round. A reply, or an NLMSG_ERROR for a flooder request,
 * also completes one in-flight request.
 */
static void *receiver(void *arg)
{
	static char buf[1 << 16];

	(void)arg;
	while (!atomic_load(&stop)) {
		int n = recv(sub, buf, sizeof(buf), 0);

		if (n < 0) {
			if (errno == EAGAIN || errno == EINTR)
				continue;
			die("recv subscriber");
		}
		pthread_mutex_lock(&mu);
		for (struct nlmsghdr *h = (void *)buf; NLMSG_OK(h, n); h = NLMSG_NEXT(h, n)) {
			int c;

			if (h->nlmsg_type == NLMSG_ERROR && h->nlmsg_seq != 0) {
				fprintf(stderr, "nlrace: GETLINK seq=%u failed: %s\n", h->nlmsg_seq,
					strerror(-((struct nlmsgerr *)NLMSG_DATA(h))->error));
				atomic_fetch_sub(&inflight, 1);
				continue;
			}
			if (h->nlmsg_type != RTM_NEWLINK ||
			    ((struct ifinfomsg *)NLMSG_DATA(h))->ifi_index != ifindex ||
			    (c = carrier_of(h)) < 0)
				continue;
			/* Notifications carry seq 0; flooder requests start at 1. */
			last_reply = h->nlmsg_seq != 0;
			last_seq = h->nlmsg_seq;
			last_carrier = c;
			if (!last_reply)
				atomic_store(&saw_notif[c & 1], 1);
			else
				atomic_fetch_sub(&inflight, 1);
		}
		pthread_mutex_unlock(&mu);
	}
	return NULL;
}

/*
 * Requester: while flooding is set, sends GETLINK by ifindex on S whenever
 * fewer than nflood requests are in flight. The check and the increment are
 * not atomic together, so a few more can be in flight. flooding is read again
 * after the increment: the toggler clears flooding before it reads inflight,
 * so either it waits for this request or the request is not sent.
 */
static void *flooder(void *arg)
{
	(void)arg;
	while (!atomic_load(&stop)) {
		if (!atomic_load(&flooding) || atomic_load(&inflight) >= nflood) {
			sched_yield();
			continue;
		}
		atomic_fetch_add(&inflight, 1);
		if (!atomic_load(&flooding)) {
			atomic_fetch_sub(&inflight, 1);
			continue;
		}
		request(sub, RTM_GETLINK, 0, next_seq(), ifindex, 0, 0, NULL, 0);
	}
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
	int opt, ctl, tru, rounds = 0, bad = 0;
	struct timespec start;
	pthread_t rx, *fl;
	struct utsname u;

	while ((opt = getopt(argc, argv, "t:f:")) != -1) {
		if (opt == 't') seconds = atoi(optarg);
		else if (opt == 'f') nflood = atoi(optarg);
		else { fprintf(stderr, "usage: %s [-t SECONDS] [-f FLOODERS]\n", argv[0]); return SKIP; }
	}

	/* Create and raise the dummy link, then find its index. */
	ctl = nlsock(0);
	tru = nlsock(0);
	{
		struct { struct rtattr n; char name[8]; struct rtattr li; struct rtattr k; char kind[8]; } a = {
			{ RTA_LENGTH(sizeof(DEV)), IFLA_IFNAME }, DEV,
			{ RTA_LENGTH(RTA_LENGTH(6)), IFLA_LINKINFO | NLA_F_NESTED },
			{ RTA_LENGTH(6), IFLA_INFO_KIND }, "dummy" };

		request(ctl, RTM_NEWLINK, NLM_F_ACK | NLM_F_CREATE | NLM_F_EXCL, 0, 0, 0, 0, &a, sizeof(a));
		wait_ack(ctl);
	}
	if (!(ifindex = if_nametoindex(DEV)))
		die("if_nametoindex");
	/* Linkwatch sends a carrier notification only for a link that is up. */
	request(ctl, RTM_NEWLINK, NLM_F_ACK, 0, ifindex, IFF_UP, IFF_UP, NULL, 0);
	wait_ack(ctl);

	sub = nlsock(RTNLGRP_LINK);
	if (nflood < 0)
		nflood = 0;
	if (!(fl = calloc(nflood + 1, sizeof(*fl))))
		die("calloc");
	if ((errno = pthread_create(&rx, NULL, receiver, NULL)))
		die("pthread_create");
	for (int i = 0; i < nflood; i++)
		if ((errno = pthread_create(&fl[i], NULL, flooder, NULL)))
			die("pthread_create");

	clock_gettime(CLOCK_MONOTONIC, &start);
	while (since(&start) < seconds * 1e3) {
		int suspect, want = rounds & 1, carrier_seen;
		unsigned seq_seen;
		struct timespec drain;

		pthread_mutex_lock(&mu);
		last_reply = last_carrier = -1;
		atomic_store(&saw_notif[0], 0);
		atomic_store(&saw_notif[1], 0);
		pthread_mutex_unlock(&mu);

		atomic_store(&flooding, 1);
		set_carrier(ctl, want);

		/*
		 * The ack does not wait for the notification: linkwatch sends it
		 * later, or a flooder request sends it through
		 * linkwatch_sync_dev(). Keep flooding until S has it. A round
		 * must not end without it, or a later round could take it as
		 * its own.
		 */
		for (int spin = 0; spin < 1000000 && !atomic_load(&saw_notif[want]); spin++)
			sched_yield();
		atomic_store(&flooding, 0);

		/*
		 * Without flooders linkwatch sends the notification on its own
		 * schedule, which can be about a second later, so wait for it
		 * with a time bound.
		 */
		clock_gettime(CLOCK_MONOTONIC, &drain);
		while (!atomic_load(&saw_notif[want])) {
			if (since(&drain) > 5e3) {
				fprintf(stderr, "nlrace: round %d: no notification of carrier=%d after 5 s\n",
					rounds, want);
				exit(SKIP);
			}
			sched_yield();
		}

		/* Wait for all replies. */
		clock_gettime(CLOCK_MONOTONIC, &drain);
		while (atomic_load(&inflight) > 0) {
			if (since(&drain) > 5e3) {
				fprintf(stderr, "nlrace: round %d: %d GETLINK replies missing after 5 s\n",
					rounds, atomic_load(&inflight));
				exit(SKIP);
			}
			sched_yield();
		}

		/* The oracle from the header comment. */
		pthread_mutex_lock(&mu);
		suspect = last_reply == 1 && last_carrier != want && atomic_load(&saw_notif[want]);
		seq_seen = last_seq;
		carrier_seen = last_carrier;
		pthread_mutex_unlock(&mu);
		if (suspect && true_carrier(tru) == want && ++bad <= 5)
			printf("round %d: notification carrier=%d, then reply seq=%u carrier=%d (stale)\n",
			       rounds, want, seq_seen, carrier_seen);
		rounds++;
	}

	atomic_store(&stop, 1);
	for (int i = 0; i < nflood; i++)
		pthread_join(fl[i], NULL);
	request(ctl, RTM_DELLINK, NLM_F_ACK, 0, ifindex, 0, 0, NULL, 0);
	wait_ack(ctl);
	/* The RTM_DELLINK notification on S wakes the receiver, which then sees stop. */
	pthread_join(rx, NULL);
	free(fl);
	uname(&u);
	printf("%s: %d rounds, %d violations\n", u.release, rounds, bad);
	return bad ? 1 : 0;
}
