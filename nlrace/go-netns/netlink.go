// SPDX-License-Identifier: GPL-2.0
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"syscall"
	"time"
)

const (
	iflaCarrier    = 33
	iflaInfoKind   = 1
	iflaNetNSFD    = 28
	iflaNewIfindex = 49
	nlaNested      = 1 << 15
	nlaTypeMask    = 0x3fff
	linkGroup      = 1

	requestTimeout = 2 * time.Second
)

var native = binary.NativeEndian

type state struct {
	Carrier   int    `json:"carrier"`
	Operstate int    `json:"operstate"`
	Flags     uint32 `json:"flags"`
}

type link struct {
	index int32
	name  string
	state
}

type packet struct {
	kind  uint16
	flags uint16
	seq   uint32
	body  []byte
}

func eachRecord(data []byte, headerSize int, length func([]byte) int, visit func([]byte) error) error {
	for len(data) > 0 {
		if len(data) < headerSize {
			return errors.New("short netlink header")
		}
		size := length(data)
		if size < headerSize || size > len(data) {
			return fmt.Errorf("invalid netlink record length %d", size)
		}
		if err := visit(data[:size]); err != nil {
			return err
		}
		aligned := (size + 3) &^ 3
		if aligned >= len(data) {
			break
		}
		data = data[aligned:]
	}
	return nil
}

func eachPacket(data []byte, visit func(packet) error) error {
	return eachRecord(data, syscall.NLMSG_HDRLEN, func(data []byte) int {
		return int(native.Uint32(data))
	}, func(data []byte) error {
		return visit(packet{native.Uint16(data[4:]), native.Uint16(data[6:]), native.Uint32(data[8:]), data[syscall.NLMSG_HDRLEN:]})
	})
}

func parseLink(body []byte) (link, error) {
	var info link
	if len(body) < syscall.SizeofIfInfomsg {
		return info, errors.New("short ifinfomsg")
	}

	info.index = int32(native.Uint32(body[4:]))
	info.Flags = native.Uint32(body[8:])
	info.Carrier, info.Operstate = -1, -1
	err := eachRecord(body[syscall.SizeofIfInfomsg:], syscall.SizeofRtAttr, func(data []byte) int {
		return int(native.Uint16(data))
	}, func(data []byte) error {
		value := data[syscall.SizeofRtAttr:]
		kind := native.Uint16(data[2:]) & nlaTypeMask
		switch kind {
		case syscall.IFLA_IFNAME:
			info.name = string(bytes.TrimRight(value, "\x00"))
		case iflaCarrier, syscall.IFLA_OPERSTATE:
			if len(value) != 1 {
				return errors.New("invalid carrier or operstate attribute")
			}
			if kind == iflaCarrier {
				info.Carrier = int(value[0])
			} else {
				info.Operstate = int(value[0])
			}
		}
		return nil
	})
	return info, err
}

func attr(kind uint16, value []byte) []byte {
	size := syscall.SizeofRtAttr + len(value)
	data := make([]byte, (size+3)&^3)
	native.PutUint16(data, uint16(size))
	native.PutUint16(data[2:], kind)
	copy(data[syscall.SizeofRtAttr:], value)
	return data
}

func nameAttr(name string) []byte {
	return attr(syscall.IFLA_IFNAME, append([]byte(name), 0))
}

func sendLink(fd int, kind, flags uint16, seq uint32, index int32, linkFlags, change uint32, attrs ...[]byte) error {
	var headers [syscall.NLMSG_HDRLEN + syscall.SizeofIfInfomsg]byte
	data := headers[:]
	for _, item := range attrs {
		data = append(data, item...)
	}
	native.PutUint32(data, uint32(len(data)))
	native.PutUint16(data[4:], kind)
	native.PutUint16(data[6:], syscall.NLM_F_REQUEST|flags)
	native.PutUint32(data[8:], seq)
	native.PutUint32(data[syscall.NLMSG_HDRLEN+4:], uint32(index))
	native.PutUint32(data[syscall.NLMSG_HDRLEN+8:], linkFlags)
	native.PutUint32(data[syscall.NLMSG_HDRLEN+12:], change)
	for {
		err := syscall.Sendto(fd, data, 0, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK})
		if err != syscall.EINTR {
			return err
		}
	}
}

func openRoute(groups uint32, timeout time.Duration) (int, error) {
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_ROUTE)
	if err != nil {
		return -1, err
	}
	if groups != 0 {
		err = syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_RCVBUF, 1024*1024)
	}
	if err == nil {
		tv := syscall.NsecToTimeval(timeout.Nanoseconds())
		err = syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &tv)
	}
	if err == nil {
		err = syscall.Bind(fd, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK, Groups: groups})
	}
	if err != nil {
		syscall.Close(fd)
		return -1, err
	}
	return fd, nil
}

func receive(fd int, buf []byte) ([]byte, uint32, error) {
	n, addr, err := syscall.Recvfrom(fd, buf, syscall.MSG_TRUNC)
	if err != nil {
		return nil, 0, err
	}
	if n > len(buf) {
		return nil, 0, errors.New("truncated netlink datagram")
	}
	sender, ok := addr.(*syscall.SockaddrNetlink)
	if !ok || sender.Pid != 0 {
		return nil, 0, errors.New("netlink datagram from a non-kernel sender")
	}
	return buf[:n], sender.Groups, nil
}

func responseError(body []byte) error {
	if len(body) < 4 {
		return errors.New("short NLMSG_ERROR")
	}
	if code := int32(native.Uint32(body)); code != 0 {
		return syscall.Errno(-int64(code))
	}
	return nil
}

// route is a private socket for serial requests, with no multicast membership.
type route struct {
	fd  int
	seq uint32
	buf [65536]byte
}

func (r *route) request(kind, flags uint16, index int32, linkFlags, change uint32, attrs ...[]byte) (link, error) {
	var info link
	r.seq++
	if err := sendLink(r.fd, kind, flags, r.seq, index, linkFlags, change, attrs...); err != nil {
		return info, err
	}

	for {
		data, _, err := receive(r.fd, r.buf[:])
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			return info, err
		}
		var done bool
		err = eachPacket(data, func(msg packet) error {
			if msg.seq != r.seq {
				return nil
			}
			switch {
			case msg.kind == syscall.NLMSG_ERROR:
				done = true
				return responseError(msg.body)
			case kind == syscall.RTM_GETLINK && msg.kind == syscall.RTM_NEWLINK:
				done = true
				info, err = parseLink(msg.body)
				return err
			default:
				return fmt.Errorf("unexpected netlink response type %d", msg.kind)
			}
		})
		if err != nil || done {
			return info, err
		}
	}
}

func (r *route) setUp(index int32, up bool) error {
	var flags uint32
	if up {
		flags = syscall.IFF_UP
	}
	_, err := r.request(syscall.RTM_NEWLINK, syscall.NLM_F_ACK, index, flags, syscall.IFF_UP)
	return err
}

func (r *route) setCarrier(index int32, up bool) error {
	var carrier byte
	if up {
		carrier = 1
	}
	_, err := r.request(syscall.RTM_NEWLINK, syscall.NLM_F_ACK, index, 0, 0, attr(iflaCarrier, []byte{carrier}))
	return err
}

// move sends the device to the netns behind the nsfs descriptor netns and
// gives it newIndex there.
func (r *route) move(index int32, netns int, newIndex int32) error {
	var fd, ifindex [4]byte
	native.PutUint32(fd[:], uint32(netns))
	native.PutUint32(ifindex[:], uint32(newIndex))
	_, err := r.request(syscall.RTM_NEWLINK, syscall.NLM_F_ACK, index, 0, 0, attr(iflaNetNSFD, fd[:]), attr(iflaNewIfindex, ifindex[:]))
	return err
}
