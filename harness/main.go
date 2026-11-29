// SPDX-License-Identifier: GPL-2.0
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	prefix   = "getlink-"
	uri      = "qemu:///system"
	emulator = "/run/libvirt/nix-emulators/qemu-system-x86_64"
	ovmf     = "/run/libvirt/nix-ovmf/edk2-x86_64-code.fd"
)

type options struct {
	probe, observe, userData, guestCmdline, nlrace, nlraceC, kernelImage, initrdOverlay, state, root, installerKernel, installerInitrd, rpmDir, imagePrefix string
	profile, kernel, image, seed, stack, vhost, nic, cmdline                                                                                                string
	count, concurrency, mem, vcpus, queues, rx, tx, maxFrozen, inject, flapMS, cycles                                                                       int
	timeout, leaseTimeout, persist, controlWait                                                                                                             time.Duration
	stop, hold, rename, noIfnames, debugShell, networkdDebug, trace, traceDump, taintProbe                                                                  bool
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := dispatch(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "repro:", err)
		os.Exit(1)
	}
}

func dispatch(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println("usage: repro {prepare|run|report|clean|bounce} [flags]")
		return nil
	}
	action := args[0]
	f := flag.NewFlagSet(action, flag.ContinueOnError)
	o := options{}
	f.StringVar(&o.state, "state", ".state", "state directory")
	var runID, hit, recovery string
	var includeFrozen bool
	switch action {
	case "prepare", "run":
		f.StringVar(&o.profile, "profile", "mini", "mini, osimage, sysd or fedora")
		f.StringVar(&o.kernel, "kernel", "7.3.4", "7.3.4, 7.3.3, lts, or 7.2.11")
		f.StringVar(&o.root, "os-root", os.Getenv("OS_ROOT"), "checkout with OS build artifacts")
		f.StringVar(&o.imagePrefix, "image-prefix", "runtime-root", "sysd: file name prefix of the OS image artifacts under _build/mkosi")
		f.StringVar(&o.installerKernel, "installer-kernel", "", "override installer vmlinuz")
		f.StringVar(&o.installerInitrd, "installer-initrd", "", "override installer initrd")
		f.StringVar(&o.nlraceC, "nlrace-c", "", "mini: static nlrace.c binary to include in the initrd (repro.nlc=SECONDS)")
		f.BoolVar(&o.taintProbe, "taint-probe", false, "ubuntu profile: keep an ok guest alive up to 30 s until the console shows R-TAINT-END (a user-data runcmd prints the taint)")
		f.StringVar(&o.guestCmdline, "guest-cmdline", "", "ubuntu profile: replace the whole kernel command line (for other cloud images)")
		f.StringVar(&o.userData, "user-data", "", "ubuntu: cloud-init user-data file for the seed")
		f.StringVar(&o.observe, "observe", "", "run mode: ignore carrier classification and wait for this console marker (or the timeout)")
		f.StringVar(&o.kernelImage, "kernel-image", "", "sysd: boot this kernel image instead of the runtime root's")
		f.StringVar(&o.initrdOverlay, "initrd-overlay", "", "sysd: cpio appended to the runtime initrd (modules for --kernel-image)")
		f.StringVar(&o.rpmDir, "kernel-rpms", "", "override directory of kernel RPM sets")
		f.StringVar(&o.nlrace, "nlrace", "", "mini: static nlrace binary to include in the initrd (used with --extra-cmdline repro.nlrace=N)")
		f.StringVar(&o.image, "image", "", "Fedora qcow2 base image")
		f.StringVar(&o.seed, "seed", "", "override generated NoCloud ISO")
		f.StringVar(&o.stack, "net-stack", "NetworkManager", "Fedora NetworkManager or networkd")
		if action == "run" {
			f.IntVar(&o.count, "count", 1, "number of fresh boots")
			f.IntVar(&o.concurrency, "concurrency", 6, "maximum boots in flight")
			f.IntVar(&o.mem, "mem", 1024, "guest memory in MiB")
			f.IntVar(&o.vcpus, "vcpus", 2, "guest CPU count, raised to match explicit queues")
			f.IntVar(&o.queues, "queues", 0, "virtio queue pairs (0 omits the setting)")
			f.IntVar(&o.rx, "rx-queue-size", 0, "optional receive ring size")
			f.IntVar(&o.tx, "tx-queue-size", 0, "optional transmit ring size")
			f.IntVar(&o.maxFrozen, "max-frozen", 3, "maximum retained frozen hits")
			f.IntVar(&o.inject, "inject-hit-every", 0, "")
			f.IntVar(&o.flapMS, "flap-ms", 200, "maximum gain-to-loss interval in ms")
			f.DurationVar(&o.timeout, "timeout", 60*time.Second, "total deadline per boot")
			f.DurationVar(&o.leaseTimeout, "lease-timeout", 0, "deadline from first guest NIC evidence (mini 12s, osimage 15s, fedora 25s)")
			f.DurationVar(&o.persist, "persist", 3*time.Second, "a flap counts as a hit only if carrier and lease stay away this long (0 freezes at the flap)")
			f.StringVar(&o.probe, "probe", "", "sysd hold mode: on a persistent hit keep the guest running, wait 60s untouched, then apply control, networkctl-up, networkctl-reconfigure, networkctl-down-up, ip-link or domif-setlink (needs --debug-shell for the guest commands)")
			f.DurationVar(&o.controlWait, "control-wait", 10*time.Minute, "how long the control probe watches an untouched hit")
			f.StringVar(&o.vhost, "vhost", "default", "on, off, or default")
			f.StringVar(&o.nic, "nic-model", "virtio", "virtio or virtio-non-transitional")
			f.StringVar(&o.cmdline, "extra-cmdline", "", "extra direct-boot kernel arguments")
			f.BoolVar(&o.stop, "stop-on-hit", false, "stop launching after the first hit")
			f.BoolVar(&o.hold, "hold", false, "enable a mini shell on ttyS0")
			f.IntVar(&o.cycles, "cycles", 0, "mini: bounce the link this many times per boot and require carrier each time")
			f.BoolVar(&o.rename, "rename", false, "mini: rename the NIC while down in each --cycles iteration")
			f.BoolVar(&o.noIfnames, "no-ifnames", false, "sysd: boot with net.ifnames=0 so the NIC is never renamed")
			f.BoolVar(&o.debugShell, "debug-shell", false, "sysd: expose a root shell on a second serial port (for bounce and inspection)")
			f.BoolVar(&o.networkdDebug, "networkd-debug", false, "sysd: log networkd at debug level to the console")
			f.BoolVar(&o.trace, "trace", false, "sysd: boot-time kprobes on the netlink, carrier, linkwatch and virtio-net paths, recorded in the guest trace buffer")
			f.BoolVar(&o.traceDump, "trace-dump", false, "with --trace: dump the trace buffer to the console through sysrq-z on every ok boot (selftest)")
			f.Usage = func() {
				fmt.Fprintln(f.Output(), "usage: repro run [flags]")
				var defaults strings.Builder
				out := f.Output()
				f.SetOutput(&defaults)
				f.PrintDefaults()
				f.SetOutput(out)
				for _, line := range strings.SplitAfter(defaults.String(), "\n") {
					if !strings.Contains(line, "-inject-hit-every") {
						fmt.Fprint(out, line)
					}
				}
			}
		}
	case "clean", "report":
		f.StringVar(&runID, "run", "", "run ID")
		if action == "clean" {
			f.BoolVar(&includeFrozen, "include-frozen", false, "destroy and undefine retained hits")
		}
	case "bounce":
		f.StringVar(&hit, "hit", "", "path to a retained mini hit")
		f.StringVar(&recovery, "action", "link-bounce", "link-bounce, rebind, or none")
	default:
		return fmt.Errorf("unknown command %q", action)
	}

	if err := f.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if f.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments: %v", f.Args())
	}
	var err error
	o.state, err = filepath.Abs(o.state)
	if err != nil {
		return err
	}
	if action == "prepare" || action == "run" {
		if err := os.MkdirAll(o.state, 0700); err != nil {
			return err
		}
	}
	if real, err := filepath.EvalSymlinks(o.state); err == nil {
		o.state = real
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if action == "bounce" {
		return bounce(ctx, hit, recovery)
	}
	if action == "clean" {
		return clean(ctx, o.state, runID, includeFrozen)
	}
	if action == "report" {
		if !validRunID(runID) {
			return errors.New("report requires a valid --run ID")
		}
		dir := filepath.Join(o.state, "runs", runID)
		unlock, err := lockRun(dir)
		if err != nil {
			return err
		}
		defer unlock()
		_, err = writeReport(dir)
		return err
	}
	if err := o.validate(action); err != nil {
		return err
	}
	a, err := prepare(ctx, o)
	if err != nil {
		return err
	}
	if action == "prepare" {
		fmt.Printf("kernel=%s\ninitrd=%s\nseed=%s\n", a.kernel, a.initrd, a.seed)
		return nil
	}
	return run(ctx, o, a, args[1:])
}

func (o *options) validate(action string) error {
	if !slices.Contains([]string{"mini", "osimage", "fedora", "sysd", "ubuntu"}, o.profile) {
		return fmt.Errorf("unknown profile %q", o.profile)
	}
	if !slices.Contains([]string{"7.3.4", "7.3.3", "lts", "7.2.11"}, o.kernel) {
		return fmt.Errorf("unknown kernel %q", o.kernel)
	}
	o.stack = strings.ToLower(o.stack)
	if o.stack != "networkmanager" && (o.stack != "networkd" || o.profile != "fedora") {
		return errors.New("--net-stack networkd is available for fedora")
	}
	if o.profile == "fedora" && (o.kernel != "7.3.4" || o.cmdline != "") {
		return errors.New("the Fedora image supplies its own kernel and boot arguments")
	}
	if o.profile == "fedora" && o.seed != "" && o.stack != "networkmanager" {
		return errors.New("--seed supplies the network configuration and cannot be combined with --net-stack")
	}

	if o.root != "" {
		if o.installerKernel == "" {
			o.installerKernel = filepath.Join(o.root, "_build/mkosi/installer.vmlinuz")
		}
		if o.installerInitrd == "" {
			o.installerInitrd = filepath.Join(o.root, "_build/mkosi/installer.initrd")
		}
		if o.rpmDir == "" {
			o.rpmDir = filepath.Join(o.root, "_build/mkosi/kernel-rpms")
		}
	}
	if o.profile == "osimage" && (o.installerInitrd == "" || (o.kernel == "7.3.4" && o.installerKernel == "")) ||
		(o.profile == "mini" || (o.profile == "osimage" && o.kernel != "7.3.4")) && o.rpmDir == "" ||
		o.profile == "sysd" && o.root == "" {
		return errors.New("set --os-root or OS_ROOT, or pass all required artifact paths")
	}
	for _, path := range []*string{&o.installerKernel, &o.installerInitrd, &o.rpmDir, &o.image, &o.seed} {
		if *path != "" {
			var err error
			*path, err = filepath.Abs(*path)
			if err != nil {
				return err
			}
		}
	}
	if action == "prepare" {
		return nil
	}
	if o.profile == "sysd" && o.kernel != "7.3.4" {
		return errors.New("sysd boots the runtime root, which carries kernel 7.3.4 only")
	}
	if o.profile == "ubuntu" && (o.image == "" || o.kernelImage == "") {
		return errors.New("ubuntu requires --image PATH and --kernel-image PATH")
	}
	if o.profile == "fedora" && o.image == "" {
		return errors.New("fedora run requires --image PATH")
	}
	if o.hold && o.profile != "mini" {
		return errors.New("--hold is available for mini")
	}
	if o.count < 1 || o.concurrency < 1 || o.mem < 128 || o.mem > 1048576 || o.vcpus < 1 ||
		o.queues < 0 || o.vcpus > 1024 || o.queues > 1024 || o.rx < 0 || o.tx < 0 ||
		o.concurrency > maxHostSlots || o.maxFrozen < 0 || o.inject < 0 || o.flapMS <= 0 || o.flapMS > 60000 || o.timeout <= 0 || o.leaseTimeout < 0 {
		return errors.New("invalid boot count, resources, queue settings, or timeout")
	}
	if !slices.Contains([]string{"on", "off", "default"}, o.vhost) ||
		!slices.Contains([]string{"virtio", "virtio-non-transitional"}, o.nic) {
		return errors.New("invalid --vhost or --nic-model")
	}
	if o.leaseTimeout == 0 {
		o.leaseTimeout = map[string]time.Duration{"mini": 12 * time.Second, "osimage": 15 * time.Second, "sysd": 15 * time.Second, "ubuntu": 40 * time.Second, "fedora": 25 * time.Second}[o.profile]
	}
	o.vcpus = max(2, o.vcpus, o.queues)
	return nil
}

func command(ctx context.Context, name string, args ...string) (string, error) {
	exe := exec.CommandContext(ctx, name, args...)
	exe.Env = append(os.Environ(), "LC_ALL=C")
	out, err := exe.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func tool(ctx context.Context, packages []string, name string, args ...string) *exec.Cmd {
	if _, err := exec.LookPath(name); err == nil {
		return exec.CommandContext(ctx, name, args...)
	}
	nixArgs := append([]string{"shell", "--option", "builders", ""}, packages...)
	nixArgs = append(nixArgs, "-c", name)
	return exec.CommandContext(ctx, "nix", append(nixArgs, args...)...)
}

func copyFile(dst, src string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	return copyStream(dst, in)
}

func copyStream(dst string, in io.Reader) (err error) {
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	_, err = io.Copy(out, in)
	return err
}
