#!/bin/sh
# SPDX-License-Identifier: GPL-2.0
# Rebuild one kernel variant from kernel.org sources.
#
#   build.sh VARIANT [WORKDIR]       (default WORKDIR: ./work)
#
# VARIANT:
#   base       Linux 7.3.4 (Fedora-derived trimmed config, configs/base.config)
#   amp        base + patches/amp.patch (msleep(50) after rtnl_unlock in rtnl_getlink; widens the race)
#   fix        base + patches/fix.patch (hold RTNL until rtnl_unicast() has queued the reply)
#   fixamp     base + patches/fixamp.patch (fix.patch plus the amp.patch delay, after the reply is queued)
#   v6.18.65, v7.3.6, v7.4-rc4
#              kernel.org release or mainline tag, kvm_guest defconfig plus the options below
#   v7.3.6-amp, v7.3.6-fixamp
#              v7.3.6 with configs/trimmed.config (the Fedora guest config) plus BTF, as the guestcfg variants;
#              -amp adds patches/amp.patch, -fixamp adds the two patches/upstream/series/v7.3 patches and
#              patches/fixamp-series-v7.3.patch (the same msleep(50), after the reply is unicast)
#   v7.4-rc4-fix, v7.4-rc4-fix-debug
#              v7.4-rc4 plus the two upstream series patches, with debug options in the latter
#   v7.4-rc4-guestcfg, v7.4-rc4-fix-guestcfg
#              v7.4-rc4 (plus the series patches in -fix-) with configs/trimmed.config (Fedora guest
#              config: btrfs, virtio-blk, VETH, CGROUP_BPF, BPF_SYSCALL), BTF, modules and a module overlay
#   mainline-good, mainline-bad
#              commits 00888feb6014 (v7.1-rc4-1030, last good) and e896e5c0734b
#              (v7.1-rc4-1031, RTM_GETLINK made DOIT_UNLOCKED), from the net-next history
#   mainline-good-uffd, mainline-bad-uffd, v7.4-rc4-uffd, v7.4-rc4-fix-uffd
#              the matching variant above plus USERFAULTFD (the selftest)
#   series-base, series-merge
#              commits 2bcf59eefb9f (v7.1-rc4-1028, before the RTNL-avoidance series) and
#              aa064a614efc (v7.1-rc4-1034, the series merge)
#
# Output: WORKDIR/out/VARIANT/{bzImage,.config[,vmlinux,System.map,modules.tar,modules-overlay.cpio]}.
# Requires: gcc, make, flex, bison, bc, perl, openssl and libelf headers, curl, tar, patch, and
# pahole 1.22 or later and cpio for the BTF and guestcfg variants.
# For the commit variants (mainline-*, series-*), git must be able to fetch the Linux tree (set LINUX_GIT).
set -eu
here=$(cd "$(dirname "$0")" && pwd)
variant=${1:?usage: build.sh VARIANT [WORKDIR]}
work=$(mkdir -p "${2:-./work}" && cd "${2:-./work}" && pwd)
jobs=${JOBS:-$(nproc)}
LINUX_GIT=${LINUX_GIT:-https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git}
export KBUILD_BUILD_USER=build KBUILD_BUILD_HOST=build KBUILD_BUILD_TIMESTAMP='Thu Nov 26 00:00:00 UTC 2026'

fetch_tarball() { # tag -> source dir
	dir=$work/src-$1
	if [ ! -d "$dir" ]; then
		mkdir -p "$dir"
		case $1 in
		v7.4-rc*) url=https://git.kernel.org/torvalds/t/linux-${1#v}.tar.gz ;;
		*) major=${1#v}; major=${major%%.*}; url=https://cdn.kernel.org/pub/linux/kernel/v$major.x/linux-${1#v}.tar.xz ;;
		esac
		curl -fL "$url" | tar -x -C "$dir" --strip-components=1
	fi
	echo "$dir"
}

fetch_commit() { # sha -> source dir
	dir=$work/src-$1
	if [ ! -d "$dir" ]; then
		mkdir -p "$dir"
		git -C "$dir" init -q
		git -C "$dir" fetch -q --depth 1 "$LINUX_GIT" "$1"
		git -C "$dir" checkout -q FETCH_HEAD
	fi
	echo "$dir"
}

fetch_series() ( # name tag patch... -> patched kernel.org source dir
	dir=$work/src-$1 tag=$2
	shift 2
	if [ ! -d "$dir" ]; then
		src=$(fetch_tarball "$tag")
		staging=$(mktemp -d "$dir.XXXXXXXX")
		cp -a "$src/." "$staging/"
		for p in "$@"; do
			patch -d "$staging" -p1 <"$p" >&2
		done
		# Publish the source only after every patch applies; a failed attempt leaves its staging dir for inspection.
		mv -T "$staging" "$dir"
	fi
	echo "$dir"
)

mainline() { # srcdir name describe [extra scripts/config options]
	src=$1 name=$2 describe=$3
	shift 3
	b=$work/b-$name
	mkdir -p "$b"
	make -C "$src" O="$b" defconfig kvm_guest.config
	"$src/scripts/config" --file "$b/.config" \
		-e DUMMY -e VIRTIO_NET -e VIRTIO_PCI -e VIRTIO_CONSOLE -e DEVTMPFS -e DEVTMPFS_MOUNT \
		-e BLK_DEV_INITRD -e USER_NS -e NET_NS -e UTS_NS -e PID_NS -e PROC_FS -e SERIAL_8250 \
		-e SERIAL_8250_CONSOLE -e TMPFS -e UNIX -e IPV6 -d LOCALVERSION_AUTO -d DEBUG_INFO_BTF \
		-e DEBUG_INFO_NONE -d MODULES "$@"
	make -C "$src" O="$b" olddefconfig
	make -C "$src" O="$b" -j"$jobs" bzImage
	o=$work/out/$name
	mkdir -p "$o"
	cp "$b/arch/x86/boot/bzImage" "$b/.config" "$o/"
	echo "$describe" >"$o/git-describe.txt"
}

patched() { # name config patch|""
	src=$(fetch_tarball v7.3.4)
	dir=$work/src-$1
	if [ ! -d "$dir" ]; then
		cp -a "$src" "$dir"
		[ -z "$3" ] || patch -d "$dir" -p1 <"$here/patches/$3"
	fi
	modules_build "$1" "$dir" "$2"
}

# The Fedora guest config, with BTF; the guest loads its modules from an initrd overlay.
guestcfg() { # name srcdir
	modules_build "$1" "$2" trimmed.config --set-str LOCALVERSION "-gl$1" -d LOCALVERSION_AUTO \
		-d DEBUG_INFO_REDUCED -e DEBUG_INFO_BTF -e DEBUG_INFO_DWARF5
	(cd "$work/b-$1/modroot" && mkdir -p usr/lib && cp -a lib/modules usr/lib/ &&
		find usr -print | cpio -o -H newc --quiet >"$work/out/$1/modules-overlay.cpio")
}

series74() { # name -> v7.4-rc4 source dir with the two upstream series patches
	fetch_series "$1" v7.4-rc4 "$here"/patches/upstream/series/000[12]-*.patch
}

modules_build() { # name srcdir config [scripts/config options]
	dir=$2
	b=$work/b-$1
	mkdir -p "$b"
	cp "$here/configs/$3" "$b/.config"
	if [ $# -gt 3 ]; then
		shift 3
		"$dir/scripts/config" --file "$b/.config" "$@"
	fi
	make -C "$dir" O="$b" olddefconfig
	make -C "$dir" O="$b" -j"$jobs" bzImage modules
	make -C "$dir" O="$b" INSTALL_MOD_PATH="$b/modroot" INSTALL_MOD_STRIP=1 modules_install
	o=$work/out/$1
	mkdir -p "$o"
	cp "$b/arch/x86/boot/bzImage" "$b/vmlinux" "$b/System.map" "$b/.config" "$o/"
	ver=$(cat "$b/include/config/kernel.release")
	(cd "$b/modroot" && rm -f "lib/modules/$ver/build" "lib/modules/$ver/source" &&
		tar -cf "$o/modules.tar" "lib/modules/$ver")
}

case $variant in
base) fetch_tarball v7.3.4 >/dev/null && patched base base.config "" ;;
amp) patched amp amp.config amp.patch ;;
fix) patched fix fix.config fix.patch ;;
fixamp) patched fixamp fixamp.config fixamp.patch ;;
v6.18.65 | v7.3.6 | v7.4-rc4) mainline "$(fetch_tarball "$variant")" "$variant" "$variant" ;;
v7.4-rc4-fix)
	src=$(series74 "$variant")
	mainline "$src" "$variant" v7.4-rc4+fix ;;
v7.4-rc4-fix-debug)
	src=$(series74 "$variant")
	mainline "$src" "$variant" v7.4-rc4+fix \
		-e DEBUG_KERNEL -e PROVE_LOCKING -e DEBUG_LOCKDEP -e LOCKDEP -e DEBUG_ATOMIC_SLEEP \
		-e KASAN -e KASAN_GENERIC -e KASAN_INLINE -e DEBUG_NET -e PROVE_RCU ;;
v7.3.6-amp | v7.3.6-fixamp)
	case $variant in
	*-fixamp) src=$(fetch_series "$variant" v7.3.6 "$here"/patches/upstream/series/v7.3/000[12]-*.patch "$here/patches/fixamp-series-v7.3.patch") ;;
	*) src=$(fetch_series "$variant" v7.3.6 "$here/patches/amp.patch") ;;
	esac
	# The Fedora guest config (as the 7.3.4 amp boots used), with BTF for fingerprinting hits.
	guestcfg "$variant" "$src" ;;
v7.4-rc4-guestcfg) guestcfg "$variant" "$(fetch_tarball v7.4-rc4)" ;;
v7.4-rc4-fix-guestcfg) guestcfg "$variant" "$(series74 "$variant")" ;;
mainline-good) mainline "$(fetch_commit 00888feb601497a58ed363aae13be01b55d8a028)" mainline-good v7.1-rc4-1030-g00888feb6014 ;;
mainline-bad) mainline "$(fetch_commit e896e5c0734b559b5b58f356ebf100ccf5fcd16e)" mainline-bad v7.1-rc4-1031-ge896e5c0734b ;;
mainline-good-uffd) mainline "$(fetch_commit 00888feb601497a58ed363aae13be01b55d8a028)" "$variant" v7.1-rc4-1030-g00888feb6014+uffd -e USERFAULTFD ;;
mainline-bad-uffd) mainline "$(fetch_commit e896e5c0734b559b5b58f356ebf100ccf5fcd16e)" "$variant" v7.1-rc4-1031-ge896e5c0734b+uffd -e USERFAULTFD ;;
v7.4-rc4-uffd) mainline "$(fetch_tarball v7.4-rc4)" "$variant" v7.4-rc4+uffd -e USERFAULTFD ;;
v7.4-rc4-fix-uffd) mainline "$(series74 "$variant")" "$variant" v7.4-rc4+fix+uffd -e USERFAULTFD ;;
series-base) mainline "$(fetch_commit 2bcf59eefb9f00a2b1d426b639ee49c305a80695)" series-base v7.1-rc4-1028-g2bcf59eefb9f ;;
series-merge) mainline "$(fetch_commit aa064a614efcfa4c300609d1f01134e99a12ad10)" series-merge v7.1-rc4-1034-gaa064a614efc ;;
*) echo "unknown variant $variant" >&2; exit 2 ;;
esac
echo "built $variant in $work/out/$variant"
