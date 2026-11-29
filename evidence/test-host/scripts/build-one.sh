#!/usr/bin/env bash
# Build exactly one named test kernel into ~/records/kbuild/out/<name>/.
# Idempotent: exits 0 at once when out/<name>/bzImage exists. Takes no lock.
# Names: mainline-bad mainline-good series-base series-merge series-p1 series-p4
#        series-p5 followup v7.3.6 v7.4-rc4 v6.18.65 736base 736amp 736fixamp 736fix
set -euo pipefail
K=$HOME/records/kbuild
name=${1:?usage: build-one.sh <name>}
out=$K/out/$name
if [ -s "$out/bzImage" ]; then echo "$name: already built"; exit 0; fi

# One build at a time per host: the lock is held for the whole build and inherited across the re-exec below.
exec 9>"$K/tree.lock"
flock -x 9
if [ -s "$out/bzImage" ]; then echo "$name: already built"; exit 0; fi

# Re-exec inside the toolchain shell.
if [ -z "${KB_IN_NIX:-}" ]; then
  libs=""; inc=""
  for p in $(nix path-info --option builders '' nixpkgs#elfutils^out,dev nixpkgs#openssl^out,dev nixpkgs#zlib^out,dev 2>/dev/null); do
    [ -d $p/include ] && inc="$inc:$p/include"
    [ -d $p/lib ] && libs="$libs:$p/lib"
  done
  py=$(nix build nixpkgs#python3 --no-link --print-out-paths --option builders '' 2>/dev/null | head -1)
  exec env KB_IN_NIX=1 CPATH="${inc#:}" LIBRARY_PATH="${libs#:}" LD_LIBRARY_PATH="${libs#:}" PATH="$py/bin:$PATH" \
    nix shell nixpkgs#gcc nixpkgs#gnumake nixpkgs#flex nixpkgs#bison nixpkgs#bc nixpkgs#perl nixpkgs#ccache \
      nixpkgs#zstd nixpkgs#cpio nixpkgs#pahole nixpkgs#kmod nixpkgs#ncurses nixpkgs#pkg-config nixpkgs#gawk \
      nixpkgs#rsync nixpkgs#openssl nixpkgs#elfutils nixpkgs#curl nixpkgs#gnutar nixpkgs#xz nixpkgs#gzip nixpkgs#patch \
      --option builders '' -c bash "$0" "$@"
fi

export CCACHE_DIR=$K/ccache CCACHE_BASEDIR=$K CCACHE_NOHASHDIR=1 CCACHE_MAXSIZE=15G
export KBUILD_BUILD_USER=os KBUILD_BUILD_HOST=kbuild KBUILD_BUILD_TIMESTAMP='Thu Nov 26 00:00:00 UTC 2026'
D=$K/dl; mkdir -p $D $K/s $K/b $out

kernel_org() { echo "https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git/snapshot/linux-$1.tar.gz"; }
cdn() { echo "https://cdn.kernel.org/pub/linux/kernel/$1.x/linux-$2.tar.xz"; }

kind=small; patches=""; describe=""; subject=""
case $name in
  mainline-bad)  sha=e896e5c0734b; describe=v7.1-rc4-1031-ge896e5c0734b; subject='rtnetlink: do not acquire RTNL in rtnl_getlink() with RTEXT_FILTER_NAME_ONLY' ;;
  mainline-good) sha=00888feb6014; describe=v7.1-rc4-1030-g00888feb6014; subject='net: defer netdev_name_node_alt_flush() call to netdev_run_todo()' ;;
  series-base)   sha=2bcf59eefb9f; describe=v7.1-rc4-1028-g2bcf59eefb9f; subject='net: thunderx: fix PTP device ref leak in nicvf_probe()' ;;
  series-merge)  sha=aa064a614efc; describe=v7.1-rc4-1034-gaa064a614efc; subject="Merge branch 'rtnetlink-rtnl-avoidance-in-rtnl_getlink-and-rtnl_dump_ifinfo'" ;;
  series-p1)     sha=73a7c8fb2302; describe=v7.1-rc4-1029-g73a7c8fb2302; subject='rtnetlink: use nla_nest_end_safe() in rtnl_fill_prop_list()' ;;
  series-p4)     sha=6768c7c3d70f; describe=v7.1-rc4-1032-g6768c7c3d70f; subject='rtnetlink: do not assume RTNL is held in link_master_filtered()' ;;
  series-p5)     sha=d628604f7ea7; describe=v7.1-rc4-1033-gd628604f7ea7; subject='rtnetlink: add RTEXT_FILTER_NAME_ONLY support to rtnl_dump_ifinfo()' ;;
  followup)      sha=f3c496105472; describe=v7.1-rc6-1178-gf3c496105472; subject='rtnetlink: use dev_isalive() in rtnl_getlink()' ;;
  v7.3.6)        url=$(cdn v7 7.3.6); describe=v7.3.6; subject='stable release' ;;
  v7.4-rc4)      sha=v7.4-rc4; describe=v7.4-rc4; subject='mainline tag' ;;
  mainline-good-uffd) sha=00888feb6014; describe=v7.1-rc4-1030-g00888feb6014+uffd; subject='mainline-good plus USERFAULTFD' ;;
  mainline-bad-uffd)  sha=e896e5c0734b; describe=v7.1-rc4-1031-ge896e5c0734b+uffd; subject='mainline-bad plus USERFAULTFD' ;;
  v7.4-rc4-uffd)      sha=v7.4-rc4; describe=v7.4-rc4+uffd; subject='v7.4-rc4 plus USERFAULTFD' ;;
  v7.4-rc4-fix-uffd)  sha=v7.4-rc4; describe=v7.4-rc4+fix+uffd; subject='v7.4-rc4 plus the series patches and USERFAULTFD'
    patchfiles=$(ls $K/patches/series/*.patch | sort) ;;
  v7.4-rc4-guestcfg|v7.4-rc4-fix-guestcfg)
    # Fedora-config recipe (trimmed.config: btrfs, virtio-blk, VETH, CGROUP_BPF, BPF_SYSCALL), same for both.
    kind=sysd; sha=v7.4-rc4; describe=v7.4-rc4+guestcfg; subject='v7.4-rc4 with the Fedora guest config'
    case $name in *-fix-*) patchfiles=$(ls $K/patches/series/*.patch | sort) ;; esac ;;
  v7.4-rc4-fix|v7.4-rc4-fix-debug)
    sha=v7.4-rc4; describe=v7.4-rc4+fix; subject='v7.4-rc4 plus the two series patches'
    patchfiles=$(ls $K/patches/series/*.patch | sort) ;;
  v6.18.65)      url=$(cdn v6 6.18.65); describe=v6.18.65; subject='stable release' ;;
  v6.18.65-veth) url=$(cdn v6 6.18.65); describe=v6.18.65+veth; subject='stable release plus VETH, CGROUP_BPF, BPF_SYSCALL' ;;
  v7.3.6-veth)   url=$(cdn v7 7.3.6); describe=v7.3.6+veth; subject='stable release plus VETH, CGROUP_BPF, BPF_SYSCALL' ;;
  736base|736amp|736fixamp|736fix)
    kind=sysd; url=$(cdn v7 7.3.6); describe=v7.3.6; subject='stable release plus patch'
    case $name in 736base) patches="" ;; 736amp) patches=""; patchfiles=$K/patches/736/amp.patch ;; 736fixamp) patches=fixamp ;; 736fix) patches=fix ;; esac ;;
  736sfixamp)
    # v7.3.6 plus the two series patches and the 50 ms sleep after the unlock, in that order (bundle commit 2c5d143).
    kind=sysd; url=$(cdn v7 7.3.6); describe=v7.3.6+series+sleep; subject='stable release plus the series patches and the amp sleep'
    patches=""; patchfiles="$(ls $K/patches/736/0001-*.patch $K/patches/736/0002-*.patch) $K/patches/736/fixamp-series-v7.3.patch" ;;
  *) echo "unknown kernel name: $name" >&2; exit 2 ;;
esac
[ -n "${sha:-}" ] && url=$(kernel_org "$sha")
tarball=$D/$(basename "$url")
[ -n "${sha:-}" ] && tarball=$D/linux-$sha.tar.gz
if [ ! -s "$tarball" ]; then
  curl -fsSL -o "$tarball.part" "$url"
  mv "$tarball.part" "$tarball"
fi

S=$K/s/$name
if [ ! -f "$S/Makefile" ]; then
  mkdir -p "$S"; tar -xf "$tarball" -C "$S" --strip-components=1
  for p in $patches; do patch -d "$S" -p1 < $K/patches/$p.patch; done
  for f in ${patchfiles:-}; do patch -d "$S" -p1 < $f; done
fi
B=$K/b/$name; mkdir -p "$B"
c="$S/scripts/config --file $B/.config"

if [ "$kind" = small ]; then
  make -C "$S" O="$B" defconfig kvm_guest.config
  $c -e DUMMY -e VIRTIO_NET -e VIRTIO_PCI -e VIRTIO_CONSOLE -e DEVTMPFS -e DEVTMPFS_MOUNT -e BLK_DEV_INITRD \
     -e USER_NS -e NET_NS -e UTS_NS -e PID_NS -e PROC_FS -e SERIAL_8250 -e SERIAL_8250_CONSOLE -e TMPFS -e UNIX -e IPV6 \
     -d LOCALVERSION_AUTO -d DEBUG_INFO_BTF -e DEBUG_INFO_NONE -d MODULES
  case $name in *-uffd) $c -e USERFAULTFD ;; esac
  case $name in *-veth) $c -e VETH -e BPF_SYSCALL -e CGROUP_BPF ;; esac
  case $name in *-debug) $c -e DEBUG_KERNEL -e PROVE_LOCKING -e DEBUG_LOCKDEP -e LOCKDEP -e DEBUG_ATOMIC_SLEEP -e KASAN -e KASAN_GENERIC -e KASAN_INLINE -e DEBUG_NET -e PROVE_RCU ;; esac
else
  cp $K/trimmed.config "$B/.config"
  $c --set-str LOCALVERSION "-gl$name" -d LOCALVERSION_AUTO -d DEBUG_INFO_REDUCED -e DEBUG_INFO_BTF -e DEBUG_INFO_DWARF5
fi
make -C "$S" O="$B" olddefconfig 2>&1 | tee "$out/olddefconfig.log" | grep -iE 'new|choice|\(NEW\)' || true

start=$(date +%s)
if [ "$kind" = sysd ]; then
  make -C "$S" O="$B" -j"$(nproc)" CC="ccache gcc" bzImage modules
  make -C "$S" O="$B" INSTALL_MOD_PATH="$B/modroot" INSTALL_MOD_STRIP=1 modules_install
  ver=$(cat "$B/include/config/kernel.release")
  (cd "$B/modroot" && rm -f lib/modules/$ver/build lib/modules/$ver/source && tar -cf "$out/modules.tar" lib/modules/$ver
   mkdir -p usr/lib && cp -a lib/modules usr/lib/ && find usr -print | cpio -o -H newc --quiet > "$out/modules-overlay.cpio")
  cp "$B/vmlinux" "$B/System.map" "$out/"
  for p in $patches; do cp $K/patches/$p.patch "$out/"; done
else
  make -C "$S" O="$B" -j"$(nproc)" CC="ccache gcc" bzImage
fi
cp "$B/.config" "$out/.config"
printf '%s %s\n%s\n' "$describe" "${sha:-}" "$subject" > "$out/git-describe.txt"
echo "$name secs=$(( $(date +%s)-start ))" >> "$out/build-time.txt"
# bzImage last: its presence marks a completed build.
cp "$B/arch/x86/boot/bzImage" "$out/bzImage"
echo "$name: built"
