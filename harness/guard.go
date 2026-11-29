// SPDX-License-Identifier: GPL-2.0
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// maxHostSlots caps concurrent guests across every harness process on the
// host, so diagnostics never compete with the project's own VM gates.
var maxHostSlots = hostSlots()

// hostSlots is 4 unless GETLINK_SLOTS raises it for a host dedicated to the harness.
func hostSlots() int {
	if n, err := strconv.Atoi(os.Getenv("GETLINK_SLOTS")); err == nil && n > 0 {
		return n
	}
	return 4
}

// acquireSlot waits for a free host-wide slot and for any other VM work on the
// host (non-harness domains or a vmtest gate) to finish. The returned release
// must be called when the guest is gone. Slots are flock files, so a crashed
// harness frees them automatically.
func acquireSlot(ctx context.Context) (func(), error) {
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("getlink-slots-%d", os.Getuid()))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	for {
		if !otherVMWork(ctx) {
			for i := range maxHostSlots {
				f, err := os.OpenFile(filepath.Join(dir, fmt.Sprintf("slot-%d", i)), os.O_CREATE|os.O_RDWR, 0o600)
				if err != nil {
					return nil, err
				}
				if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
					return func() { f.Close() }, nil
				}
				f.Close()
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

// otherVMWork reports running libvirt domains that this harness does not own,
// or a running vmtest gate. A failed probe counts as busy.
func otherVMWork(ctx context.Context) bool {
	probe, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := virsh(probe, "list", "--name", "--state-running")
	if err != nil {
		return true
	}
	for name := range strings.Lines(out) {
		if name = strings.TrimSpace(name); name != "" && !strings.HasPrefix(name, prefix) {
			return true
		}
	}
	// Match the gate script by the start of its command line: a looser match also hits any shell whose arguments merely mention it.
	return exec.CommandContext(probe, "pgrep", "-f", `^(\S+ )?\S*scripts/vmtest-run( |$)`).Run() == nil ||
		exec.CommandContext(probe, "pgrep", "-x", "vmtest.test").Run() == nil
}
