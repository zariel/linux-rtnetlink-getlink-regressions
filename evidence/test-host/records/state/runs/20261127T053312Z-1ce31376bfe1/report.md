# Virtio carrier run 20261127T053312Z-1ce31376bfe1

- Profile ubuntu, requested kernel 7.3.4, Fedora network stack networkmanager
- Iterations 1 of 1, concurrency 1, wall time 87.99 s, 0.7 boots/min
- Genuine hits 0, synthetic hits 0
- ok 1
- hit 0
- hit-nolink 0
- flap-recovered 0
- boot-timeout 0
- error 0

The rate uses successful boots and genuine hits. Synthetic hits, errors, and boot timeouts are excluded.

1 eligible boots, rate 0.0000%, Wilson 95% interval 0.0000%–79.3451%.
Rule-of-three upper bound 100.0000%.

## Environment

- Guest kernel 7.4.0-rc4-glv7.4-rc4-guestcfg
- Guest systemd unavailable
- Host kernel 6.18.64
- Memory 1024 MiB, vCPUs 2, queues requested 0, observed 1
- vhost requested default, observed on, /dev/vhost-net visible true

```text
Compiled against library: libvirt 12.8.0
Using library: libvirt 12.8.0
Using API: QEMU 12.8.0
Running hypervisor: QEMU 11.1.2
Running against daemon: 12.8.0
QEMU emulator version 11.1.2
Copyright (c) 2003-2026 Fabrice Bellard and the QEMU Project developers
```

```xml
<interface type='network'>
      <mac address='{mac}'/>
      <source network='{domain}-20261127T053312Z-1ce31376bfe1'/>
      <model type='virtio'/>
      
    </interface>
```

Flags

```text
["--state" "{workdir}/state" "--profile" "ubuntu" "--image" "{workdir}/images/Fedora-Cloud-Base-Generic-45-1.4.x86_64.qcow2" "--kernel-image" "{workdir}/kbuild/out/v7.4-rc4-guestcfg/bzImage" "--user-data" "{workdir}/serial-20vcpu/slot5-user-data-nofile.yaml" "--guest-cmdline" "console=ttyS0,115200n8 root=/dev/vda3 rootfstype=btrfs rootflags=subvol=root rw loglevel=6 systemd.journald.forward_to_console=1 systemd.journald.max_level_console=info" "--observe" "R43928-DONE" "--timeout" "900s" "--count" "1" "--concurrency" "1"]
```

## Iterations

| Boot | Class | Since boot (ms) | Gain to loss (ms) | Frozen | Synthetic |
| ---: | --- | ---: | ---: | --- | --- |
| 1 | ok | 86074 |  | false | false |
