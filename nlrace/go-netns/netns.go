// SPDX-License-Identifier: GPL-2.0
package main

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"time"
)

// peerNetns is a second network namespace created from inside the current
// one. Unprivileged inside `unshare -Urn`, the process owns its user
// namespace and so holds CAP_SYS_ADMIN for unshare(CLONE_NEWNET) and setns
// back into the original netns, and CAP_NET_ADMIN over both namespaces for
// moving a device between them.
type peerNetns struct {
	home  int   // nsfs descriptor of the original netns
	peer  int   // nsfs descriptor of the second netns
	route route // request socket bound in the second netns
	link  int   // RTNLGRP_LINK multicast socket bound in the second netns
}

// openPeer creates the second netns on a locked OS thread. Sockets keep the
// netns of the thread that created them, so the peer socket is opened before
// the thread returns home.
func openPeer() (*peerNetns, error) {
	type result struct {
		peer *peerNetns
		err  error
	}
	done := make(chan result, 1)
	go func() {
		runtime.LockOSThread()
		peer, home, err := enterPeer()
		if home {
			runtime.UnlockOSThread()
		}
		// A thread left in the peer netns stays locked, so the runtime
		// retires it when this goroutine exits.
		done <- result{peer, err}
	}()
	r := <-done
	return r.peer, r.err
}

func enterPeer() (*peerNetns, bool, error) {
	home, err := syscall.Open("/proc/thread-self/ns/net", syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, true, fmt.Errorf("open original netns: %w", err)
	}
	if err := syscall.Unshare(syscall.CLONE_NEWNET); err != nil {
		syscall.Close(home)
		return nil, true, fmt.Errorf("unshare netns: %w", err)
	}

	peer, peerErr := syscall.Open("/proc/thread-self/ns/net", syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
	var fd, link int
	link = -1
	if peerErr == nil {
		fd, peerErr = openRoute(0, requestTimeout)
		if peerErr != nil {
			syscall.Close(peer)
		}
	}
	if peerErr == nil {
		// A short receive timeout lets the observer poll ctx between reads.
		link, peerErr = openRoute(linkGroup, 5*time.Millisecond)
		if peerErr != nil {
			syscall.Close(fd)
			syscall.Close(peer)
		}
	}
	_, _, errno := syscall.RawSyscall(sysSetns, uintptr(home), syscall.CLONE_NEWNET, 0)
	if errno != 0 {
		err = fmt.Errorf("return to original netns: %w", errno)
	}
	if peerErr != nil {
		err = errors.Join(fmt.Errorf("open peer netns: %w", peerErr), err)
	} else if err != nil {
		syscall.Close(link)
		syscall.Close(fd)
		syscall.Close(peer)
	}
	if err != nil {
		syscall.Close(home)
		return nil, errno == 0, err
	}
	return &peerNetns{home: home, peer: peer, route: route{fd: fd}, link: link}, true, nil
}

func (p *peerNetns) close() {
	if p.link >= 0 {
		syscall.Close(p.link)
	}
	syscall.Close(p.route.fd)
	syscall.Close(p.peer)
	syscall.Close(p.home)
}
