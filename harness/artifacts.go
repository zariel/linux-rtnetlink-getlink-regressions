// SPDX-License-Identifier: GPL-2.0
package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

//go:embed mini-init
var miniInit []byte

//go:embed fedora-user-data
var fedoraUserData string

type artifacts struct {
	kernel, initrd, seed, rootDisk, stateBase string
}

func prepare(ctx context.Context, o options) (artifacts, error) {
	var a artifacts
	if o.profile == "sysd" {
		return prepareSysd(ctx, o)
	}
	if o.profile == "ubuntu" {
		return prepareUbuntu(ctx, o)
	}
	if o.profile == "fedora" {
		if o.image != "" {
			if err := regularFile(o.image); err != nil {
				return a, err
			}
		}
		if o.seed != "" {
			a.seed = o.seed
			return a, regularFile(o.seed)
		}
		return prepareSeed(ctx, o)
	}
	if o.profile == "osimage" {
		if err := regularFile(o.installerInitrd); err != nil {
			return a, err
		}
		if o.kernel == "7.3.4" {
			a = artifacts{kernel: o.installerKernel, initrd: o.installerInitrd}
			return a, regularFile(a.kernel)
		}
	}

	if o.profile == "mini" && o.kernelImage != "" {
		return prepareMiniKernel(ctx, o)
	}

	rpms, err := findRPMs(o.rpmDir, o.kernel)
	if err != nil {
		return a, err
	}
	inputs := slices.Clone(rpms)
	if o.profile == "osimage" {
		inputs = append(inputs, o.installerInitrd)
	}
	if o.nlrace != "" {
		inputs = append(inputs, o.nlrace)
	}
	cache, err := cacheDir(o, inputs, miniInit)
	if err != nil {
		return a, err
	}
	a = artifacts{kernel: filepath.Join(cache, "vmlinuz"), initrd: filepath.Join(cache, "initrd")}
	err = buildCached(cache, a.initrd, func(stage string) error {
		release, err := extractRPMs(ctx, stage, rpms)
		if err != nil {
			return err
		}
		modules := filepath.Join(stage, "usr/lib/modules", release)
		if err := copyFile(a.kernel, filepath.Join(modules, "vmlinuz")); err != nil {
			return err
		}
		archiveRoot := stage
		if o.profile == "mini" {
			archiveRoot = filepath.Join(stage, "mini")
			if err := stageMini(ctx, archiveRoot, modules); err != nil {
				return err
			}
			if o.nlrace != "" {
				dst := filepath.Join(archiveRoot, "bin/nlrace")
				if err := copyFile(dst, o.nlrace); err != nil {
					return err
				}
				if err := os.Chmod(dst, 0o755); err != nil {
					return err
				}
			}
		} else {
			archiveRoot = filepath.Join(stage, "append")
			target := filepath.Join(archiveRoot, "usr/lib/modules")
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
			if err := os.Rename(modules, filepath.Join(target, release)); err != nil {
				return err
			}
		}
		tmp := filepath.Join(stage, "initrd")
		if err := writeInitrd(ctx, tmp, archiveRoot, o.installerInitrd, o.profile == "osimage"); err != nil {
			return err
		}
		return os.Rename(tmp, a.initrd)
	})
	return a, err
}

func regularFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	return nil
}

func cacheDir(o options, inputs []string, content []byte) (string, error) {
	hash := sha256.New()
	fmt.Fprintf(hash, "virtio-repro/1\n%s\n%s\n%s\n", o.profile, o.kernel, o.stack)
	hash.Write(content)
	for _, name := range inputs {
		fi, err := os.Stat(name)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(hash, "\n%s %d %d", name, fi.Size(), fi.ModTime().UnixNano())
	}
	return filepath.Join(o.state, "cache", fmt.Sprintf("%s-%s-%x", o.profile, o.kernel, hash.Sum(nil)[:10])), nil
}

func buildCached(dir, output string, build func(stage string) error) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	if err := regularFile(output); err == nil {
		return nil
	}
	stage, err := os.MkdirTemp(dir, "build-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	return build(stage)
}

func findRPMs(dir, kernel string) ([]string, error) {
	release := map[string]string{"7.3.4": "7.3.4-300.fc45", "7.3.3": "7.3.3-300.fc45", "lts": "6.18.60-", "7.2.11": "7.2.11-"}[kernel]
	pin := map[string]string{"7.3.4": "78cda9bd", "7.3.3": "aa73f605", "lts": "20d096e4", "7.2.11": "d6181e84"}[kernel]
	stem := "kernel-"
	if kernel == "lts" {
		stem = "kernel-longterm-"
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("find RPMs for %s: %w", kernel, err)
	}
	var candidates [][]string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		var rpms []string
		for _, flavor := range []string{"core", "modules-core", "modules"} {
			matches, err := filepath.Glob(filepath.Join(dir, e.Name(), stem+flavor+"-"+release+"*.x86_64.rpm"))
			if err != nil {
				return nil, err
			}
			if len(matches) != 1 {
				break
			}
			rpms = append(rpms, matches[0])
		}
		if len(rpms) == 3 {
			if strings.HasPrefix(e.Name(), pin) {
				return rpms, nil
			}
			candidates = append(candidates, rpms)
		}
	}
	if len(candidates) != 1 {
		return nil, fmt.Errorf("expected one complete %s RPM set in %s, found %d", release, dir, len(candidates))
	}
	return candidates[0], nil
}

func extractRPMs(ctx context.Context, stage string, rpms []string) (string, error) {
	args := []string{"-o", "pipefail", "-c",
		`for package; do rpm2cpio "$package" | cpio -idm --quiet --no-absolute-filenames || exit; done`, "extract"}
	args = append(args, rpms...)
	exe := exec.CommandContext(ctx, "bash", args...)
	if _, err := exec.LookPath("rpm2cpio"); err != nil {
		exe = exec.CommandContext(ctx, "nix", append([]string{"shell", "--option", "builders", "", "nixpkgs#rpm", "nixpkgs#cpio", "-c", "bash"}, args...)...)
	} else if _, err := exec.LookPath("cpio"); err != nil {
		exe = exec.CommandContext(ctx, "nix", append([]string{"shell", "--option", "builders", "", "nixpkgs#rpm", "nixpkgs#cpio", "-c", "bash"}, args...)...)
	}
	exe.Dir = stage
	if out, err := exe.CombinedOutput(); err != nil {
		return "", fmt.Errorf("extract RPMs: %w: %s", err, out)
	}
	lib := filepath.Join(stage, "usr/lib/modules")
	releases, err := os.ReadDir(lib)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(lib), 0755); err != nil {
			return "", err
		}
		if err := os.Rename(filepath.Join(stage, "lib/modules"), lib); err != nil {
			return "", err
		}
		releases, err = os.ReadDir(lib)
	}
	if err != nil {
		return "", err
	}
	if len(releases) != 1 || !releases[0].IsDir() {
		return "", fmt.Errorf("expected one kernel release directory under %s", lib)
	}
	release := releases[0].Name()
	// depmod may look under /lib even when the RPMs use the merged /usr layout.
	legacyLib := filepath.Join(stage, "lib")
	if err := os.MkdirAll(legacyLib, 0755); err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(legacyLib, "modules")); errors.Is(err, os.ErrNotExist) {
		if err := os.Symlink("../usr/lib/modules", filepath.Join(legacyLib, "modules")); err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}
	exe = tool(ctx, []string{"nixpkgs#kmod"}, "depmod", "-b", stage, release)
	if out, err := exe.CombinedOutput(); err != nil {
		return "", fmt.Errorf("depmod %s: %w: %s", release, err, out)
	}
	return release, nil
}

func stageMini(ctx context.Context, root, modules string) error {
	if err := stageBusybox(ctx, root); err != nil {
		return err
	}
	ordered, err := moduleOrder(modules)
	if err != nil {
		return err
	}
	return stageModules(ctx, root, modules, ordered)
}

func stageBusybox(ctx context.Context, root string) error {
	for _, p := range []string{"bin", "dev", "proc", "sys", "run", "modules", "tmp"} {
		if err := os.MkdirAll(filepath.Join(root, p), 0755); err != nil {
			return err
		}
	}
	busybox, err := command(ctx, "nix", "build", "--option", "builders", "", "--no-link", "--print-out-paths", "nixpkgs#pkgsStatic.busybox")
	if err != nil {
		return err
	}
	// Nix may print diagnostics before the output path.
	paths := strings.Fields(busybox)
	if len(paths) == 0 {
		return errors.New("nix did not print a static busybox output")
	}
	dst := filepath.Join(root, "bin/busybox")
	if err := copyFile(dst, filepath.Join(paths[len(paths)-1], "bin/busybox")); err != nil {
		return err
	}
	if err := os.Chmod(dst, 0755); err != nil {
		return err
	}
	return os.Symlink("busybox", filepath.Join(root, "bin/sh"))
}

func stageModules(ctx context.Context, root, modules string, ordered []string) error {
	var loads []string
	for _, mod := range ordered {
		base := strings.Split(filepath.Base(mod), ".ko")[0] + ".ko"
		dst := filepath.Join(root, "modules", base)
		src := filepath.Join(modules, mod)
		if err := decompressModule(ctx, src, dst); err != nil {
			return err
		}
		loads = append(loads, "/modules/"+base)
	}
	// The dummy device lets nlrace toggle carrier without virtio; it is loaded on demand.
	if err := filepath.WalkDir(modules, func(path string, d fs.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(d.Name(), "dummy.ko") {
			return decompressModule(ctx, path, filepath.Join(root, "modules/dummy.ko"))
		}
		return err
	}); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, "modules/load"), []byte(strings.Join(loads, "\n")+"\n"), 0644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, "init"), miniInit, 0755)
}

func moduleOrder(dir string) ([]string, error) {
	deps := map[string][]string{}
	byName := map[string]string{}
	depData, err := os.ReadFile(filepath.Join(dir, "modules.dep"))
	if err != nil {
		return nil, err
	}
	for line := range strings.Lines(string(depData)) {
		name, children, ok := strings.Cut(line, ":")
		if ok {
			deps[name] = strings.Fields(children)
			byName[moduleName(name)] = name
		}
	}
	built, err := os.ReadFile(filepath.Join(dir, "modules.builtin"))
	if err != nil {
		return nil, err
	}
	builtin := map[string]bool{}
	for _, mod := range strings.Fields(string(built)) {
		builtin[moduleName(mod)] = true
	}
	var ordered []string
	visited := map[string]bool{}
	var visit func(string)
	visit = func(mod string) {
		if visited[mod] {
			return
		}
		visited[mod] = true
		for _, dep := range deps[mod] {
			visit(dep)
		}
		ordered = append(ordered, mod)
	}
	for _, name := range []string{"virtio_pci", "virtio_net", "af_packet"} {
		if mod := byName[name]; mod != "" {
			visit(mod)
		} else if !builtin[name] && name != "af_packet" {
			return nil, fmt.Errorf("%s missing from modules.dep and modules.builtin in %s", name, dir)
		}
	}
	return ordered, nil
}

func moduleName(path string) string {
	stem, _, _ := strings.Cut(filepath.Base(path), ".ko")
	return strings.ReplaceAll(stem, "-", "_")
}

func decompressModule(ctx context.Context, src, dst string) (err error) {
	ext := filepath.Ext(src)
	if ext == ".ko" {
		return copyFile(dst, src)
	}
	pkg := map[string]string{".zst": "zstd", ".xz": "xz", ".gz": "gzip"}[ext]
	if pkg == "" {
		return fmt.Errorf("unsupported module compression: %s", src)
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	exe := tool(ctx, []string{"nixpkgs#" + pkg}, pkg, "-dc", src)
	exe.Stdout = out
	var stderr bytes.Buffer
	exe.Stderr = &stderr
	if err := exe.Run(); err != nil {
		return fmt.Errorf("decompress %s: %w: %s", src, err, &stderr)
	}
	return nil
}

func writeInitrd(ctx context.Context, dst, root, original string, appendArchive bool) (err error) {
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	if appendArchive {
		in, err := os.Open(original)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		in.Close()
		if err != nil {
			return err
		}
	}
	var names bytes.Buffer
	if err := filepath.WalkDir(root, func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(root, path)
		if err == nil {
			names.WriteString(name)
			names.WriteByte(0)
		}
		return err
	}); err != nil {
		return err
	}
	z := gzip.NewWriter(out)
	exe := tool(ctx, []string{"nixpkgs#cpio"}, "cpio", "--null", "-o", "--format=newc", "--owner=0:0", "--quiet")
	exe.Dir, exe.Stdin, exe.Stdout = root, &names, z
	var stderr bytes.Buffer
	exe.Stderr = &stderr
	err = exe.Run()
	if err != nil {
		return fmt.Errorf("build initrd: %w: %s", err, &stderr)
	}
	return z.Close()
}

func prepareSeed(ctx context.Context, o options) (artifacts, error) {
	unit := "NetworkManager.service"
	if o.stack == "networkd" {
		unit = "systemd-networkd.service"
	}
	userData := strings.NewReplacer("@STACK@", o.stack, "@NETWORK_UNIT@", unit).Replace(fedoraUserData)
	return buildSeed(ctx, o, userData, "getlink-fedora", "repro-fedora")
}

// prepareUbuntu boots an unmodified Ubuntu cloud image under a custom kernel
// with no initrd: the root is virtio-blk partition 1, and cloud-init's default
// netplan renders systemd-networkd.
func prepareUbuntu(ctx context.Context, o options) (artifacts, error) {
	if err := regularFile(o.image); err != nil {
		return artifacts{}, err
	}
	if err := regularFile(o.kernelImage); err != nil {
		return artifacts{}, err
	}
	userData := "#cloud-config\n{}\n"
	if o.userData != "" {
		data, err := os.ReadFile(o.userData)
		if err != nil {
			return artifacts{}, err
		}
		userData = string(data)
	}
	a, err := buildSeedVFAT(ctx, o, userData, "getlink-ubuntu", "repro-ubuntu")
	a.kernel = o.kernelImage
	return a, err
}

func buildSeed(ctx context.Context, o options, userData, instance, host string) (artifacts, error) {
	dir, err := cacheDir(o, nil, []byte(userData+instance))
	if err != nil {
		return artifacts{}, err
	}
	a := artifacts{seed: filepath.Join(dir, "seed.iso")}
	err = buildCached(dir, a.seed, func(stage string) error {
		if err := os.WriteFile(filepath.Join(stage, "meta-data"), []byte("instance-id: "+instance+"\nlocal-hostname: "+host+"\n"), 0644); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(stage, "user-data"), []byte(userData), 0644); err != nil {
			return err
		}
		out := filepath.Join(stage, "seed.iso")
		exe := tool(ctx, []string{"nixpkgs#xorriso"}, "xorriso", "-as", "mkisofs", "-volid", "cidata", "-joliet", "-rock", "-output", out, "user-data", "meta-data")
		exe.Dir = stage
		if log, err := exe.CombinedOutput(); err != nil {
			return fmt.Errorf("build NoCloud ISO: %w: %s", err, log)
		}
		return os.Rename(out, a.seed)
	})
	return a, err
}

// prepareMiniKernel builds a mini initrd for a custom kernel whose virtio-net is
// built in; only the dummy device module comes from the kernel's module overlay.
func prepareMiniKernel(ctx context.Context, o options) (artifacts, error) {
	inputs := []string{o.kernelImage}
	if o.initrdOverlay != "" {
		inputs = append(inputs, o.initrdOverlay)
	}
	for _, p := range []string{o.nlrace, o.nlraceC} {
		if p != "" {
			inputs = append(inputs, p)
		}
	}
	cache, err := cacheDir(o, inputs, miniInit)
	if err != nil {
		return artifacts{}, err
	}
	a := artifacts{kernel: o.kernelImage, initrd: filepath.Join(cache, "initrd")}
	return a, buildCached(cache, a.initrd, func(stage string) error {
		root := filepath.Join(stage, "mini")
		if err := stageBusybox(ctx, root); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(root, "modules/load"), nil, 0o644); err != nil {
			return err
		}
		if o.initrdOverlay != "" {
			if err := stageDummy(ctx, root, stage, o.initrdOverlay); err != nil {
				return err
			}
		}
		for dst, src := range map[string]string{"bin/nlrace": o.nlrace, "bin/nlrace-c": o.nlraceC} {
			if src == "" {
				continue
			}
			if err := copyFile(filepath.Join(root, dst), src); err != nil {
				return err
			}
			if err := os.Chmod(filepath.Join(root, dst), 0o755); err != nil {
				return err
			}
		}
		if err := os.WriteFile(filepath.Join(root, "init"), miniInit, 0o755); err != nil {
			return err
		}
		tmp := filepath.Join(stage, "initrd")
		if err := writeInitrd(ctx, tmp, root, "", false); err != nil {
			return err
		}
		return os.Rename(tmp, a.initrd)
	})
}

// stageDummy takes the dummy network device module out of a kernel's module
// overlay, an uncompressed newc archive, and stages it for on-demand loading.
func stageDummy(ctx context.Context, root, stage, overlay string) error {
	extract := filepath.Join(stage, "overlay")
	if err := os.MkdirAll(extract, 0o755); err != nil {
		return err
	}
	in, err := os.Open(overlay)
	if err != nil {
		return err
	}
	defer in.Close()
	cmd := tool(ctx, []string{"nixpkgs#cpio"}, "cpio", "-idm", "--quiet", "*/drivers/net/dummy.ko")
	cmd.Dir, cmd.Stdin = extract, in
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("extract dummy.ko: %w: %s", err, out)
	}
	var dummy string
	if err := filepath.WalkDir(extract, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Name() == "dummy.ko" {
			dummy = p
		}
		return err
	}); err != nil {
		return err
	}
	if dummy == "" {
		return errors.New("dummy.ko is not in the module overlay")
	}
	return copyFile(filepath.Join(root, "modules/dummy.ko"), dummy)
}

// buildSeedVFAT builds the NoCloud seed as a small FAT image labelled cidata.
// Direct-boot kernels often carry vfat built in but isofs only as a module,
// and the guest has no modules for them, so an ISO seed would not mount.
func buildSeedVFAT(ctx context.Context, o options, userData, instance, host string) (artifacts, error) {
	dir, err := cacheDir(o, nil, []byte("vfat\n"+userData+instance))
	if err != nil {
		return artifacts{}, err
	}
	a := artifacts{seed: filepath.Join(dir, "seed.img")}
	err = buildCached(dir, a.seed, func(stage string) error {
		if err := os.WriteFile(filepath.Join(stage, "meta-data"), []byte("instance-id: "+instance+"\nlocal-hostname: "+host+"\n"), 0644); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(stage, "user-data"), []byte(userData), 0644); err != nil {
			return err
		}
		img := filepath.Join(stage, "seed.img")
		script := "truncate -s 8M seed.img && mkfs.vfat -n CIDATA seed.img >/dev/null && mcopy -i seed.img user-data meta-data ::"
		exe := tool(ctx, []string{"nixpkgs#dosfstools", "nixpkgs#mtools"}, "sh", "-c", script)
		exe.Dir = stage
		if log, err := exe.CombinedOutput(); err != nil {
			return fmt.Errorf("build NoCloud FAT image: %w: %s", err, log)
		}
		return os.Rename(img, a.seed)
	})
	return a, err
}
