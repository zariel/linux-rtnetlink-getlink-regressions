// SPDX-License-Identifier: GPL-2.0
package main

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

type class string

const (
	ok          class = "ok"
	hit         class = "hit"
	noLink      class = "hit-nolink"
	recovered   class = "flap-recovered"
	bootTimeout class = "boot-timeout"
	failed      class = "error"
)

type event uint8

const (
	ready event = iota
	gain
	loss
	lease
	guestError
	cycleFail
	guestKernel
	systemd
)

type consolePattern = struct {
	event   event
	pattern string
}

// Both profiles read systemd-networkd's console log.
var osimagePatterns = []consolePattern{
	{ready, `\b(en\w+|eth\d+): Link UP\b`},
	{gain, `\b(en\w+|eth\d+): Gained carrier\b`},
	{loss, `\b(en\w+|eth\d+): Lost carrier\b`},
	{lease, `\b(en\w+|eth\d+): DHCPv4 (?:address|lease (?:acquired|gained))\b`},
}

// Each profile observes the primary virtio NIC through its userspace or kernel console.
var consolePatterns = map[string][]struct {
	event   event
	pattern string
}{
	"mini": {
		{ready, `^MINI-READY (\S+)`},
		{gain, `^MINI-LINK (\S+) 1 \S+`},
		{loss, `^MINI-LINK (\S+) 0 \S+`},
		{lease, `^MINI-(?:LEASE \S+ [0-9.]+|RESULT ok)\b`},
		{guestError, `^MINI-RESULT error\b`},
		{cycleFail, `^MINI-CYCLE-FAIL (\d+) (\S+)`},
	},
	"sysd":    osimagePatterns,
	"ubuntu":  osimagePatterns,
	"osimage": osimagePatterns,
	"fedora": {
		{ready, `^FEDORA-READY (\S+)`},
		{ready, `\b(?:manager: \(\S+\): new Ethernet device|device \((en\w+|eth\d+)\): state change: unmanaged -> unavailable)`},
		{ready, `\b(en\w+|eth\d+): Link UP\b`},
		{gain, `\b(en\w+|eth\d+): (?:Gained carrier|[Ll]ink becomes ready|Link is Up)\b`},
		{loss, `\b(en\w+|eth\d+): (?:Lost carrier|Link is Down)\b`},
		{gain, `\bdevice \((en\w+|eth\d+)\): carrier: link connected\b`},
		{loss, `\bdevice \((en\w+|eth\d+)\): (?:carrier: link disconnected|state change: \S+ -> unavailable \(reason 'carrier-changed')`},
		{lease, `\bdhcp4 \((en\w+|eth\d+)\): state changed (?:new lease|bound)\b`},
		{lease, `\b(en\w+|eth\d+): DHCPv4 (?:address|lease (?:acquired|gained))\b`},
		{lease, `^FEDORA-LEASE \d+: (\S+) +inet\b`},
		{guestError, `^FEDORA-ERROR\b`},
		{guestKernel, `^FEDORA-KERNEL (\S+)`},
	},
	"all": {
		{guestKernel, `\bLinux version (\S+)`},
		{systemd, `\bsystemd(?:\[1\]:)? (\d+\S*(?: \([^)]+\))?)(?: running in system mode|[[:space:]]+(?:\+|-)[A-Z]|$)`},
		{guestError, `\bKernel panic - not syncing:`},
	},
}

type matcher struct {
	event event
	re    *regexp.Regexp
}

var matchers = func() map[string][]matcher {
	out := make(map[string][]matcher)
	for profile, patterns := range consolePatterns {
		for _, p := range patterns {
			out[profile] = append(out[profile], matcher{p.event, regexp.MustCompile(p.pattern)})
		}
	}
	return out
}()

var (
	ansi        = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]")
	consoleTime = regexp.MustCompile(`^\[\s*([0-9]+(?:\.[0-9]+)?)\]\s*`)
	// Guest tools and the kernel share the console, so a kernel-stamped marker can follow other output on one line.
	embeddedMini = regexp.MustCompile(`\[\s*([0-9]+\.[0-9]+)\]\s*(MINI-\S.*)$`)
	nmTime       = regexp.MustCompile(`\bNetworkManager\[\d+\]: <\w+>\s+\[([0-9]{10}(?:\.[0-9]+)?)\]`)
)

type observation struct {
	Class       class    `json:"class"`
	Reason      string   `json:"reason,omitempty"`
	SinceBootMS int64    `json:"since_boot_ms"`
	FlapMS      *float64 `json:"gain_to_loss_ms,omitempty"`
	Interface   string   `json:"guest_interface,omitempty"`
	Kernel      string   `json:"kernel,omitempty"`
	Systemd     string   `json:"systemd,omitempty"`
}

type consoleEvidence struct {
	profile            string
	flap, leaseTimeout time.Duration

	iface, kernel, version      string
	readyAt, gainAt, leaseAt    time.Duration
	gainHost                    time.Duration
	gainClock                   string
	hasReady, hasLease, carrier bool
	// regained records carrier or a lease after a flap was observed.
	regained bool
	outcome  observation
}

func (c *consoleEvidence) line(line string, elapsed time.Duration) {
	line = strings.TrimSpace(ansi.ReplaceAllString(line, ""))
	at, clock := elapsed, "host"
	if stamp := embeddedMini.FindStringSubmatch(line); stamp != nil && !consoleTime.MatchString(line) {
		line = "[" + stamp[1] + "] " + stamp[2]
	}
	if stamp := consoleTime.FindStringSubmatch(line); stamp != nil {
		seconds, _ := strconv.ParseFloat(stamp[1], 64)
		at, clock = time.Duration(seconds*float64(time.Second)), "guest"
		line = line[len(stamp[0]):]
	}
	if stamp := nmTime.FindStringSubmatch(line); stamp != nil {
		seconds, _ := strconv.ParseFloat(stamp[1], 64)
		at, clock = time.Duration(seconds*float64(time.Second)), "nm"
	}
	for _, patterns := range [][]matcher{matchers[c.profile], matchers["all"]} {
		for _, pattern := range patterns {
			m := pattern.re.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			value := ""
			if len(m) > 1 {
				value = m[1]
			}
			c.observe(pattern.event, value, clock, line, at, elapsed)
			return
		}
	}
}

func (c *consoleEvidence) observe(e event, value, clock, line string, at, elapsed time.Duration) {
	switch e {
	case guestKernel:
		if c.kernel == "" {
			c.kernel = value
		}
		return
	case systemd:
		c.version = value
		return
	case cycleFail:
		if c.outcome.Class == "" {
			c.outcome = observation{Class: hit, Reason: "carrier did not return after link cycle " + value, SinceBootMS: elapsed.Milliseconds()}
		}
		return
	case guestError:
		if c.outcome.Class == "" {
			c.outcome = observation{Class: failed, Reason: line, SinceBootMS: elapsed.Milliseconds()}
		}
		return
	}
	if c.iface != "" && value != "" && c.iface != value {
		return
	}
	if c.iface == "" {
		c.iface = value
	}
	if !c.hasReady {
		c.hasReady, c.readyAt = true, elapsed
	}
	switch e {
	case gain:
		if c.outcome.Class == hit {
			c.regained = true
		}
		if !c.carrier {
			c.gainAt, c.gainClock, c.gainHost = at, clock, elapsed
		}
		c.carrier = true
	case loss:
		if c.carrier && c.outcome.Class == "" {
			delta := at - c.gainAt
			if clock != c.gainClock {
				delta = elapsed - c.gainHost
				clock = "host"
			}
			if delta >= 0 && (delta > 0 || clock != "host") && delta <= c.flap {
				ms := float64(delta) / float64(time.Millisecond)
				if clock != "guest" {
					at = elapsed
				}
				c.outcome = observation{Class: hit, FlapMS: &ms, SinceBootMS: at.Milliseconds()}
			}
		}
		c.carrier = false
	case lease:
		if c.outcome.Class == hit {
			c.regained = true
		}
		if !c.hasLease {
			c.hasLease, c.leaseAt = true, elapsed
		}
	}
}

func (c *consoleEvidence) result(elapsed time.Duration, deadline, ended bool) observation {
	o := c.outcome
	if o.Class == "" {
		switch {
		case c.hasLease && (elapsed-c.leaseAt >= c.flap || ended):
			o.Class = ok
		case (c.profile == "mini" || c.profile == "sysd") && c.carrier && elapsed-c.gainHost >= 1500*time.Millisecond:
			// The DHCP exchange is incidental in the fast profiles; a carrier that stays up is the success signal.
			o.Class = ok
		case c.hasReady && !c.hasLease && elapsed-c.readyAt >= c.leaseTimeout:
			o.Class, o.Reason = noLink, "no guest carrier or DHCP lease at the lease deadline"
			if c.carrier {
				o.Class, o.Reason = failed, "guest carrier remained up without a DHCP lease"
			}
		case ended:
			o.Class, o.Reason = bootTimeout, "guest stopped before a networking outcome"
		case deadline:
			o.Class, o.Reason = bootTimeout, "boot deadline passed before a networking outcome"
		}
		o.SinceBootMS = elapsed.Milliseconds()
	}
	o.Kernel, o.Systemd, o.Interface = c.kernel, c.version, c.iface
	return o
}
