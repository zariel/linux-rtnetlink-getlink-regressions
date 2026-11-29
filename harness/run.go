// SPDX-License-Identifier: GPL-2.0
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DHCP identities are reused by each worker, but a frozen guest keeps its MAC.
const dhcpCapacity = 253

type scheduling struct {
	mu                                              sync.Mutex
	next, nextMAC, running, completed, hits, frozen int
	stopped                                         bool
}

func (s *scheduling) claim(ctx context.Context, count int) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil || s.stopped || s.next >= count {
		return 0, false
	}
	s.next++
	s.running++
	return s.next, true
}

func (s *scheduling) onHit(o options) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hits++
	s.stopped = o.stop
	if s.frozen >= o.maxFrozen {
		return false
	}
	s.frozen++
	return true
}

func (s *scheduling) done(frozen, reserved bool) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.completed++
	s.running--
	if !reserved {
		return 0
	}
	if !frozen {
		s.frozen--
		return 0
	}
	s.nextMAC++
	return s.nextMAC
}

func (s *scheduling) progress(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fmt.Printf("%s iterations=%d hits=%d running=%d\n", id, s.completed, s.hits, s.running)
}

func run(ctx context.Context, o options, a artifacts, flags []string) (err error) {
	workers := min(o.count, o.concurrency)
	resident := workers + min(o.maxFrozen, o.count-workers)
	if resident > dhcpCapacity {
		return fmt.Errorf("up to %d concurrent and frozen guests exceed the dedicated DHCP pool of %d", resident, dhcpCapacity)
	}
	if err := checkMemory(o.mem * resident); err != nil {
		return err
	}

	started := time.Now()
	id := started.UTC().Format("20060102T150405Z") + "-" + strings.ReplaceAll(newUUID(), "-", "")[:12]
	dir := filepath.Join(o.state, "runs", id)
	for _, name := range []string{"boots", "domains", "hits"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0700); err != nil {
			return err
		}
	}
	unlock, err := lockRun(dir)
	if err != nil {
		return err
	}
	defer unlock()

	n, err := chooseNetwork(ctx, id)
	if err != nil {
		return err
	}
	_, iface, err := domainXML(o, domainSpec{Network: n.Name, MAC: "52:54:00:00:00:00", Kernel: a.kernel})
	if err != nil {
		return err
	}
	m := runManifest{
		ID: id, Profile: o.profile, Kernel: o.kernel, NetStack: o.stack,
		Started: started, Flags: flags, Network: n, InterfaceXML: iface,
		Requested: o.count, Concurrency: workers, MemoryMiB: o.mem, VCPUs: o.vcpus,
		Queues: o.queues, Vhost: o.vhost, GuestImage: o.image,
	}
	_, statErr := os.Stat("/dev/vhost-net")
	m.VhostDevice = statErr == nil
	m.VirshVersion, _ = virsh(ctx, "version", "--daemon")
	m.Emulator, _ = command(ctx, emulator, "--version")
	m.HostKernel, _ = command(ctx, "uname", "-r")
	m.HostKernel = strings.TrimSpace(m.HostKernel)
	if err := writeJSON(filepath.Join(dir, "run.json"), m); err != nil {
		return err
	}
	defer func() {
		m.Finished = time.Now()
		if err != nil {
			m.Failure = err.Error()
		}
		err = errors.Join(err, writeJSON(filepath.Join(dir, "run.json"), m))
		report, reportErr := writeReport(dir)
		if reportErr == nil {
			fmt.Printf("%s iterations=%d hits=%d synthetic=%d boots/min=%.1f report=%s\n",
				id, len(report.Iterations), report.Hits, report.Synthetic, report.BootsPerMinute, filepath.Join(dir, "report.md"))
		}
		err = errors.Join(err, reportErr)
	}()

	networkXML := filepath.Join(dir, "network.xml")
	if err := atomicWrite(networkXML, []byte(n.xml())); err != nil {
		return err
	}
	keepNetwork := false
	defer func() {
		if !keepNetwork {
			cleanup, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if e := cleanupNetwork(cleanup, m); e != nil {
				err = errors.Join(err, e)
			} else {
				err = errors.Join(err, removeAlias(dir))
			}
		}
	}()
	if _, err := virsh(ctx, "net-define", networkXML); err != nil {
		return err
	}
	if _, err := virsh(ctx, "net-start", n.UUID); err != nil {
		return err
	}

	s := scheduling{nextMAC: workers}
	var wg sync.WaitGroup
	workerErrors := make([]error, workers)
	for worker := range workers {
		wg.Go(func() {
			slot := worker + 1
			for {
				index, launch := s.claim(ctx, o.count)
				if !launch {
					return
				}
				mac := fmt.Sprintf("52:54:00:%s:%s:%02x", id[len(id)-4:len(id)-2], id[len(id)-2:], slot)
				frozen, reserved, err := boot(ctx, dir, o, a, m, &s, index, mac)
				if replacement := s.done(frozen, reserved); replacement != 0 {
					slot = replacement
				}
				if err != nil {
					workerErrors[worker] = err
					return
				}
			}
		})
	}
	progressDone := make(chan struct{})
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-progressDone:
				return
			case <-ticker.C:
				s.progress(id)
			}
		}
	}()
	wg.Wait()
	close(progressDone)
	keepNetwork = s.frozen > 0
	if keepNetwork {
		cleanupCommands(dir, m, "")
	}
	return errors.Join(ctx.Err(), errors.Join(workerErrors...))
}

func checkMemory(mib int) error {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return err
	}
	for line := range strings.Lines(string(data)) {
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[0] == "MemAvailable:" {
			available, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil {
				return err
			}
			if available < int64(mib)*1024 {
				return fmt.Errorf("need %d MiB for active and retained guests, MemAvailable is %d MiB", mib, available/1024)
			}
			return nil
		}
	}
	return errors.New("MemAvailable missing from /proc/meminfo")
}

func boot(ctx context.Context, dir string, o options, a artifacts, m runManifest, s *scheduling, index int, mac string) (frozen, reserved bool, err error) {
	release, err := acquireSlot(ctx)
	if err != nil {
		return false, false, err
	}
	defer release()
	name := fmt.Sprintf("%s%s-%d", prefix, m.ID, index)
	it := iteration{domainIdentity: domainIdentity{Name: name, UUID: newUUID()}, Index: index, MAC: mac, Started: time.Now()}
	bootDir := filepath.Join(dir, "boots", name)
	if err := os.Mkdir(bootDir, 0700); err != nil {
		return false, false, err
	}
	if err := writeJSON(filepath.Join(dir, "domains", name+".json"), it.domainIdentity); err != nil {
		return false, false, err
	}
	var serial *os.File
	defer func() {
		if !frozen {
			cleanup, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			cleanupErr := cleanupDomain(cleanup, m.ID, it.domainIdentity)
			if cleanupErr == nil {
				cleanupErr = removeOverlay(dir, name)
			}
			err = errors.Join(err, cleanupErr)
			if cleanupErr != nil {
				it.Error = strings.TrimSpace(it.Error + "\n" + cleanupErr.Error())
			}
		}
		if serial != nil {
			err = errors.Join(err, copyConsole(filepath.Join(bootDir, "serial.log"), serial), serial.Close())
		}
		it.Seconds = time.Since(it.Started).Seconds()
		err = errors.Join(err, writeJSON(filepath.Join(bootDir, "iteration.json"), it))
	}()

	d := domainSpec{
		domainIdentity: it.domainIdentity, Network: m.Network.Name, MAC: mac,
		Kernel: a.kernel, Initrd: a.initrd, Serial: filepath.Join(bootDir, "console.log"), Seed: a.seed,
	}
	bootCtx, cancel := context.WithTimeout(ctx, o.timeout)
	defer cancel()
	inject := o.inject > 0 && index%o.inject == 0
	if o.profile == "mini" {
		d.Control, err = controlPath(dir, name)
		if inject {
			o.cmdline = strings.TrimSpace(o.cmdline + " repro.linger=1")
		}
	}
	if o.profile == "sysd" && o.debugShell {
		d.Control = "pty"
	}
	if o.profile == "fedora" || o.profile == "sysd" || o.profile == "ubuntu" {
		base := o.image
		if o.profile == "sysd" {
			base, d.RootDisk = a.stateBase, a.rootDisk
		}
		d.Overlay = filepath.Join(bootDir, "overlay.qcow2")
		exe := tool(bootCtx, []string{"nixpkgs#qemu"}, "qemu-img", "create", "-f", "qcow2", "-F", "qcow2", "-b", base, d.Overlay)
		if out, e := exe.CombinedOutput(); e != nil {
			err = fmt.Errorf("create %s overlay: %w: %s", o.profile, e, out)
		}
	}
	if err == nil {
		// Retain a read descriptor before virtlogd takes ownership of the log.
		serial, err = os.OpenFile(d.Serial, os.O_CREATE|os.O_EXCL|os.O_RDONLY, 0644)
	}
	if err == nil {
		var domain string
		domain, it.InterfaceXML, err = domainXML(o, d)
		if err == nil {
			path := filepath.Join(bootDir, "domain.xml")
			if err = atomicWrite(path, []byte(domain)); err == nil {
				_, err = virsh(bootCtx, "define", "--validate", path)
			}
		}
	}
	guestStarted := time.Now()
	if err == nil {
		_, err = virsh(bootCtx, "start", d.UUID)
	}
	if err != nil {
		it.Class, it.Reason, it.Error = failed, "could not start guest", err.Error()
		if errors.Is(bootCtx.Err(), context.DeadlineExceeded) {
			it.Class, it.Reason = bootTimeout, "deadline expired before guest start completed"
		}
		fmt.Fprintf(os.Stderr, "%s: %s\n", name, it.Error)
		return false, false, nil
	}

	it.Vhost, it.Netdev, it.Queues = qemuNetdev(name)
	it.observation, it.Synthetic, err = watch(bootCtx, o, d.UUID, serial, guestStarted, inject)
	if err != nil {
		it.Error = err.Error()
		return false, false, nil
	}
	if o.taintProbe && it.Class == ok {
		waitForMarker(serial, "R-TAINT-END", 30*time.Second)
	}
	if (o.traceDump && it.Class == ok) || (o.trace && it.Class == recovered) {
		// sysrq-z writes the trace buffer to the console, which serial.log keeps; a recovered flap is dumped without being frozen.
		if _, err := virsh(bootCtx, "send-key", d.UUID, "--holdtime", "100", "KEY_LEFTALT", "KEY_SYSRQ", "KEY_Z"); err != nil {
			it.Error = err.Error()
		}
		time.Sleep(4 * time.Second)
	}
	if it.Class != hit && it.Class != noLink {
		return false, false, nil
	}

	if o.probe != "" && it.Class == noLink {
		// Hold mode: the hit stays running so recovery can be observed without a pause or restore.
		p := holdProbe(bootCtx, o, d, serial, bootDir)
		it.Probe = &p
		return false, false, nil
	}

	reserved = s.onHit(o)
	if reserved {
		// A signal stops provisioning, but an already identified hit still gets
		// a bounded chance to suspend and save its evidence.
		captureCtx, stopCapture := context.WithTimeout(context.Background(), 3*time.Minute)
		defer stopCapture()
		it.Frozen, err = freeze(captureCtx, dir, m, d, it, serial)
		if err != nil {
			it.Error = err.Error()
			fmt.Fprintf(os.Stderr, "%s: %s\n", name, it.Error)
		}
	}
	return it.Frozen, reserved, nil
}

func copyConsole(dst string, serial *os.File) error {
	return copyStream(dst, io.NewSectionReader(serial, 0, math.MaxInt64))
}

func watch(ctx context.Context, o options, uuid string, serial *os.File, started time.Time, inject bool) (observation, bool, error) {
	c := consoleEvidence{profile: o.profile, flap: time.Duration(o.flapMS) * time.Millisecond, leaseTimeout: o.leaseTimeout}
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	var pending string
	buf := make([]byte, 32*1024)
	nextGuestCheck := started
	var persistUntil time.Time
	for {
		elapsed := time.Since(started)
		if !persistUntil.IsZero() && time.Now().After(persistUntil) {
			return c.result(elapsed, false, false), false, nil
		}
		// Drain in bounded chunks so a noisy guest cannot starve deadlines.
		for range 16 {
			n, err := serial.Read(buf)
			if err != nil && !errors.Is(err, io.EOF) {
				return observation{Class: failed, Reason: "read serial log"}, false, err
			}
			if n == 0 {
				break
			}
			pending += string(buf[:n])
			for {
				line, rest, complete := strings.Cut(pending, "\n")
				if !complete {
					break
				}
				c.line(line, elapsed)
				pending = rest
				if o.observe != "" {
					if strings.Contains(line, o.observe) {
						return observation{Class: ok, Reason: "observed marker", SinceBootMS: elapsed.Milliseconds(), Kernel: c.kernel, Systemd: c.version}, false, nil
					}
					continue
				}
				if c.outcome.Class == hit && c.outcome.FlapMS != nil && o.persist > 0 {
					// A flap only counts once carrier stays away; networkd can recover by itself.
					if persistUntil.IsZero() {
						persistUntil = time.Now().Add(o.persist)
					}
					if c.regained {
						out := c.result(elapsed, false, false)
						out.Class, out.Reason = recovered, "carrier or lease returned after the flap"
						return out, false, nil
					}
					continue
				}
				if c.outcome.Class != "" {
					return c.result(elapsed, false, false), false, nil
				}
			}
			if len(pending) > len(buf) {
				pending = ""
			}
		}
		miniReady := c.hasLease || c.hasReady && elapsed-c.readyAt >= o.leaseTimeout
		if inject && (o.profile != "mini" || miniReady) && ctx.Err() == nil {
			c.outcome = observation{Class: hit, Reason: "synthetic test injection", SinceBootMS: elapsed.Milliseconds()}
			return c.result(elapsed, false, false), true, nil
		}
		ended := false
		if ctx.Err() == nil && time.Now().After(nextGuestCheck) {
			probe, cancel := context.WithTimeout(ctx, time.Second)
			state, err := domainState(probe, uuid)
			cancel()
			if err == nil {
				ended = state == "shut off" || state == "crashed"
				if ended {
					// Check once more after the process is gone so we consume its last serial writes.
					return drainStopped(serial, pending, &c, elapsed), false, nil
				}
			}
			nextGuestCheck = time.Now().Add(time.Second)
		}
		if err := ctx.Err(); errors.Is(err, context.Canceled) {
			return observation{Class: failed, Reason: "boot interrupted", Kernel: c.kernel, Systemd: c.version}, false, err
		}
		if result := c.result(elapsed, ctx.Err() != nil, ended); o.observe != "" && !ended && ctx.Err() == nil {
			// Observe mode keeps waiting for its marker.
		} else if result.Class != "" && (persistUntil.IsZero() || ended || ctx.Err() != nil) {
			return result, false, nil
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
}

func drainStopped(serial *os.File, pending string, c *consoleEvidence, elapsed time.Duration) observation {
	tail, _ := io.ReadAll(io.LimitReader(serial, 512*1024))
	for line := range strings.Lines(pending + string(tail)) {
		c.line(line, elapsed)
	}
	return c.result(elapsed, false, true)
}

// waitForMarker polls the console log until marker, followed by its value line, appears or the cap passes.
func waitForMarker(serial *os.File, marker string, limit time.Duration) {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		data, _ := io.ReadAll(io.NewSectionReader(serial, 0, math.MaxInt64))
		if i := strings.Index(string(data), marker); i >= 0 && strings.Contains(string(data[i:]), "\n") {
			rest := string(data[i:])
			if _, after, ok := strings.Cut(rest, "\n"); ok && strings.Contains(after, "\n") {
				return
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
}
