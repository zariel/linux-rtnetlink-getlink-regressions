// SPDX-License-Identifier: GPL-2.0
package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"os"
	"slices"
	"sync"
	"syscall"
	"time"
)

const (
	traceSize = 6
	jitterUS  = 200 // maximum random down-to-up gap in microseconds
	quiet     = 20 * time.Millisecond
)

type message struct {
	Arrival uint64 `json:"arrival"`
	Time    int64  `json:"t,omitempty"`
	Netns   string `json:"ns,omitempty"`
	Kind    string `json:"kind"`
	Seq     uint32 `json:"seq"`
	Index   int32  `json:"index,omitempty"`
	state
}

// stale is the oracle for the getlink and dump modes. log ends with the last messages for
// the target link that the subscribed socket received in an iteration, and
// truth comes from a GETLINK on a separate socket, read after every flooder
// request was answered and the socket stayed quiet. A violation is a last
// message whose carrier or operstate differs from truth.
//
// With -toggle carrier, a correct kernel cannot produce one. The carrier
// change, the linkwatch work that applies it and sends its notification
// (netif_state_change, rtmsg_ifinfo, rtnl_notify), and the fill of every
// full GETLINK reply all run under RTNL. rtnl_getlink also calls
// linkwatch_sync_dev before the fill, which sends any notification still
// pending. A reply filled after the last change therefore carries the final
// state. A reply filled before it is queued ahead of that change's
// notification if rtnl_unicast runs in the same RTNL hold, as it did before
// e896e5c0734b. Since then rtnl_unicast runs after rtnl_unlock, so the older
// reply can arrive last.
//
// The last notification is sent after linkwatch last ran, so it carries the
// final state. If the truth read's own linkwatch_sync_dev sends it,
// compare sees new traffic and reads again. The no-flood control
// (-flooders 0) tests this half of the argument: with no replies the count
// must be 0 on any kernel.
func stale(log []message, truth state) bool {
	if len(log) == 0 {
		return false
	}
	last := log[len(log)-1]
	return last.Carrier != truth.Carrier || last.Operstate != truth.Operstate
}

// foreign returns the trace ending at the first GETLINK reply in log that
// describes the device while it was outside this netns, or nil.
//
// In net/core/dev.c, __dev_change_net_namespace runs entirely under RTNL. It
// unlists the device from the old netns, sends RTM_DELLINK there, then sets
// dev_net and dev->ifindex = new_ifindex before listing it in the new netns.
// The mover passes IFLA_NEW_IFINDEX so the device has ifindex home only while
// it is in this netns and a different ifindex while it is in the peer.
//
// rtnl_getlink in net/core/rtnetlink.c looks the device up by name in the
// requester's netns under RCU (rtnl_dev_get_rcu), takes RTNL for a full
// request, checks only that the device is alive (a move leaves reg_state at
// NETREG_REGISTERED) without rechecking dev_net(dev), and fills
// the reply from dev->ifindex. The fill runs under RTNL, so it sees the
// device either wholly before or wholly after a move. A reply whose ifindex
// is not home was therefore filled while the device was in the peer netns.
// When lookup and fill share one RTNL hold, as before RTNL avoidance, the
// device is in this netns for the fill and every reply carries home.
//
// Replies with ifindex home that arrive after the move's RTM_DELLINK, and
// ENODEV errors, do not count: the first is the unordered unicast already
// measured by getlink mode, and the second is the correct answer while the
// device is away. IFLA_LINK_NETNSID is not used, since a dummy has no
// get_link_net and never carries it.
func foreign(log []message, home int32) []message {
	for i, m := range log {
		if m.Kind == "getlink" && m.Index != home {
			return log[max(0, i+1-traceSize) : i+1]
		}
	}
	return nil
}

type flooder struct {
	next  uint64
	reply chan uint32
}

// subscriber owns the socket S. S joins RTNLGRP_LINK and also sends the
// flooders' GETLINK requests, so the kernel queues replies and notifications
// on one receive queue, in the order a client would read them.
type subscriber struct {
	fd      int
	mode    string
	name    string
	index   int32 // target ifindex in this netns
	workers []flooder
	request func(seq uint32) error

	mu           sync.Mutex
	recent       [traceSize]message
	log          []message // netns mode: target messages of the current cycle
	arrivals     uint64
	datagrams    uint64
	lastReceived time.Time
	idleAt       time.Time
	idle         chan struct{}
}

// read is the observer goroutine. It records every message about the target
// link in arrival order, marks a unicast (group 0) message as a reply and a
// multicast one as a notification, and hands each reply to its flooder.
// In dump mode a request completes at NLMSG_DONE or EBUSY, and in netns mode
// recordMove handles the link messages and ENODEV completes a request.
func (s *subscriber) read(ctx context.Context) error {
	var buf [65536]byte
	for ctx.Err() == nil {
		data, group, err := receive(s.fd, buf[:])
		switch err {
		case syscall.EINTR:
			continue
		case syscall.EAGAIN:
			// An empty receive interval rules out a queued backlog.
			s.mu.Lock()
			s.idleAt = time.Now()
			s.mu.Unlock()
			select {
			case s.idle <- struct{}{}:
			default:
			}
			continue
		case nil:
		default:
			return fmt.Errorf("subscriber receive: %w", err)
		}

		s.mu.Lock()
		s.datagrams++
		s.lastReceived = time.Now()
		err = eachPacket(data, func(p packet) error {
			switch p.kind {
			case syscall.NLMSG_OVERRUN:
				return errors.New("subscriber overrun")
			case syscall.NLMSG_DONE:
				if s.mode != "dump" || group != 0 {
					return fmt.Errorf("unexpected NLMSG_DONE for sequence %d", p.seq)
				}
				if err := responseError(p.body); err != nil {
					return fmt.Errorf("GETLINK dump %d: %w", p.seq, err)
				}
				return s.deliver(p.seq)
			case syscall.NLMSG_ERROR:
				err := responseError(p.body)
				switch {
				case s.mode == "dump" && err == syscall.EBUSY:
					// A socket runs one dump at a time; the flooder retries.
					return s.deliver(p.seq)
				case s.mode == "netns" && err == syscall.ENODEV:
					s.record(message{Kind: "enodev", Seq: p.seq})
					return s.deliver(p.seq)
				case err != nil:
					return fmt.Errorf("GETLINK sequence %d: %w", p.seq, err)
				}
				return fmt.Errorf("unexpected GETLINK acknowledgment for sequence %d", p.seq)
			case syscall.RTM_NEWLINK, syscall.RTM_DELLINK:
			default:
				return nil
			}
			info, err := parseLink(p.body)
			if err != nil {
				return err
			}
			if group == 0 && p.seq == 0 {
				return errors.New("unicast link reply has sequence zero")
			}
			if s.mode == "netns" {
				return s.recordMove(p, group, info)
			}
			if info.index != s.index {
				return nil
			}
			if p.kind == syscall.RTM_DELLINK {
				return errors.New("target link was deleted")
			}
			if info.Carrier < 0 || info.Operstate < 0 {
				return errors.New("target message lacks carrier or operstate")
			}

			switch {
			case group != 0:
				s.record(message{Kind: "notification", Seq: p.seq, state: info.state})
				return nil
			case s.mode == "dump":
				if p.flags&syscall.NLM_F_MULTI == 0 {
					return fmt.Errorf("dump entry for sequence %d lacks NLM_F_MULTI", p.seq)
				}
				// The request completes at NLMSG_DONE.
				s.record(message{Kind: "dump", Seq: p.seq, state: info.state})
				return nil
			default:
				s.record(message{Kind: "getlink", Seq: p.seq, state: info.state})
				return s.deliver(p.seq)
			}
		})
		s.mu.Unlock()
		if err != nil {
			return err
		}
	}
	return nil
}

// recordMove records netns-mode traffic. Every unicast NEWLINK on this
// socket answers a flooder's GETLINK by name, whatever device it describes.
func (s *subscriber) recordMove(p packet, group uint32, info link) error {
	if group == 0 {
		if p.kind != syscall.RTM_NEWLINK {
			return fmt.Errorf("unexpected unicast link message type %d", p.kind)
		}
		s.record(message{Kind: "getlink", Netns: "A", Seq: p.seq, Index: info.index, state: info.state})
		return s.deliver(p.seq)
	}
	if info.index != s.index && info.name != s.name {
		return nil
	}
	kind := "notification"
	if p.kind == syscall.RTM_DELLINK {
		kind = "dellink"
	}
	s.record(message{Kind: kind, Netns: "A", Index: info.index, state: info.state})
	return nil
}

// observePeer is the peer-netns observer goroutine. It logs the device's
// RTM_NEWLINK and RTM_DELLINK as seen from inside the peer netns B, an
// observation path independent of the A socket that answers the floods.
// These events bracket the interval in which the device actually resided in
// B. They are evidence for dumpCycle; foreign does not use them.
func (s *subscriber) observePeer(ctx context.Context, fd int) error {
	var buf [65536]byte
	for ctx.Err() == nil {
		data, group, err := receive(fd, buf[:])
		switch err {
		case syscall.EINTR, syscall.EAGAIN:
			continue
		case nil:
		default:
			return fmt.Errorf("peer observer receive: %w", err)
		}
		if err := eachPacket(data, func(p packet) error {
			if group == 0 || (p.kind != syscall.RTM_NEWLINK && p.kind != syscall.RTM_DELLINK) {
				return nil
			}
			info, err := parseLink(p.body)
			if err != nil {
				return err
			}
			if info.name != s.name && info.index != s.index+peerOffset {
				return nil
			}
			kind := "notification"
			if p.kind == syscall.RTM_DELLINK {
				kind = "dellink"
			}
			s.note(message{Kind: kind, Netns: "B", Index: info.index, state: info.state})
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// record appends m to the trace; the caller holds s.mu.
func (s *subscriber) record(m message) {
	s.arrivals++
	m.Arrival = s.arrivals
	if m.Time == 0 {
		m.Time = time.Now().UnixNano()
	}
	s.recent[(s.arrivals-1)%traceSize] = m
	if s.mode == "netns" {
		s.log = append(s.log, m)
	}
}

// note records an event produced outside the A-socket reader (the peer-netns
// observer and the move closure), taking s.mu itself.
func (s *subscriber) note(m message) {
	s.mu.Lock()
	s.record(m)
	s.mu.Unlock()
}

// deliver completes the flooder request with sequence seq.
func (s *subscriber) deliver(seq uint32) error {
	if len(s.workers) == 0 {
		return fmt.Errorf("unexpected GETLINK reply sequence %d with no flooders", seq)
	}
	worker := &s.workers[(seq-1)%uint32(len(s.workers))]
	select {
	case worker.reply <- seq:
		return nil
	default:
		return fmt.Errorf("unexpected GETLINK reply sequence %d", seq)
	}
}

// flood is one requester goroutine. It sends a GETLINK on S and waits for the
// reply before sending the next, until the toggler has finished.
func (s *subscriber) flood(ctx context.Context, stop <-chan struct{}, ready *sync.WaitGroup, worker *flooder) error {
	// Each worker keeps one request in flight. Its sequence range identifies
	// the worker so the receiver can deliver replies without a pending map.
	stride := uint64(len(s.workers))
	for first := true; ; first = false {
		seq := uint32(worker.next)
		var err error
		if worker.next > math.MaxUint32 {
			err = errors.New("GETLINK sequence space exhausted")
		} else {
			err = s.request(seq)
		}
		if first {
			ready.Done()
		}
		if err != nil {
			return fmt.Errorf("flood GETLINK: %w", err)
		}
		worker.next += stride

		select {
		case <-ctx.Done():
			return nil
		case reply := <-worker.reply:
			if reply != seq {
				return fmt.Errorf("received GETLINK sequence %d, want %d", reply, seq)
			}
		}
		select {
		case <-stop:
			return nil
		case <-ctx.Done():
			return nil
		default:
		}
	}
}

// cycle runs one iteration. It starts the flooders, and once each has a
// request in flight the toggler goroutine sets the link down, waits gap, and
// sets it up again. The flooders stop after the toggle and cycle returns
// once all their replies have arrived.
// In netns mode the toggler is the mover: down moves the device to the peer
// netns and up moves it home.
func (s *subscriber) cycle(ctx context.Context, cancel context.CancelCauseFunc, set func(int32, bool) error, gap time.Duration) (time.Time, error) {
	stop := make(chan struct{})
	var ready, done sync.WaitGroup
	ready.Add(len(s.workers))
	done.Add(len(s.workers))
	for i := range s.workers {
		go func(worker *flooder) {
			defer done.Done()
			if err := s.flood(ctx, stop, &ready, worker); err != nil {
				cancel(err)
			}
		}(&s.workers[i])
	}
	var toggleErr error
	go func() {
		defer close(stop)
		ready.Wait()
		if ctx.Err() != nil {
			return
		}
		if err := set(s.index, false); err != nil {
			toggleErr = fmt.Errorf("toggle down: %w", err)
			return
		}
		time.Sleep(gap)
		if err := set(s.index, true); err != nil {
			toggleErr = fmt.Errorf("toggle up: %w", err)
		}
	}()
	<-stop

	// Drain every request already sent before starting the quiet interval.
	drained := make(chan struct{})
	go func() {
		done.Wait()
		close(drained)
	}()
	timer := time.NewTimer(requestTimeout)
	defer timer.Stop()
	select {
	case <-drained:
	case <-timer.C:
		cancel(errors.New("timed out draining GETLINK replies"))
	case <-ctx.Done():
	}
	<-drained
	if toggleErr != nil {
		return time.Time{}, toggleErr
	}
	return time.Now(), context.Cause(ctx)
}

// compare applies stale after an iteration. It waits until S has had no
// datagram for quiet after both the end of the cycle and the last arrival,
// reads the current state on the truth socket, and repeats if any datagram
// reached S during that read.
func (s *subscriber) compare(ctx context.Context, truth *route, stopped time.Time) ([]message, error) {
	for {
		if err := context.Cause(ctx); err != nil {
			return nil, err
		}
		s.mu.Lock()
		quietSince := stopped
		if s.lastReceived.After(quietSince) {
			quietSince = s.lastReceived
		}
		idle := s.idleAt.Sub(quietSince) >= quiet
		datagrams := s.datagrams
		s.mu.Unlock()
		if !idle {
			select {
			case <-ctx.Done():
			case <-s.idle:
			}
			continue
		}

		current, err := truth.request(syscall.RTM_GETLINK, 0, s.index, 0, 0)
		if err != nil {
			return nil, fmt.Errorf("read current link: %w", err)
		}
		if current.index != s.index || current.Carrier < 0 || current.Operstate < 0 {
			return nil, errors.New("invalid current link state")
		}

		s.mu.Lock()
		if datagrams != s.datagrams {
			s.mu.Unlock()
			continue
		}
		var recent [traceSize]message
		size := min(s.arrivals, traceSize)
		for i := range size {
			recent[i] = s.recent[(s.arrivals-size+i)%traceSize]
		}
		s.mu.Unlock()

		if err := context.Cause(ctx); err != nil {
			return nil, err
		}
		if stale(recent[:size], current.state) {
			return recent[:size], nil
		}
		return nil, nil
	}
}

// dumpCycle writes the full event timeline of the violating cycle to stderr,
// sorted by wall-clock arrival, so the foreign reply can be placed against the
// move acknowledgments and the independent peer-netns (B) NEWLINK/DELLINK
// bracket. home is the device's ifindex in A; home+peerOffset is its ifindex
// in B.
func dumpCycle(iteration int, home int32, log []message) {
	slices.SortStableFunc(log, func(a, b message) int { return int(a.Time - b.Time) })
	var base int64
	for _, m := range log {
		if base == 0 || m.Time < base {
			base = m.Time
		}
	}
	// B's residency window and the first foreign reply within the cycle.
	var enterB, leaveB, foreignAt int64
	var foreignIdx int32
	for _, m := range log {
		switch {
		case m.Netns == "B" && m.Kind == "notification" && enterB == 0:
			enterB = m.Time
		case m.Netns == "B" && m.Kind == "dellink":
			leaveB = m.Time
		case m.Kind == "getlink" && m.Index != home && foreignAt == 0:
			foreignAt, foreignIdx = m.Time, m.Index
		}
	}

	fmt.Fprintf(os.Stderr, "=== cycle %d evidence: home ifindex %d, B ifindex %d ===\n", iteration, home, home+peerOffset)
	for _, m := range log {
		mark := ""
		if m.Kind == "getlink" && m.Index == foreignIdx && m.Time == foreignAt {
			mark = "  <== FOREIGN REPLY on A socket carrying B ifindex"
		}
		fmt.Fprintf(os.Stderr, "  +%9.3fms  ns=%s  %-13s idx=%-5d seq=%d%s\n",
			float64(m.Time-base)/1e6, nsOr(m.Netns), m.Kind, m.Index, m.Seq, mark)
	}
	if foreignAt != 0 && enterB != 0 {
		within := leaveB == 0 || (foreignAt >= enterB && foreignAt <= leaveB)
		fmt.Fprintf(os.Stderr, "  summary: foreign reply idx=%d at +%.3fms; B held the device from +%.3fms to +%.3fms (arrival within B window: %t)\n",
			foreignIdx, float64(foreignAt-base)/1e6, float64(enterB-base)/1e6, float64(leaveB-base)/1e6, within)
	}
}

func nsOr(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// measure opens S, starts the observer, and runs cycle and compare until the
// iteration count or duration is reached, counting iterations whose trace is
// stale.
func measure(ctx context.Context, cfg options, index int32, set func(int32, bool) error, truth *route, result *report, peerLink int) error {
	fd, err := openRoute(linkGroup, 5*time.Millisecond)
	if err != nil {
		return fmt.Errorf("open subscriber: %w", err)
	}
	defer syscall.Close(fd)

	ctx, cancel := context.WithCancelCause(ctx)
	sub := subscriber{fd: fd, mode: cfg.mode, name: cfg.dev, index: index, workers: make([]flooder, cfg.flooders), idle: make(chan struct{}, 1)}
	if cfg.mode == "netns" {
		// Timestamp each move acknowledgment so the evidence dump shows when
		// the device entered and left B relative to the floods.
		base := set
		set = func(i int32, home bool) error {
			err := base(i, home)
			if err == nil {
				if home {
					sub.note(message{Kind: "move-to-A", Netns: "A", Index: i})
				} else {
					sub.note(message{Kind: "move-to-B", Netns: "B", Index: i + peerOffset})
				}
			}
			return err
		}
		if peerLink >= 0 {
			go func() {
				if err := sub.observePeer(ctx, peerLink); err != nil {
					cancel(err)
				}
			}()
		}
	}
	switch cfg.mode {
	case "dump":
		sub.request = func(seq uint32) error {
			return sendLink(fd, syscall.RTM_GETLINK, syscall.NLM_F_DUMP, seq, 0, 0, 0)
		}
	case "netns":
		// The ifindex changes across a move, so look the device up by name.
		name := nameAttr(cfg.dev)
		sub.request = func(seq uint32) error {
			return sendLink(fd, syscall.RTM_GETLINK, 0, seq, 0, 0, 0, name)
		}
	default:
		sub.request = func(seq uint32) error {
			return sendLink(fd, syscall.RTM_GETLINK, 0, seq, index, 0, 0)
		}
	}
	for i := range sub.workers {
		sub.workers[i] = flooder{next: uint64(i) + 1, reply: make(chan uint32, 1)}
	}

	finished := make(chan struct{})
	go func() {
		defer close(finished)
		if err := sub.read(ctx); err != nil {
			cancel(err)
		}
	}()
	defer func() {
		cancel(nil)
		<-finished
	}()

	random := rand.New(rand.NewSource(1))
	deadline := time.Now().Add(cfg.duration)
	for result.Iterations < cfg.iterations || cfg.duration > 0 {
		gap := time.Duration(random.Int63n(jitterUS+1)) * time.Microsecond
		if cfg.mode == "netns" {
			sub.mu.Lock()
			sub.log = sub.log[:0]
			sub.mu.Unlock()
		}
		stopped, err := sub.cycle(ctx, cancel, set, gap)
		if err != nil {
			return err
		}
		var trace []message
		if cfg.mode == "netns" {
			// Every reply has arrived once the flooders have drained.
			sub.mu.Lock()
			trace = slices.Clone(foreign(sub.log, index))
			if len(trace) != 0 && result.FirstViolation == nil {
				dumpCycle(result.Iterations+1, index, slices.Clone(sub.log))
			}
			sub.mu.Unlock()
		} else if trace, err = sub.compare(ctx, truth, stopped); err != nil {
			return err
		}
		result.Iterations++
		if len(trace) != 0 {
			result.Violations++
			if result.FirstViolation == nil {
				result.FirstViolation = trace
			} else {
				fmt.Fprintf(os.Stderr, "violation at iteration %d: %+v\n", result.Iterations, trace)
			}
		}
		if result.Iterations%1000 == 0 {
			fmt.Fprintf(os.Stderr, "%d iterations, %d violations\n", result.Iterations, result.Violations)
		}
		if cfg.duration > 0 && !time.Now().Before(deadline) {
			break
		}
	}
	result.Rate = float64(result.Violations) / float64(result.Iterations)
	return nil
}
