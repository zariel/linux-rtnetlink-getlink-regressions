// SPDX-License-Identifier: GPL-2.0

// Command nlrace tests two defects in the RTNL avoidance of rtnl_getlink in
// net/core/rtnetlink.c. This copy adds the dump and netns modes to the
// getlink reproducer in ../go.
//
// -mode getlink (the ordering bug): since e896e5c0734b ("rtnetlink: do not
// acquire RTNL in rtnl_getlink() with RTEXT_FILTER_NAME_ONLY", v7.2),
// rtnl_getlink fills a full reply under RTNL, calls rtnl_unlock, and only
// then calls rtnl_unicast. A change that takes RTNL in that window queues its
// notification (rtmsg_ifinfo, rtnl_notify) first, so the older reply arrives
// last. Each iteration sets the link down and up again (IFLA_CARRIER on a
// dummy, or IFF_UP with -toggle updown) while -flooders goroutines send
// GETLINK by ifindex on the subscribed socket; stale is the oracle.
// -flooders 0 is the control and reports 0 on any kernel.
//
// -mode dump is a control with the same oracle. The flooders send
// NLM_F_DUMP requests instead. netlink_dump queues each dump skb after
// cb->dump returns and, where rtnl_dumpit takes RTNL, after it drops it, so
// dump entries are not ordered against notifications. A nonzero count is
// expected on kernels before and after the series alike, and shows that the
// oracle detects an unordered reply.
//
// -mode netns (the netns bug): a full GETLINK looks the device up under RCU
// (dev_get_by_index_rcu or rtnl_dev_get_rcu on tgt_net), then takes RTNL and
// checks only netif_is_alive. __dev_change_net_namespace keeps reg_state at
// NETREG_REGISTERED and nothing rechecks dev_net(dev), so a request can be
// answered with the device as it is in another netns. The mover moves the
// device between this netns and a peer and gives it a different ifindex in
// each; flooders send GETLINK by name; foreign is the oracle.
//
//	unshare -Urn ./nlrace -create [-mode M] [-flooders N] [-n N | -duration D] [-json]
//
// The exit status is 2 for bad flags, 1 for a run error and 0 otherwise,
// whatever the count.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

// peerOffset separates the device's ifindex in the peer netns from its
// ifindex in the original one.
const peerOffset = 1000

type options struct {
	dev        string
	mode       string
	create     bool
	toggle     string
	flooders   int
	iterations int
	duration   time.Duration
	json       bool
}

type report struct {
	Kernel         string    `json:"kernel"`
	Iterations     int       `json:"iterations"`
	Violations     int       `json:"violations"`
	Rate           float64   `json:"rate"`
	FirstViolation []message `json:"first_violation"`
	Dev            string    `json:"dev"`
	Flooders       int       `json:"flooders"`
	Toggle         string    `json:"toggle"`
	Mode           string    `json:"mode"`
}

func run(ctx context.Context, cfg options, result *report) (err error) {
	var uts syscall.Utsname
	if err := syscall.Uname(&uts); err != nil {
		return fmt.Errorf("uname: %w", err)
	}
	release := make([]byte, len(uts.Release))
	for i, c := range uts.Release {
		release[i] = byte(c)
	}
	*result = report{
		Kernel:   string(bytes.TrimRight(release, "\x00")),
		Dev:      cfg.dev,
		Flooders: cfg.flooders,
		Toggle:   cfg.toggle,
		Mode:     cfg.mode,
	}

	var peer *peerNetns
	if cfg.mode == "netns" {
		result.Toggle = "move"
		if peer, err = openPeer(); err != nil {
			return err
		}
		defer peer.close()
	}

	fd, err := openRoute(0, requestTimeout)
	if err != nil {
		return fmt.Errorf("open control socket: %w", err)
	}
	defer syscall.Close(fd)
	control := route{fd: fd}
	device := nameAttr(cfg.dev)
	var index int32
	// away is set while the device is in the peer netns at ifindex index+peerOffset.
	var away bool

	if cfg.create {
		kind := attr(syscall.IFLA_LINKINFO|nlaNested, attr(iflaInfoKind, []byte("dummy\x00")))
		if _, err := control.request(syscall.RTM_NEWLINK, syscall.NLM_F_ACK|syscall.NLM_F_CREATE|syscall.NLM_F_EXCL, 0, 0, 0, device, kind); err != nil {
			return fmt.Errorf("create dummy %s: %w", cfg.dev, err)
		}
		defer func() {
			var attrs [][]byte
			if index == 0 {
				attrs = append(attrs, device)
			}
			owner := &control
			if away {
				owner = &peer.route
				index += peerOffset
			}
			if _, deleteErr := owner.request(syscall.RTM_DELLINK, syscall.NLM_F_ACK, index, 0, 0, attrs...); deleteErr != nil {
				err = errors.Join(err, fmt.Errorf("delete dummy %s: %w", cfg.dev, deleteErr))
			}
		}()
	}

	info, err := control.request(syscall.RTM_GETLINK, 0, 0, 0, 0, device)
	if err != nil {
		return fmt.Errorf("lookup %s: %w", cfg.dev, err)
	}
	if info.index <= 0 || info.name != cfg.dev {
		return fmt.Errorf("invalid link reply for %s", cfg.dev)
	}
	index = info.index
	if cfg.create {
		if err := control.setUp(index, true); err != nil {
			return fmt.Errorf("bring up %s: %w", cfg.dev, err)
		}
	}

	fd, err = openRoute(0, requestTimeout)
	if err != nil {
		return fmt.Errorf("open truth socket: %w", err)
	}
	defer syscall.Close(fd)
	// truth is the oracle's separate read path: a socket with no multicast
	// membership and no other traffic.
	truth := route{fd: fd}
	set := control.setCarrier
	switch {
	case cfg.mode == "netns":
		set = func(index int32, home bool) error {
			// Distinct ifindexes on each side let a reply show where
			// the device was when the kernel filled it.
			var err error
			if home {
				err = peer.route.move(index+peerOffset, peer.home, index)
			} else {
				err = control.move(index, peer.peer, index+peerOffset)
			}
			if err == nil {
				away = !home
			}
			return err
		}
	case cfg.toggle == "updown":
		set = control.setUp
	}
	peerLink := -1
	if peer != nil {
		peerLink = peer.link
	}
	return measure(ctx, cfg, index, set, &truth, result, peerLink)
}

func main() {
	var cfg options
	flag.StringVar(&cfg.dev, "dev", "nlrace0", "target interface name")
	flag.BoolVar(&cfg.create, "create", false, "create and delete a dummy interface")
	flag.StringVar(&cfg.mode, "mode", "getlink", "request mode: getlink, dump (NLM_F_DUMP control) or netns (GETLINK by name while moving the device between netns)")
	flag.StringVar(&cfg.toggle, "toggle", "carrier", "toggle mode: carrier or updown")
	flag.IntVar(&cfg.flooders, "flooders", 4, "concurrent GETLINK senders")
	flag.IntVar(&cfg.iterations, "n", 100000, "number of iterations")
	flag.DurationVar(&cfg.duration, "duration", 0, "run for this duration instead of an iteration count")
	flag.BoolVar(&cfg.json, "json", false, "write one JSON result to stdout")
	flag.Parse()

	if flag.NArg() != 0 || cfg.dev == "" || len(cfg.dev) >= syscall.IFNAMSIZ || strings.ContainsRune(cfg.dev, 0) ||
		(cfg.toggle != "carrier" && cfg.toggle != "updown") ||
		(cfg.mode != "getlink" && cfg.mode != "dump" && cfg.mode != "netns") ||
		cfg.flooders < 0 || uint64(cfg.flooders) > math.MaxUint32 ||
		cfg.duration < 0 || (cfg.duration == 0 && cfg.iterations < 1) {
		flag.Usage()
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var result report
	err := run(ctx, cfg, &result)
	if err == nil {
		if cfg.json {
			err = json.NewEncoder(os.Stdout).Encode(result)
		} else {
			_, err = fmt.Printf("%s %s (%s, %s, %d flooders): %d violations in %d iterations (%.6f%%)\n",
				result.Kernel, result.Dev, result.Mode, result.Toggle, result.Flooders, result.Violations, result.Iterations, 100*result.Rate)
			if err == nil && result.FirstViolation != nil {
				_, err = fmt.Fprintln(os.Stdout, "First violation:")
				if err == nil {
					err = json.NewEncoder(os.Stdout).Encode(result.FirstViolation)
				}
			}
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "nlrace:", err)
		os.Exit(1)
	}
}
