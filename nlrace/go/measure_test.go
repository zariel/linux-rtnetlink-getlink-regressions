// SPDX-License-Identifier: GPL-2.0
package main

import "testing"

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
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := stale(tc.log, truth); got != tc.want {
				t.Errorf("stale = %t, want %t", got, tc.want)
			}
		})
	}
}
