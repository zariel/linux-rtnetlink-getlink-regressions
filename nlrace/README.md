# nlrace

Two implementations of the same check: does a NETLINK_ROUTE socket subscribed to RTNLGRP_LINK
ever receive a stale RTM_GETLINK reply after the RTM_NEWLINK notification of a later carrier
change (regression since e896e5c0734b, v7.2: reply unicast after RTNL unlock)?

- `c/nlrace.c`: reproducer, see `c/README.md`. Needs only a C compiler and `unshare -Urn`.
- `c/nlnetns.c`: reproducer for the second bug (a full RTM_GETLINK racing a netns move), same needs.
- `go/`: the Go version (`go build`, `go test`), same method.
- `go-netns/`: the Go version with two more modes, `-mode dump` (a control: dumps were never
  ordered) and `-mode netns` (a full RTM_GETLINK racing a netns move of the device).
