# Virtio carrier run 20261126T221056Z-55344cdb9f0b

- Profile sysd, requested kernel 7.3.4, Fedora network stack networkmanager
- Iterations 15 of 120, concurrency 1, wall time 443.94 s, 2.0 boots/min
- Genuine hits 2, synthetic hits 0
- ok 12
- hit 1
- hit-nolink 1
- flap-recovered 0
- boot-timeout 0
- error 1

The rate uses successful boots and genuine hits. Synthetic hits, errors, and boot timeouts are excluded.

14 eligible boots, rate 14.2857%, Wilson 95% interval 4.0094%–39.9414%.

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
      <source network='{domain}-20261126T221056Z-55344cdb9f0b'/>
      <model type='virtio'/>
      
    </interface>
```

Flags

```text
["--state" "{workdir}/state" "--profile" "sysd" "--kernel-image" "{workdir}/kbuild/out/amp/bzImage" "--initrd-overlay" "{workdir}/kbuild/out/amp/modules-overlay.cpio" "--networkd-debug" "--debug-shell" "--probe" "networkctl-reconfigure" "--timeout" "20m" "--count" "120" "--concurrency" "1"]
```

## Iterations

| Boot | Class | Since boot (ms) | Gain to loss (ms) | Frozen | Synthetic |
| ---: | --- | ---: | ---: | --- | --- |
| 1 | ok | 40641 |  | false | false |
| 2 | ok | 36410 |  | false | false |
| 3 | ok | 39096 |  | false | false |
| 4 | ok | 33192 |  | false | false |
| 5 | ok | 17097 |  | false | false |
| 6 | ok | 14244 |  | false | false |
| 7 | hit | 12635 | 10.024 | true | false |
| 8 | ok | 18694 |  | false | false |
| 9 | ok | 19590 |  | false | false |
| 10 | ok | 19167 |  | false | false |
| 11 | ok | 18605 |  | false | false |
| 12 | ok | 17172 |  | false | false |
| 13 | ok | 13722 |  | false | false |
| 14 | hit-nolink | 29520 |  | false | false |
| 15 | error | 0 |  | false | false |
