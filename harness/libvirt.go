// SPDX-License-Identifier: GPL-2.0
package main

import (
	"context"
	"crypto/rand"
	"encoding/xml"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/template"
	"time"
)

func virsh(ctx context.Context, args ...string) (string, error) {
	return command(ctx, "virsh", append([]string{"-c", uri}, args...)...)
}

type domainIdentity struct {
	Name string `json:"name" xml:"name"`
	UUID string `json:"uuid" xml:"uuid"`
}

type nicDriver struct {
	XMLName xml.Name `xml:"driver"`
	Name    string   `xml:"name,attr,omitempty"`
	Queues  int      `xml:"queues,attr,omitempty"`
	RX      int      `xml:"rx_queue_size,attr,omitempty"`
	TX      int      `xml:"tx_queue_size,attr,omitempty"`
}

type domainSpec struct {
	domainIdentity
	Network, MAC, Kernel, Initrd, Cmdline, Serial, Control, Overlay, Seed, RootDisk string
	NIC, Emulator, Firmware, NVRAM, Vars                                            string
	Memory, CPUs                                                                    int
}

var domainTemplate = template.Must(template.New("domain").Parse(`<domain type='kvm'>
  <name>{{.Name | html}}</name>
  <uuid>{{.UUID | html}}</uuid>
  <memory unit='MiB'>{{.Memory}}</memory>
  <vcpu>{{.CPUs}}</vcpu>
  <os>
    <type arch='x86_64' machine='q35'>hvm</type>
    {{if .Kernel}}<kernel>{{.Kernel | html}}</kernel>
    {{if .Initrd}}<initrd>{{.Initrd | html}}</initrd>
    {{end}}    <cmdline>{{.Cmdline | html}}</cmdline>{{else}}<loader readonly='yes' type='pflash'>{{.Firmware | html}}</loader>
    {{if .NVRAM}}<nvram template='{{.Vars | html}}'>{{.NVRAM | html}}</nvram>{{end}}
    <boot dev='hd'/>{{end}}
  </os>
  <features><acpi/><apic/></features>
  <cpu mode='custom' match='exact'><model fallback='forbid'>qemu64</model></cpu>
  <clock offset='utc'/>
  <on_poweroff>destroy</on_poweroff>
  <on_reboot>restart</on_reboot>
  <on_crash>preserve</on_crash>
  <devices>
    <emulator>{{.Emulator | html}}</emulator>
    {{if .RootDisk}}<disk type='file' device='disk'>
      <driver name='qemu' type='raw'/>
      <source file='{{.RootDisk | html}}'/>
      <target dev='vda' bus='virtio'/>
      <readonly/>
    </disk>
    <disk type='file' device='disk'>
      <driver name='qemu' type='qcow2'/>
      <source file='{{.Overlay | html}}'/>
      <target dev='vdb' bus='virtio'/>
    </disk>{{else if .Overlay}}<disk type='file' device='disk'>
      <driver name='qemu' type='qcow2'/>
      <source file='{{.Overlay | html}}'/>
      <target dev='vda' bus='virtio'/>
    </disk>
    {{if .Kernel}}<disk type='file' device='disk'>
      <driver name='qemu' type='raw'/>
      <source file='{{.Seed | html}}'/>
      <target dev='vdb' bus='virtio'/>
      <readonly/>
    </disk>{{else}}<disk type='file' device='cdrom'>
      <driver name='qemu' type='raw'/>
      <source file='{{.Seed | html}}'/>
      <target dev='sda' bus='sata'/>
      <readonly/>
    </disk>{{end}}{{end}}
    {{.NIC}}
    <serial type='pty'>
      <log file='{{.Serial | html}}' append='on'/>
      <target port='0'/>
    </serial>
    <console type='pty'><target type='serial' port='0'/></console>
    {{if .Control}}<serial type='pty'>
      <target port='1'/>
    </serial>{{end}}
    <memballoon model='none'/>
  </devices>
</domain>
`))

func domainXML(o options, d domainSpec) (string, string, error) {
	d.Emulator, d.Firmware, d.Memory, d.CPUs = emulator, ovmf, o.mem, max(2, o.vcpus, o.queues)
	if d.Overlay != "" && d.Kernel == "" {
		d.Vars = filepath.Join(filepath.Dir(ovmf), "edk2-i386-vars.fd")
		d.NVRAM = filepath.Join(filepath.Dir(d.Overlay), "nvram.fd")
	}
	driver := nicDriver{Queues: o.queues, RX: o.rx, TX: o.tx}
	switch o.vhost {
	case "on":
		driver.Name = "vhost"
	case "off":
		driver.Name = "qemu"
	}
	driverXML := ""
	if driver != (nicDriver{}) {
		b, err := xml.Marshal(driver)
		if err != nil {
			return "", "", err
		}
		driverXML = string(b)
	}
	d.NIC = fmt.Sprintf(`<interface type='network'>
      <mac address='%s'/>
      <source network='%s'/>
      <model type='%s'/>
      %s
    </interface>`, d.MAC, d.Network, o.nic, driverXML)
	if d.Kernel != "" {
		d.Cmdline = "console=ttyS0,115200n8 systemd.getty_auto=no systemd.log_target=console loglevel=6"
		if o.profile == "mini" {
			d.Cmdline = fmt.Sprintf("console=ttyS0,115200n8 loglevel=7 printk.time=1 sysrq_always_enabled=1 repro.lease=%d repro.queues=%d",
				max(2, int((o.leaseTimeout+time.Second-1)/time.Second)), o.queues)
			if o.cycles > 0 {
				d.Cmdline += fmt.Sprintf(" repro.cycles=%d", o.cycles)
				if o.rename {
					d.Cmdline += " repro.rename=1"
				}
			}
			if o.hold {
				d.Cmdline += " repro.hold=1"
			}
		}
		if o.profile == "sysd" {
			d.Cmdline = "console=ttyS0,115200n8 root=/dev/vda rootfstype=squashfs ro ip=:::::enp1s0:dhcp systemd.wants=systemd-network-generator.service systemd.wants=systemd-networkd.service systemd.log_level=info systemd.log_target=console systemd.show_status=0 loglevel=6"
		}
		if o.profile == "sysd" && o.debugShell {
			d.Cmdline += " systemd.debug_shell=/dev/ttyS1"
		}
		if o.profile == "sysd" && o.trace {
			d.Cmdline += " " + traceCmdline
		}
		if o.profile == "sysd" && o.networkdDebug {
			d.Cmdline += " systemd.setenv=SYSTEMD_LOG_LEVEL=debug systemd.journald.max_level_console=debug"
		}
		if o.profile == "ubuntu" {
			d.Cmdline = "console=ttyS0,115200n8 root=/dev/vda1 rootfstype=ext4 rw loglevel=6 systemd.journald.forward_to_console=1 systemd.journald.max_level_console=info"
			if o.guestCmdline != "" {
				d.Cmdline = o.guestCmdline
			}
		}
		if o.profile == "sysd" && o.noIfnames {
			d.Cmdline = strings.Replace(d.Cmdline, "ip=:::::enp1s0:dhcp", "ip=:::::eth0:dhcp net.ifnames=0", 1)
		}
		if o.cmdline != "" {
			d.Cmdline += " " + o.cmdline
		}
	}
	var out strings.Builder
	if err := domainTemplate.Execute(&out, d); err != nil {
		return "", "", err
	}
	return out.String(), d.NIC, nil
}

type networkSpec struct {
	Name   string       `json:"name"`
	UUID   string       `json:"uuid"`
	Bridge string       `json:"bridge"`
	Subnet netip.Prefix `json:"subnet"`
}

type observedNetwork struct {
	Bridge struct {
		Name string `xml:"name,attr"`
	} `xml:"bridge"`
	IPs []struct {
		Address string `xml:"address,attr"`
		Netmask string `xml:"netmask,attr"`
		Prefix  int    `xml:"prefix,attr"`
	} `xml:"ip"`
}

func chooseNetwork(ctx context.Context, id string) (networkSpec, error) {
	var n networkSpec
	n.Name, n.UUID = prefix+id, newUUID()
	names, err := virsh(ctx, "net-list", "--all", "--name")
	if err != nil {
		return n, err
	}
	bridgeNames := map[string]bool{}
	var subnets []netip.Prefix
	for _, name := range strings.Fields(names) {
		data, err := virsh(ctx, "net-dumpxml", name)
		if err != nil {
			return n, err
		}
		var existing observedNetwork
		if err := xml.Unmarshal([]byte(data), &existing); err != nil {
			return n, err
		}
		bridgeNames[existing.Bridge.Name] = true
		for _, ip := range existing.IPs {
			addr, err := netip.ParseAddr(ip.Address)
			if err != nil || !addr.Is4() {
				continue
			}
			bits := ip.Prefix
			if mask := net.ParseIP(ip.Netmask).To4(); mask != nil {
				bits, _ = net.IPMask(mask).Size()
			}
			if bits > 0 {
				subnets = append(subnets, netip.PrefixFrom(addr, bits).Masked())
			}
		}
	}
	routes, err := command(ctx, "ip", "-4", "-o", "route", "show", "table", "all")
	if err != nil {
		return n, err
	}
	for line := range strings.Lines(routes) {
		for _, word := range strings.Fields(line) {
			if word == "default" {
				break
			}
			if p, err := netip.ParsePrefix(word); err == nil {
				subnets = append(subnets, p.Masked())
				break
			}
			if a, err := netip.ParseAddr(word); err == nil {
				subnets = append(subnets, netip.PrefixFrom(a, a.BitLen()))
				break
			}
		}
	}
	var random [4]byte
	rand.Read(random[:])
	for i := range 10000 {
		index := (int(random[0])*256 + int(random[1]) + i) % 10000
		name := fmt.Sprintf("virbgl%d", index)
		if _, err := os.Stat(filepath.Join("/sys/class/net", name)); errors.Is(err, os.ErrNotExist) && !bridgeNames[name] {
			n.Bridge = name
			break
		}
	}
	if n.Bridge == "" {
		return n, errors.New("no free virbgl bridge name")
	}

	start := int(random[2])*256 + int(random[3])
	for i := range 65536 + 4096 + 256 {
		k := (start + i) % (65536 + 4096 + 256)
		var addr [4]byte
		switch {
		case k < 65536:
			k = (k + 229*256) % 65536
			addr = [4]byte{10, byte(k / 256), byte(k), 0}
		case k < 65536+4096:
			k -= 65536
			addr = [4]byte{172, 16 + byte(k/256), byte(k), 0}
		default:
			addr = [4]byte{192, 168, byte(k - 65536 - 4096), 0}
		}
		candidate := netip.PrefixFrom(netip.AddrFrom4(addr), 24)
		overlap := false
		for _, used := range subnets {
			if candidate.Overlaps(used) {
				overlap = true
				break
			}
		}
		if !overlap {
			n.Subnet = candidate
			return n, nil
		}
	}
	return n, errors.New("no non-overlapping private IPv4 /24 found")
}

func (n networkSpec) xml() string {
	addr := n.Subnet.Addr().As4()
	address := func(last byte) netip.Addr {
		addr[3] = last
		return netip.AddrFrom4(addr)
	}
	return fmt.Sprintf(`<network>
  <name>%s</name>
  <uuid>%s</uuid>
  <forward mode='nat'/>
  <bridge name='%s' stp='off' delay='0'/>
  <ip address='%s' prefix='24'>
    <dhcp><range start='%s' end='%s'/></dhcp>
  </ip>
</network>
`, n.Name, n.UUID, n.Bridge, address(1), address(2), address(254))
}

func newUUID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func domainState(ctx context.Context, name string) (string, error) {
	state, err := virsh(ctx, "domstate", name)
	return strings.TrimSpace(state), err
}

func qemuNetdev(name string) (string, string, int) {
	pidFile, _ := os.ReadFile(filepath.Join("/run/libvirt/qemu", name+".pid"))
	pid := strings.TrimSpace(string(pidFile))
	dirs := []string{pid}
	if pid == "" {
		entries, _ := os.ReadDir("/proc")
		dirs = nil
		for _, ent := range entries {
			if _, err := strconv.Atoi(ent.Name()); err == nil {
				dirs = append(dirs, ent.Name())
			}
		}
	}
	for _, pid := range dirs {
		data, err := os.ReadFile(filepath.Join("/proc", pid, "cmdline"))
		if err != nil || !strings.Contains(string(data), "guest="+name+",") {
			continue
		}
		args := strings.Split(string(data), "\x00")
		for i := 0; i+1 < len(args); i++ {
			if args[i] != "-netdev" {
				continue
			}
			netdev := args[i+1]
			if !strings.HasPrefix(netdev, "tap,") && !strings.Contains(netdev, `"type":"tap"`) {
				continue
			}
			vhost := "off"
			if strings.Contains(netdev, "vhost=on") || strings.Contains(netdev, `"vhost":true`) {
				vhost = "on"
			}
			return vhost, netdev, activeQueues(netdev)
		}
	}
	return "unknown", "", 0
}

func activeQueues(arg string) int {
	for _, field := range []struct{ prefix, end string }{{`"fds":"`, `"`}, {"fds=", ","}} {
		if _, value, ok := strings.Cut(arg, field.prefix); ok {
			list, _, _ := strings.Cut(value, field.end)
			return 1 + strings.Count(list, ":")
		}
	}
	return 1
}

// traceCmdline arms boot-time kprobes on the paths a carrier report takes from
// the driver to a netlink listener. Each event records CPU, pid and a timestamp
// in the guest trace buffer, which survives a freeze in the memory dump. The
// field offsets (nlmsghdr seq and portid; net_device state and operstate) are
// those of kernel 7.3.4-300.fc45. The virtio_net driver functions cannot be
// probed at boot because the module is not loaded yet.
const traceCmdline = "sysrq_always_enabled=1 trace_buf_size=1024k kprobe_event=" +
	"p:rl_in,rtnl_getlink,seq=+8($arg2):u32,portid=+12($arg2):u32;" +
	"r:rl_out,rtnl_getlink;" +
	"p:ucast,rtnl_unicast,portid=$arg3:u32;" +
	"p:notify,rtnl_notify,portid=$arg3:u32,group=$arg4:u32;" +
	"p:car_on,netif_carrier_on,dev=$arg1:x64,state=+168($arg1):x64,oper=+792($arg1):u8;" +
	"p:car_off,netif_carrier_off,dev=$arg1:x64,state=+168($arg1):x64,oper=+792($arg1):u8;" +
	"p:lw_fire,linkwatch_fire_event,dev=$arg1:x64,state=+168($arg1):x64,oper=+792($arg1):u8;" +
	"p:lw_do,linkwatch_do_dev,dev=$arg1:x64,state=+168($arg1):x64,oper=+792($arg1):u8"
