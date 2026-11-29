// SPDX-License-Identifier: GPL-2.0
package main

import (
	"slices"
	"testing"
)

func TestStale(t *testing.T) {
	truth := state{Carrier: 1, Operstate: 6}
	oldReply := message{Kind: "getlink", Seq: 42, state: state{Carrier: 0, Operstate: 2}}
	newReply := message{Kind: "getlink", Seq: 43, state: truth}
	newNotice := message{Kind: "notification", state: truth}

	tests := []struct {
		name string
		log  []message
		want bool
	}{
		{name: "clean", log: []message{newNotice, newReply}},
		{name: "stale", log: []message{newNotice, oldReply}, want: true},
		{name: "recovered", log: []message{oldReply, newNotice}},
		{name: "empty"},
		{name: "operstate", log: []message{{state: state{Carrier: 1, Operstate: 2}}}, want: true},
		{name: "carrier", log: []message{{state: state{Carrier: 0, Operstate: 6}}}, want: true},
		{name: "stale dump entry", log: []message{newNotice, {Kind: "dump", Seq: 44, state: oldReply.state}}, want: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := stale(tc.log, truth); got != tc.want {
				t.Errorf("stale = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestForeign(t *testing.T) {
	const home = 2
	reply := message{Kind: "getlink", Seq: 1, Index: home}
	enodev := message{Kind: "enodev", Seq: 2}
	dellink := message{Kind: "dellink", Index: home}
	moved := message{Kind: "getlink", Seq: 3, Index: home + 1000}

	tests := []struct {
		name string
		log  []message
		want []message
	}{
		{name: "clean", log: []message{reply, dellink, enodev, {Kind: "notification", Index: home}, reply}},
		{name: "foreign", log: []message{reply, dellink, moved, enodev}, want: []message{reply, dellink, moved}},
		{name: "late home reply", log: []message{dellink, reply, enodev}},
		{name: "foreign notification", log: []message{{Kind: "notification", Index: home + 1000}}},
		{name: "trace limit", log: []message{reply, reply, reply, reply, reply, reply, reply, moved},
			want: []message{reply, reply, reply, reply, reply, moved}},
		{name: "empty"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := foreign(tc.log, home); !slices.Equal(got, tc.want) {
				t.Errorf("foreign = %+v, want %+v", got, tc.want)
			}
		})
	}
}
