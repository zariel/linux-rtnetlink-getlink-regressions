# Virtio carrier run 20261126T221056Z-db9a2fcee0db

- Profile sysd, requested kernel 7.3.4, Fedora network stack networkmanager
- Iterations 3 of 120, concurrency 1, wall time 177.00 s, 1.0 boots/min
- Genuine hits 1, synthetic hits 0
- ok 1
- hit 0
- hit-nolink 1
- flap-recovered 0
- boot-timeout 0
- error 1

The rate uses successful boots and genuine hits. Synthetic hits, errors, and boot timeouts are excluded.

2 eligible boots, rate 50.0000%, Wilson 95% interval 9.4531%–90.5469%.

Run error

```text
context canceled
```

## Environment

- Guest kernel 7.3.4-glamp
- Guest systemd 262.1-1.fc45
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
      <source network='{domain}-20261126T221056Z-db9a2fcee0db'/>
      <model type='virtio'/>
      
    </interface>
```

Flags

```text
["--state" "{workdir}/state" "--profile" "sysd" "--kernel-image" "{workdir}/kbuild/out/amp/bzImage" "--initrd-overlay" "{workdir}/kbuild/out/amp/modules-overlay.cpio" "--networkd-debug" "--debug-shell" "--probe" "networkctl-down-up" "--timeout" "20m" "--count" "120" "--concurrency" "1"]
```

## Iterations

| Boot | Class | Since boot (ms) | Gain to loss (ms) | Frozen | Synthetic |
| ---: | --- | ---: | ---: | --- | --- |
| 1 | ok | 32272 |  | false | false |
| 2 | hit-nolink | 51264 |  | false | false |
| 3 | error | 0 |  | false | false |
