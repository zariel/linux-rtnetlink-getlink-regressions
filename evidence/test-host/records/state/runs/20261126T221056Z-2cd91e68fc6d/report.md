# Virtio carrier run 20261126T221056Z-2cd91e68fc6d

- Profile sysd, requested kernel 7.3.4, Fedora network stack networkmanager
- Iterations 6 of 120, concurrency 1, wall time 262.59 s, 1.4 boots/min
- Genuine hits 1, synthetic hits 0
- ok 4
- hit 0
- hit-nolink 1
- flap-recovered 0
- boot-timeout 0
- error 1

The rate uses successful boots and genuine hits. Synthetic hits, errors, and boot timeouts are excluded.

5 eligible boots, rate 20.0000%, Wilson 95% interval 3.6224%–62.4465%.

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
      <source network='{domain}-20261126T221056Z-2cd91e68fc6d'/>
      <model type='virtio'/>
      
    </interface>
```

Flags

```text
["--state" "{workdir}/state" "--profile" "sysd" "--kernel-image" "{workdir}/kbuild/out/amp/bzImage" "--initrd-overlay" "{workdir}/kbuild/out/amp/modules-overlay.cpio" "--networkd-debug" "--debug-shell" "--probe" "networkctl-up" "--timeout" "20m" "--count" "120" "--concurrency" "1"]
```

## Iterations

| Boot | Class | Since boot (ms) | Gain to loss (ms) | Frozen | Synthetic |
| ---: | --- | ---: | ---: | --- | --- |
| 1 | ok | 43223 |  | false | false |
| 2 | ok | 38297 |  | false | false |
| 3 | ok | 34494 |  | false | false |
| 4 | hit-nolink | 47019 |  | false | false |
| 5 | ok | 15837 |  | false | false |
| 6 | error | 0 |  | false | false |
