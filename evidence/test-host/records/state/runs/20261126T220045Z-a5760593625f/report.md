# Virtio carrier run 20261126T220045Z-a5760593625f

- Profile sysd, requested kernel 7.3.4, Fedora network stack networkmanager
- Iterations 20 of 20, concurrency 2, wall time 398.16 s, 3.0 boots/min
- Genuine hits 4, synthetic hits 0
- ok 16
- hit 0
- hit-nolink 4
- flap-recovered 0
- boot-timeout 0
- error 0

The rate uses successful boots and genuine hits. Synthetic hits, errors, and boot timeouts are excluded.

20 eligible boots, rate 20.0000%, Wilson 95% interval 8.0658%–41.6017%.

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
      <source network='{domain}-20261126T220045Z-a5760593625f'/>
      <model type='virtio'/>
      
    </interface>
```

Flags

```text
["--state" "{workdir}/state" "--profile" "sysd" "--kernel-image" "{workdir}/kbuild/out/amp/bzImage" "--initrd-overlay" "{workdir}/kbuild/out/amp/modules-overlay.cpio" "--networkd-debug" "--debug-shell" "--count" "20" "--concurrency" "2" "--max-frozen" "2"]
```

## Iterations

| Boot | Class | Since boot (ms) | Gain to loss (ms) | Frozen | Synthetic |
| ---: | --- | ---: | ---: | --- | --- |
| 1 | ok | 42980 |  | false | false |
| 2 | ok | 43577 |  | false | false |
| 3 | ok | 38280 |  | false | false |
| 4 | ok | 38293 |  | false | false |
| 5 | ok | 39643 |  | false | false |
| 6 | ok | 37064 |  | false | false |
| 7 | ok | 34733 |  | false | false |
| 8 | ok | 36417 |  | false | false |
| 9 | hit-nolink | 41482 |  | true | false |
| 10 | hit-nolink | 45403 |  | true | false |
| 11 | ok | 36340 |  | false | false |
| 12 | ok | 35336 |  | false | false |
| 13 | ok | 27643 |  | false | false |
| 14 | ok | 31637 |  | false | false |
| 15 | hit-nolink | 43200 |  | false | false |
| 16 | ok | 31522 |  | false | false |
| 17 | hit-nolink | 45856 |  | false | false |
| 18 | ok | 30696 |  | false | false |
| 19 | ok | 24003 |  | false | false |
| 20 | ok | 26954 |  | false | false |
