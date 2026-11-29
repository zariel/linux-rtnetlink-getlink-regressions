# Virtio carrier run 20261126T220045Z-e4e579fc365d

- Profile sysd, requested kernel 7.3.4, Fedora network stack networkmanager
- Iterations 20 of 20, concurrency 2, wall time 364.14 s, 3.3 boots/min
- Genuine hits 0, synthetic hits 0
- ok 20
- hit 0
- hit-nolink 0
- flap-recovered 0
- boot-timeout 0
- error 0

The rate uses successful boots and genuine hits. Synthetic hits, errors, and boot timeouts are excluded.

20 eligible boots, rate 0.0000%, Wilson 95% interval 0.0000%–16.1125%.
Rule-of-three upper bound 15.0000%.

## Environment

- Guest kernel 7.3.4-glbase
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
      <source network='{domain}-20261126T220045Z-e4e579fc365d'/>
      <model type='virtio'/>
      
    </interface>
```

Flags

```text
["--state" "{workdir}/state" "--profile" "sysd" "--kernel-image" "{workdir}/kbuild/out/base/bzImage" "--initrd-overlay" "{workdir}/kbuild/out/base/modules-overlay.cpio" "--networkd-debug" "--debug-shell" "--count" "20" "--concurrency" "2" "--max-frozen" "2"]
```

## Iterations

| Boot | Class | Since boot (ms) | Gain to loss (ms) | Frozen | Synthetic |
| ---: | --- | ---: | ---: | --- | --- |
| 1 | ok | 35206 |  | false | false |
| 2 | ok | 40987 |  | false | false |
| 3 | ok | 33172 |  | false | false |
| 4 | ok | 32395 |  | false | false |
| 5 | ok | 32432 |  | false | false |
| 6 | ok | 32420 |  | false | false |
| 7 | ok | 35700 |  | false | false |
| 8 | ok | 34817 |  | false | false |
| 9 | ok | 32431 |  | false | false |
| 10 | ok | 30169 |  | false | false |
| 11 | ok | 30447 |  | false | false |
| 12 | ok | 33475 |  | false | false |
| 13 | ok | 36804 |  | false | false |
| 14 | ok | 38260 |  | false | false |
| 15 | ok | 32071 |  | false | false |
| 16 | ok | 33187 |  | false | false |
| 17 | ok | 32419 |  | false | false |
| 18 | ok | 35619 |  | false | false |
| 19 | ok | 32807 |  | false | false |
| 20 | ok | 32102 |  | false | false |
