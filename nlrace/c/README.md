# nlrace

Checks that a NETLINK_ROUTE socket on RTNLGRP_LINK never queues a stale RTM_GETLINK reply after
the RTM_NEWLINK notification of a later carrier change (e896e5c0734b, v7.2: unicast after unlock).

    cc -O2 -Wall -Wextra -pthread -o nlrace nlrace.c
    unshare -Urn ./nlrace -t 60 -f 2

`-t` is the run time in seconds (default 30) and `-f` the number of flooder threads (default 2).
It makes a dummy link `nlrace0`, toggles IFLA_CARRIER while flooder threads send GETLINK on the
subscribed socket, and prints the first five violations and a summary.

More flooders do not make the oracle stronger: only the last message of a round is judged, so a
fresh reply that completes later can mask a stale one at the end of the round. `-f 0` sends no
GETLINK at all, so it reports 0 on any kernel; it is a liveness check of the toggler and the
receiver, not a control for the oracle.

Exit status: 0 no violations, 1 violations, 125 no verdict (a usage error, a setup or netlink
failure such as EPERM, a missing dummy module or ENOBUFS, or a notification or reply that did not
arrive in time), so `git bisect run` skips that commit. `unshare` itself exits 1 when it cannot
create the namespaces, which bisect would read as a bad commit, so check it separately:

    #!/bin/sh
    unshare -Urn true || exit 125
    exec unshare -Urn ./nlrace -t 60 -f 2

# nlnetns

Checks that a full RTM_GETLINK for an ifindex in one netns is never answered with the device as
it is in another netns (e896e5c0734b, v7.2: lookup under RCU before RTNL is taken).

    cc -O2 -Wall -Wextra -pthread -o nlnetns nlnetns.c
    unshare -Urn ./nlnetns -t 30 -f 4

`-t` is the run time in seconds (default 30) and `-f` the number of flooder threads (default 4).
It makes a second netns and a dummy link `nlnetns0`, moves the link between the two with a
different ifindex in each, and has each flooder send GETLINK for the first ifindex on its own
socket. A reply that carries the other ifindex is a violation; `-ENODEV` answers are expected
while the link is away. It prints the first five violations and a summary.

Exit status: 0 no violations, 1 violations, 125 no verdict, as for nlrace.
