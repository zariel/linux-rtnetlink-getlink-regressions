// SPDX-License-Identifier: GPL-2.0
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// probeResult is what a live recovery probe found; the guest is never paused
// or restored, because a restore makes QEMU announce the NIC and that alone
// can correct a stale link view.
type probeResult struct {
	Action          string  `json:"action"`
	HealedUntouched bool    `json:"healed_untouched"`
	UntouchedSecs   float64 `json:"untouched_seconds"`
	HealedAfterSecs float64 `json:"healed_after_seconds,omitempty"`
	Recovered       bool    `json:"recovered"`
	LeaseAfterSecs  float64 `json:"lease_after_probe_seconds,omitempty"`
	Error           string  `json:"error,omitempty"`
}

// probeCommands maps a probe action to commands run in the guest's debug shell.
var probeCommands = map[string][]string{
	"networkctl-up":          {"networkctl up enp1s0"},
	"networkctl-reconfigure": {"networkctl reconfigure enp1s0"},
	"networkctl-down-up":     {"networkctl down enp1s0; networkctl up enp1s0"},
	"ip-link":                {"ip link set enp1s0 down; ip link set enp1s0 up"},
}

// leaseSeen drains the serial log and reports when networkd logs a DHCPv4 address.
func leaseSeen(serial *os.File, buf []byte, tail *string) bool {
	for {
		n, err := serial.Read(buf)
		if n > 0 {
			*tail += string(buf[:n])
			if len(*tail) > 1<<16 {
				*tail = (*tail)[len(*tail)-1<<15:]
			}
		}
		if err != nil || n == 0 {
			break
		}
	}
	return strings.Contains(*tail, "DHCPv4 address")
}

// holdProbe waits untouched, then applies one recovery action to the running
// guest and measures whether and when DHCP arrives.
func holdProbe(ctx context.Context, o options, d domainSpec, serial *os.File, bootDir string) probeResult {
	res := probeResult{Action: o.probe}
	buf := make([]byte, 32*1024)
	var tail string

	untouched := 60 * time.Second
	if o.probe == "control" {
		untouched = o.controlWait
	}
	start := time.Now()
	for time.Since(start) < untouched {
		if leaseSeen(serial, buf, &tail) {
			res.HealedUntouched, res.HealedAfterSecs = true, time.Since(start).Seconds()
			break
		}
		select {
		case <-ctx.Done():
			res.Error = ctx.Err().Error()
			return res
		case <-time.After(200 * time.Millisecond):
		}
	}
	res.UntouchedSecs = time.Since(start).Seconds()
	if res.HealedUntouched || o.probe == "control" {
		return finishProbe(res, bootDir)
	}

	tail = ""
	acted := time.Now()
	switch o.probe {
	case "domif-setlink":
		if _, err := virsh(ctx, "domif-setlink", d.UUID, d.MAC, "down"); err != nil {
			res.Error = err.Error()
			return finishProbe(res, bootDir)
		}
		time.Sleep(3 * time.Second)
		if _, err := virsh(ctx, "domif-setlink", d.UUID, d.MAC, "up"); err != nil {
			res.Error = err.Error()
			return finishProbe(res, bootDir)
		}
	default:
		cmds, ok := probeCommands[o.probe]
		if !ok {
			res.Error = "unknown probe " + o.probe
			return finishProbe(res, bootDir)
		}
		console, err := openGuestConsole(ctx, d.UUID)
		if err != nil {
			res.Error = err.Error()
			return finishProbe(res, bootDir)
		}
		defer console.Close()
		go io.Copy(io.Discard, console)
		// Input written before virsh reports the console connected is dropped.
		time.Sleep(2 * time.Second)
		acted = time.Now()
		for _, c := range cmds {
			if _, err := fmt.Fprintln(console, c); err != nil {
				res.Error = err.Error()
				return finishProbe(res, bootDir)
			}
		}
	}
	for time.Since(acted) < 90*time.Second {
		if leaseSeen(serial, buf, &tail) {
			res.Recovered, res.LeaseAfterSecs = true, time.Since(acted).Seconds()
			break
		}
		select {
		case <-ctx.Done():
			res.Error = errors.Join(ctx.Err()).Error()
			return finishProbe(res, bootDir)
		case <-time.After(200 * time.Millisecond):
		}
	}
	return finishProbe(res, bootDir)
}

func finishProbe(res probeResult, bootDir string) probeResult {
	if err := writeJSON(filepath.Join(bootDir, "probe.json"), res); err != nil && res.Error == "" {
		res.Error = err.Error()
	}
	return res
}
