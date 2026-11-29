// SPDX-License-Identifier: GPL-2.0
package main

import (
	"math"
	"testing"
	"time"
)

func TestClassifyConsole(t *testing.T) {
	tests := []struct {
		name, profile string
		log           []string
		elapsed       time.Duration
		deadline      bool
		want          class
		flapMS        float64
	}{
		{"networkd flap", "osimage", []string{
			"[    5.528000] systemd-networkd[208]: enp1s0: Gained carrier",
			"[    5.534000] systemd-networkd[208]: enp1s0: Lost carrier",
		}, 6 * time.Second, false, hit, 6},
		{"brief mini operstate update", "mini", []string{
			"MINI-READY eth0",
			"[    1.410000] MINI-LINK eth0 1 dormant",
			"[    1.415000] MINI-LINK eth0 1 up",
			"[    1.418000] MINI-LINK eth0 0 down",
		}, 2 * time.Second, false, hit, 8},
		{"primary interface only", "osimage", []string{
			"[    5.528000] systemd-networkd[208]: enp1s0: Gained carrier",
			"[    5.534000] systemd-networkd[208]: enp2s0: Lost carrier",
			"[    6.000000] systemd-networkd[208]: enp1s0: DHCPv4 address 10.229.0.2/24",
		}, 2 * time.Second, false, ok, 0},
		{"no carrier and no lease", "mini", []string{"MINI-READY eth0", "MINI-RESULT fail"}, 5 * time.Second, false, noLink, 0},
		{"slow loss and no lease", "osimage", []string{
			"[    5.528000] systemd-networkd[208]: enp1s0: Gained carrier",
			"[    8.534000] systemd-networkd[208]: enp1s0: Lost carrier",
		}, 5 * time.Second, false, noLink, 0},
		{"carrier stays up without DHCP", "osimage", []string{"[    1.100] systemd-networkd[208]: enp1s0: Link UP", "[    1.200] systemd-networkd[208]: enp1s0: Gained carrier"}, 5 * time.Second, false, failed, 0},
		{"mini flap after carrier", "mini", []string{"MINI-READY eth0", "[    1.200] MINI-LINK eth0 1 up", "udhcpc: started,[    1.250] MINI-LINK eth0 0 down"}, 5 * time.Second, false, hit, 0},
		{"mini embedded stamp", "mini", []string{"MINI-READY eth0", "udhcpc: started,[    1.200] MINI-LINK eth0 1 up"}, 5 * time.Second, false, ok, 0},
		{"networkmanager lease", "fedora", []string{
			"[    8.166] fedora NetworkManager[601]: <info>  [1761024024.1664] device (enp1s0): carrier: link connected",
			"[    8.460] fedora NetworkManager[601]: <info>  [1761024024.4607] dhcp4 (enp1s0): state changed new lease, address=10.229.0.2",
		}, 2 * time.Second, false, ok, 0},
		{"networkmanager flap", "fedora", []string{
			"[    8.166] fedora NetworkManager[601]: <info>  [1761024024.1664] device (enp1s0): carrier: link connected",
			"[    8.172] fedora NetworkManager[601]: <info>  [1761024024.1724] device (enp1s0): state change: activated -> unavailable (reason 'carrier-changed', managed-type: 'full')",
		}, 2 * time.Second, false, hit, 6},
		{"no NIC evidence before boot deadline", "mini", []string{"[    0.000] Linux version 7.3.4-300.fc45.x86_64"}, 60 * time.Second, true, bootTimeout, 0},
		{"NIC ready too late to observe lease timeout", "mini", []string{"MINI-READY eth0"}, 2 * time.Second, true, bootTimeout, 0},
		{"guest panic", "osimage", []string{"[    1.000] Kernel panic - not syncing: No working init found."}, 2 * time.Second, false, failed, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := consoleEvidence{profile: tt.profile, flap: 200 * time.Millisecond, leaseTimeout: 4 * time.Second}
			for _, line := range tt.log {
				c.line(line, time.Second)
			}
			got := c.result(tt.elapsed+time.Second, tt.deadline, false)
			if got.Class != tt.want {
				t.Fatalf("class = %q (%s), want %q", got.Class, got.Reason, tt.want)
			}
			if tt.flapMS != 0 && (got.FlapMS == nil || math.Abs(*got.FlapMS-tt.flapMS) > 0.001) {
				t.Errorf("flap = %v, want %g ms", got.FlapMS, tt.flapMS)
			}
			if tt.name == "networkd flap" && got.SinceBootMS != 5534 {
				t.Errorf("since boot = %d ms, want 5534", got.SinceBootMS)
			}
		})
	}
}

func TestRegainedAfterFlap(t *testing.T) {
	for name, tc := range map[string]struct {
		lines []string
		want  bool
	}{
		"gain after flap": {[]string{
			"[    9.778] systemd-networkd[1]: enp1s0: Link UP",
			"[    9.787] systemd-networkd[1]: enp1s0: Gained carrier",
			"[    9.797] systemd-networkd[1]: enp1s0: Lost carrier",
			"[    9.862] systemd-networkd[1]: enp1s0: Gained carrier",
		}, true},
		"flap stays": {[]string{
			"[    9.778] systemd-networkd[1]: enp1s0: Link UP",
			"[    9.787] systemd-networkd[1]: enp1s0: Gained carrier",
			"[    9.797] systemd-networkd[1]: enp1s0: Lost carrier",
			"[   10.900] systemd-networkd[1]: enp1s0: Gained IPv6LL",
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			c := consoleEvidence{profile: "sysd", flap: 200 * time.Millisecond}
			for _, l := range tc.lines {
				c.line(l, 0)
			}
			if c.outcome.Class != hit || c.regained != tc.want {
				t.Fatalf("class %q regained %v, want hit and %v", c.outcome.Class, c.regained, tc.want)
			}
		})
	}
}
