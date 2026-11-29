// SPDX-License-Identifier: GPL-2.0
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type hitRecord struct {
	RunID   string `json:"run_id"`
	Profile string `json:"profile"`
	iteration
	CaptureErrors []string `json:"capture_errors,omitempty"`
}

func freeze(ctx context.Context, dir string, m runManifest, d domainSpec, it iteration, serial *os.File) (bool, error) {
	hitDir := filepath.Join(dir, "hits", d.Name)
	if err := os.Mkdir(hitDir, 0700); err != nil {
		return false, err
	}
	retain := filepath.Join(hitDir, "retain")
	// Record the retention decision before libvirt can leave a paused guest behind.
	if err := atomicWrite(retain, nil); err != nil {
		return false, err
	}
	it.Frozen = true
	record := hitRecord{RunID: m.ID, Profile: m.Profile, iteration: it}
	if err := writeJSON(filepath.Join(hitDir, "hit.json"), record); err != nil {
		return false, errors.Join(err, os.Remove(retain))
	}
	suspend, cancel := context.WithTimeout(ctx, 10*time.Second)
	_, err := virsh(suspend, "suspend", d.UUID)
	cancel()
	if err != nil {
		record.Frozen = false
		record.CaptureErrors = []string{err.Error()}
		return false, errors.Join(err, os.Remove(retain), writeJSON(filepath.Join(hitDir, "hit.json"), record))
	}
	fmt.Printf("%s retained %s at %s\n", it.Class, d.Name, hitDir)
	cleanupCommands(dir, m, d.Name)

	addError := func(label string, err error) {
		if err != nil {
			record.CaptureErrors = append(record.CaptureErrors, label+": "+err.Error())
		}
	}
	capture := func(file, executable string, args ...string) string {
		probe, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		var text string
		var err error
		if executable == "virsh" {
			text, err = virsh(probe, args...)
		} else {
			text, err = command(probe, executable, args...)
		}
		addError(file, err)
		if err != nil {
			text += "\n" + err.Error() + "\n"
		}
		addError(file, atomicWrite(filepath.Join(hitDir, file), []byte(text)))
		return text
	}

	capture("domain.xml", "virsh", "dumpxml", d.UUID)
	addError("serial.log", copyConsole(filepath.Join(hitDir, "serial.log"), serial))
	ifaces := capture("domiflist.txt", "virsh", "domiflist", d.UUID)
	capture("domifstat.txt", "virsh", "domifstat", d.UUID, d.MAC)
	capture("domif-getlink.txt", "virsh", "domif-getlink", d.UUID, d.MAC)
	for _, query := range []string{"network", "qtree", "status"} {
		capture("qemu-"+query+".txt", "virsh", "qemu-monitor-command", d.UUID, "--hmp", "info "+query)
	}
	bridge := m.Network.Bridge
	capture("bridge-ip.txt", "ip", "-d", "link", "show", "dev", bridge)
	capture("bridge-link.txt", "bridge", "link", "show", "master", bridge)
	capture("bridge-fdb.txt", "bridge", "fdb", "show", "br", bridge)
	if tap := interfaceTap(ifaces, d.MAC); tap != "" {
		capture("tap-ip.txt", "ip", "-d", "link", "show", "dev", tap)
		capture("tap-bridge-link.txt", "bridge", "link", "show", "dev", tap)
		capture("tap-fdb.txt", "bridge", "fdb", "show", "dev", tap)
		capture("tap-ethtool-stats.txt", "ethtool", "-S", tap)
		capture("tap-ethtool-features.txt", "ethtool", "-k", tap)
	} else {
		addError("tap", errors.New("domain interface list did not identify the guest tap"))
	}
	capture("dhcp-leases.txt", "virsh", "net-dhcp-leases", m.Network.UUID, "--mac", d.MAC)
	for _, suffix := range []string{".status", ".leases"} {
		source := filepath.Join("/var/lib/libvirt/dnsmasq", bridge+suffix)
		addError(source, copyFile(filepath.Join(hitDir, bridge+suffix), source))
	}
	dhcp, cancel := context.WithTimeout(ctx, 5*time.Second)
	log, err := command(dhcp, "journalctl", "--since", it.Started.Format(time.RFC3339), "--no-pager",
		"--identifier=dnsmasq-dhcp", "--identifier=dnsmasq", "--grep", d.MAC)
	cancel()
	addError("dnsmasq.log", err)
	addError("dnsmasq.log", atomicWrite(filepath.Join(hitDir, "dnsmasq.log"), []byte(log)))

	// libvirt writes as another user; a pre-created file keeps the dump readable by the invoking user.
	_ = os.WriteFile(filepath.Join(hitDir, "memory.elf"), nil, 0o644)
	_, err = virsh(ctx, "dump", d.UUID, filepath.Join(hitDir, "memory.elf"), "--memory-only", "--format=elf")
	addError("memory.elf", err)
	if d.Overlay != "" {
		addError("overlay.qcow2", copyFile(filepath.Join(hitDir, "overlay.qcow2"), d.Overlay))
	}
	if len(record.CaptureErrors) > 0 {
		fmt.Fprintf(os.Stderr, "%s: %d capture gaps recorded in hit.json\n", d.Name, len(record.CaptureErrors))
	}
	return true, writeJSON(filepath.Join(hitDir, "hit.json"), record)
}

func interfaceTap(list, mac string) string {
	for line := range strings.Lines(list) {
		fields := strings.Fields(line)
		if len(fields) != 5 {
			continue
		}
		if address, err := net.ParseMAC(fields[4]); err == nil && address.String() == mac && fields[0] != "-" {
			return fields[0]
		}
	}
	return ""
}
