// SPDX-License-Identifier: GPL-2.0
package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
)

// prepareSysd boots a prebuilt runtime root with systemd-networkd and udev, so the
// guest takes the same interface-rename and carrier path as a runtime boot.
// The state disk only has to carry the partition labels the runtime mounts.
func prepareSysd(ctx context.Context, o options) (artifacts, error) {
	mkosi := filepath.Join(o.root, "_build/mkosi")
	a := artifacts{
		kernel:   filepath.Join(mkosi, o.imagePrefix+".vmlinuz"),
		initrd:   filepath.Join(mkosi, o.imagePrefix+".initrd"),
		rootDisk: filepath.Join(mkosi, o.imagePrefix+".squashfs"),
	}
	for _, p := range []string{a.kernel, a.initrd, a.rootDisk} {
		if err := regularFile(p); err != nil {
			return a, err
		}
	}
	inputs := []string{a.rootDisk}
	if o.kernelImage != "" {
		inputs = append(inputs, o.kernelImage)
		if o.initrdOverlay != "" {
			inputs = append(inputs, o.initrdOverlay)
		}
	}
	dir, err := cacheDir(o, inputs, []byte(stateDiskScript))
	if err != nil {
		return a, err
	}
	if o.kernelImage != "" {
		// A custom kernel boots the runtime initrd with its modules appended as a second cpio.
		a.kernel = o.kernelImage
		if o.initrdOverlay != "" {
			a.initrd = filepath.Join(dir, "initrd-overlay")
			if err := buildCached(dir, a.initrd, func(stage string) error {
				tmp := filepath.Join(stage, "initrd")
				out, err := os.Create(tmp)
				if err != nil {
					return err
				}
				for _, p := range []string{filepath.Join(mkosi, o.imagePrefix+".initrd"), o.initrdOverlay} {
					in, err := os.Open(p)
					if err != nil {
						out.Close()
						return err
					}
					_, err = io.Copy(out, in)
					in.Close()
					if err != nil {
						out.Close()
						return err
					}
				}
				if err := out.Close(); err != nil {
					return err
				}
				return os.Rename(tmp, a.initrd)
			}); err != nil {
				return a, err
			}
		}
	}
	a.stateBase = filepath.Join(dir, "state-base.qcow2")
	return a, buildCached(dir, a.stateBase, func(stage string) error {
		script := filepath.Join(stage, "build.sh")
		if err := os.WriteFile(script, []byte(stateDiskScript), 0o700); err != nil {
			return err
		}
		cmd := tool(ctx, []string{"nixpkgs#util-linux", "nixpkgs#dosfstools", "nixpkgs#e2fsprogs", "nixpkgs#qemu"}, "sh", script, stage)
		if out, err := cmd.CombinedOutput(); err != nil {
			return &execError{err: err, out: out}
		}
		return os.Rename(filepath.Join(stage, "state-base.qcow2"), a.stateBase)
	})
}

type execError struct {
	err error
	out []byte
}

func (e *execError) Error() string { return e.err.Error() + ": " + string(e.out) }

const stateDiskScript = `set -eu
cd "$1"
truncate -s 256M base.raw
printf 'label: gpt\nstart=2048, size=65536, type=C12A7328-F81F-11D2-BA4B-00A0C93EC93B, name=REPRO_ESP\nstart=133120, size=, type=0FC63DAF-8483-4472-8E49-6D6C5D6EAD63, name=REPRO_STATE\n' | sfdisk base.raw >/dev/null
truncate -s 32M esp.img; mkfs.vfat esp.img >/dev/null
truncate -s 120M st.img; mke2fs -q -t ext4 st.img
dd if=esp.img of=base.raw bs=512 seek=2048 conv=notrunc status=none
dd if=st.img of=base.raw bs=512 seek=133120 conv=notrunc status=none
qemu-img convert -O qcow2 base.raw state-base.qcow2
`
