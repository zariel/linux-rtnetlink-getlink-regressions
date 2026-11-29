// SPDX-License-Identifier: GPL-2.0
package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"os"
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
	Kind    string `json:"kind"`
	Seq     uint32 `json:"seq"`
	state
}

// stale is the ordering oracle. log ends with the last messages for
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

type flooder struct {
	next  uint64
	reply chan uint32
}

// subscriber owns the socket S. S joins RTNLGRP_LINK and also sends the
// flooders' GETLINK requests, so the kernel queues replies and notifications
// on one receive queue, in the order a client would read them.
type subscriber struct {
	fd      int
	index   int32
	workers []flooder

	mu           sync.Mutex
	recent       [traceSize]message
	arrivals     uint64
	datagrams    uint64
	lastReceived time.Time
	idleAt       time.Time
	idle         chan struct{}
}

// read is the observer goroutine. It records every message about the target
// link in arrival order, marks a unicast (group 0) message as a reply and a
// multicast one as a notification, and hands each reply to its flooder.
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
			case syscall.NLMSG_ERROR:
				if err := responseError(p.body); err != nil {
					return fmt.Errorf("GETLINK sequence %d: %w", p.seq, err)
				}
				return fmt.Errorf("unexpected GETLINK acknowledgment for sequence %d", p.seq)
			case syscall.RTM_NEWLINK, syscall.RTM_DELLINK:
			default:
				return nil
			}
			info, err := parseLink(p.body)
			if err != nil || info.index != s.index {
				return err
			}
			if p.kind == syscall.RTM_DELLINK {
				return errors.New("target link was deleted")
			}
			if info.Carrier < 0 || info.Operstate < 0 {
				return errors.New("target message lacks carrier or operstate")
			}

			kind := "notification"
			if group == 0 {
				if p.seq == 0 {
					return errors.New("unicast link reply has sequence zero")
				}
				kind = "getlink"
			}
			s.arrivals++
			s.recent[(s.arrivals-1)%traceSize] = message{s.arrivals, kind, p.seq, info.state}

			if group == 0 {
				if len(s.workers) == 0 {
					return fmt.Errorf("unexpected GETLINK reply sequence %d with no flooders", p.seq)
				}
				worker := &s.workers[(p.seq-1)%uint32(len(s.workers))]
				select {
				case worker.reply <- p.seq:
				default:
					return fmt.Errorf("unexpected GETLINK reply sequence %d", p.seq)
				}
			}
			return nil
		})
		s.mu.Unlock()
		if err != nil {
			return err
		}
	}
	return nil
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
			err = sendLink(s.fd, syscall.RTM_GETLINK, 0, seq, s.index, 0, 0)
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

// measure opens S, starts the observer, and runs cycle and compare until the
// iteration count or duration is reached, counting iterations whose trace is
// stale.
func measure(ctx context.Context, cfg options, index int32, set func(int32, bool) error, truth *route, result *report) error {
	fd, err := openRoute(linkGroup, 5*time.Millisecond)
	if err != nil {
		return fmt.Errorf("open subscriber: %w", err)
	}
	defer syscall.Close(fd)

	ctx, cancel := context.WithCancelCause(ctx)
	sub := subscriber{fd: fd, index: index, workers: make([]flooder, cfg.flooders), idle: make(chan struct{}, 1)}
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
		stopped, err := sub.cycle(ctx, cancel, set, gap)
		if err != nil {
			return err
		}
		trace, err := sub.compare(ctx, truth, stopped)
		if err != nil {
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
