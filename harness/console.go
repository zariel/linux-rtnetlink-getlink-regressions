// SPDX-License-Identifier: GPL-2.0
package main

import (
	"context"
	"io"
	"os/exec"
)

// guestConsole attaches to a guest's second UART through libvirt. The guest
// runs as another user, so its own chardev socket is not writable from here;
// virsh needs a terminal, which script(1) supplies.
type guestConsole struct {
	io.Reader
	io.Writer
	cmd *exec.Cmd
	in  io.Closer
}

func openGuestConsole(ctx context.Context, name string) (*guestConsole, error) {
	cmd := tool(ctx, []string{"nixpkgs#util-linux"}, "script", "-qefc", "virsh -c "+uri+" console --force "+shellQuote(name)+" serial1", "/dev/null")
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &guestConsole{Reader: out, Writer: in, cmd: cmd, in: in}, nil
}

func (c *guestConsole) Close() error {
	c.in.Close()
	c.cmd.Process.Kill()
	return c.cmd.Wait()
}
