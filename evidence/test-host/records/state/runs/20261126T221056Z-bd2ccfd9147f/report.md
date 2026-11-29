# Virtio carrier run 20261126T221056Z-bd2ccfd9147f

- Profile sysd, requested kernel 7.3.4, Fedora network stack networkmanager
- Iterations 18 of 120, concurrency 1, wall time 471.78 s, 2.3 boots/min
- Genuine hits 0, synthetic hits 0
- ok 17
- hit 0
- hit-nolink 0
- flap-recovered 0
- boot-timeout 0
- error 1

The rate uses successful boots and genuine hits. Synthetic hits, errors, and boot timeouts are excluded.

17 eligible boots, rate 0.0000%, Wilson 95% interval 0.0000%–18.4318%.
Rule-of-three upper bound 17.6471%.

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
      <source network='{domain}-20261126T221056Z-bd2ccfd9147f'/>
      <model type='virtio'/>
      
    </interface>
```

Flags

```text
["--state" "{workdir}/state" "--profile" "sysd" "--kernel-image" "{workdir}/kbuild/out/amp/bzImage" "--initrd-overlay" "{workdir}/kbuild/out/amp/modules-overlay.cpio" "--networkd-debug" "--debug-shell" "--probe" "ip-link" "--timeout" "20m" "--count" "120" "--concurrency" "1"]
```

## Iterations

| Boot | Class | Since boot (ms) | Gain to loss (ms) | Frozen | Synthetic |
| ---: | --- | ---: | ---: | --- | --- |
| 1 | ok | 42838 |  | false | false |
| 2 | ok | 37556 |  | false | false |
| 3 | ok | 38905 |  | false | false |
| 4 | ok | 31794 |  | false | false |
| 5 | ok | 21951 |  | false | false |
| 6 | ok | 15676 |  | false | false |
| 7 | ok | 14508 |  | false | false |
| 8 | ok | 20223 |  | false | false |
| 9 | ok | 20466 |  | false | false |
| 10 | ok | 31549 |  | false | false |
| 11 | ok | 25357 |  | false | false |
| 12 | ok | 14225 |  | false | false |
| 13 | ok | 14572 |  | false | false |
| 14 | ok | 19452 |  | false | false |
| 15 | ok | 21091 |  | false | false |
| 16 | ok | 29466 |  | false | false |
| 17 | ok | 27904 |  | false | false |
| 18 | error | 0 |  | false | false |
