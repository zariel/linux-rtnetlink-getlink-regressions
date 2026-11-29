// SPDX-License-Identifier: GPL-2.0
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

var (
	runIDPattern = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-[0-9a-f]{12}$`)
	uuidPattern  = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	domainSuffix = regexp.MustCompile(`^[1-9][0-9]*$`)
)

func validRunID(id string) bool { return runIDPattern.MatchString(id) }

func ownDomain(id, name string) bool {
	base := prefix + id + "-"
	return validRunID(id) && strings.HasPrefix(name, base) && domainSuffix.MatchString(strings.TrimPrefix(name, base))
}

type runManifest struct {
	ID           string      `json:"run_id"`
	Profile      string      `json:"profile"`
	Kernel       string      `json:"requested_kernel"`
	NetStack     string      `json:"net_stack,omitempty"`
	Started      time.Time   `json:"started"`
	Finished     time.Time   `json:"finished,omitzero"`
	Flags        []string    `json:"flags"`
	Network      networkSpec `json:"network"`
	InterfaceXML string      `json:"interface_xml"`
	Requested    int         `json:"requested_boots"`
	Concurrency  int         `json:"concurrency"`
	MemoryMiB    int         `json:"memory_mib"`
	VCPUs        int         `json:"vcpus"`
	Queues       int         `json:"requested_queues"`
	Vhost        string      `json:"requested_vhost"`
	VhostDevice  bool        `json:"host_has_vhost_net"`
	Emulator     string      `json:"emulator"`
	VirshVersion string      `json:"virsh_version"`
	HostKernel   string      `json:"host_kernel"`
	GuestImage   string      `json:"guest_image,omitempty"`
	Failure      string      `json:"run_error,omitempty"`
}

type iteration struct {
	domainIdentity
	Index int    `json:"iteration"`
	MAC   string `json:"mac"`
	observation
	Synthetic    bool         `json:"synthetic,omitempty"`
	Frozen       bool         `json:"frozen,omitempty"`
	Vhost        string       `json:"effective_vhost,omitempty"`
	Netdev       string       `json:"qemu_netdev,omitempty"`
	InterfaceXML string       `json:"interface_xml,omitempty"`
	Queues       int          `json:"effective_queues,omitempty"`
	Started      time.Time    `json:"started,omitzero"`
	Seconds      float64      `json:"wall_seconds"`
	Error        string       `json:"error,omitempty"`
	Probe        *probeResult `json:"probe,omitempty"`
}

func writeJSON(path string, value any) error {
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(path, append(b, '\n'))
}

func readJSON[T any](path string) (T, error) {
	var val T
	b, err := os.ReadFile(path)
	if err != nil {
		return val, err
	}
	return val, json.Unmarshal(b, &val)
}

func atomicWrite(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".repro-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func lockRun(dir string) (func(), error) {
	lock, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		return nil, fmt.Errorf("run %s is locked: %w", filepath.Base(dir), err)
	}
	return func() { lock.Close() }, nil
}

func readManifest(dir string) (runManifest, error) {
	m, err := readJSON[runManifest](filepath.Join(dir, "run.json"))
	if err == nil && (!validRunID(m.ID) || m.ID != filepath.Base(dir) ||
		m.Network.Name != prefix+m.ID || !uuidPattern.MatchString(m.Network.UUID)) {
		err = fmt.Errorf("run ownership check failed for %s", dir)
	}
	return m, err
}

func controlPath(dir, name string) (string, error) {
	id := filepath.Base(dir)
	if !ownDomain(id, name) {
		return "", errors.New("invalid serial socket owner")
	}
	suffix := strings.TrimPrefix(name, prefix+id+"-")
	base := filepath.Join(dir, "serial")
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	socket := filepath.Join(base, suffix+".sock")
	if len(socket) < 108 {
		return socket, nil
	}
	// A long scratchpad path needs a short AF_UNIX alias. The socket itself
	// remains under the run directory so the alias contains no state.
	alias := socketAlias(dir)
	if err := os.Symlink(base, alias); err != nil {
		existing, readErr := os.Readlink(alias)
		if !errors.Is(err, os.ErrExist) || readErr != nil || existing != base {
			return "", fmt.Errorf("create serial path alias %s: %w", alias, err)
		}
	}
	return filepath.Join(alias, suffix+".sock"), nil
}

func socketAlias(dir string) string { return filepath.Join("/tmp", prefix+filepath.Base(dir)) }

func removeAlias(dir string) error {
	alias := socketAlias(dir)
	target, err := os.Readlink(alias)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || target != filepath.Join(dir, "serial") {
		return fmt.Errorf("serial path alias %s does not belong to this run", alias)
	}
	return os.Remove(alias)
}

func cleanupDomain(ctx context.Context, id string, d domainIdentity) error {
	if !ownDomain(id, d.Name) || !uuidPattern.MatchString(d.UUID) {
		return fmt.Errorf("refusing to clean domain %q outside run %s", d.Name, id)
	}
	list, err := virsh(ctx, "list", "--all", "--name")
	if err != nil {
		return err
	}
	if !hasName(list, d.Name) {
		return nil
	}
	got, err := virsh(ctx, "domuuid", d.Name)
	if err != nil || strings.TrimSpace(got) != d.UUID {
		return errors.Join(fmt.Errorf("domain %s failed UUID ownership check", d.Name), err)
	}
	state, err := domainState(ctx, d.UUID)
	if err != nil {
		return err
	}
	if state != "shut off" {
		if _, err := virsh(ctx, "destroy", d.UUID); err != nil {
			// The guest may have shut itself down between domstate and destroy.
			active, checkErr := virsh(ctx, "list", "--name")
			if checkErr != nil || hasName(active, d.Name) {
				return errors.Join(err, checkErr)
			}
		}
	}
	list, err = virsh(ctx, "list", "--all", "--name")
	if err != nil || !hasName(list, d.Name) {
		return err
	}
	_, err = virsh(ctx, "undefine", d.UUID, "--nvram")
	return err
}

func cleanupNetwork(ctx context.Context, m runManifest) error {
	n := m.Network
	if n.Name != prefix+m.ID || !validRunID(m.ID) || !uuidPattern.MatchString(n.UUID) {
		return fmt.Errorf("refusing to clean network %q", n.Name)
	}
	domains, err := virsh(ctx, "list", "--all", "--name")
	if err != nil {
		return err
	}
	for _, name := range strings.Fields(domains) {
		if ownDomain(m.ID, name) {
			return fmt.Errorf("keep network %s: domain %s still exists", n.Name, name)
		}
	}
	list, err := virsh(ctx, "net-list", "--all", "--name")
	if err != nil || !hasName(list, n.Name) {
		return err
	}
	got, err := virsh(ctx, "net-uuid", n.Name)
	if err != nil || strings.TrimSpace(got) != n.UUID {
		return errors.Join(fmt.Errorf("network %s failed UUID ownership check", n.Name), err)
	}
	active, err := virsh(ctx, "net-list", "--name")
	if err != nil {
		return err
	}
	if hasName(active, n.Name) {
		if _, err := virsh(ctx, "net-destroy", n.UUID); err != nil {
			return err
		}
	}
	_, err = virsh(ctx, "net-undefine", n.UUID)
	return err
}

func hasName(list, name string) bool {
	for _, word := range strings.Fields(list) {
		if word == name {
			return true
		}
	}
	return false
}

func clean(ctx context.Context, state, id string, includeFrozen bool) error {
	if id != "" {
		if !validRunID(id) {
			return errors.New("invalid --run ID")
		}
		return cleanRun(ctx, filepath.Join(state, "runs", id), includeFrozen)
	}
	dirs, err := os.ReadDir(filepath.Join(state, "runs"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var result error
	for _, dir := range dirs {
		if dir.IsDir() && validRunID(dir.Name()) {
			result = errors.Join(result, cleanRun(ctx, filepath.Join(state, "runs", dir.Name()), includeFrozen))
		}
	}
	return result
}

func cleanRun(ctx context.Context, dir string, includeFrozen bool) error {
	unlock, err := lockRun(dir)
	if err != nil {
		return err
	}
	defer unlock()
	m, err := readManifest(dir)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(filepath.Join(dir, "domains"))
	if err != nil {
		return err
	}
	var errs error
	keep := false
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), ".json")
		if !ownDomain(m.ID, name) || entry.Name() != name+".json" {
			continue
		}
		d, err := readJSON[domainIdentity](filepath.Join(dir, "domains", entry.Name()))
		if err != nil || d.Name != name {
			errs = errors.Join(errs, fmt.Errorf("read identity of %s: %w", name, err))
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "hits", name, "retain")); !includeFrozen {
			if err == nil {
				keep = true
				continue
			}
			if !errors.Is(err, os.ErrNotExist) {
				errs = errors.Join(errs, err)
				continue
			}
		}
		if err := cleanupDomain(ctx, m.ID, d); err != nil {
			errs = errors.Join(errs, err)
			continue
		}
		if err := removeOverlay(dir, name); err != nil {
			errs = errors.Join(errs, err)
		}
	}
	if !keep && errs == nil {
		if err := cleanupNetwork(ctx, m); err != nil {
			return err
		}
		return removeAlias(dir)
	}
	return errs
}

func removeOverlay(dir, name string) error {
	err := os.Remove(filepath.Join(dir, "boots", name, "overlay.qcow2"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func cleanupCommands(dir string, m runManifest, name string) {
	if name != "" {
		fmt.Printf("virsh -c %s destroy %s\nvirsh -c %s undefine %s --nvram\n", uri, name, uri, name)
	}
	fmt.Printf("virsh -c %s net-destroy %s\nvirsh -c %s net-undefine %s\n", uri, m.Network.Name, uri, m.Network.Name)
	fmt.Printf("repro clean --state %s --run %s --include-frozen\n", shellQuote(filepath.Dir(filepath.Dir(dir))), m.ID)
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
