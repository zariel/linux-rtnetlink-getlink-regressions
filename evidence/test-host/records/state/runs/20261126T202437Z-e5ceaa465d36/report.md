# Virtio carrier run 20261126T202437Z-e5ceaa465d36

- Profile sysd, requested kernel 7.3.4, Fedora network stack networkmanager
- Iterations 16 of 16, concurrency 8, wall time 27.35 s, 35.1 boots/min
- Genuine hits 1, synthetic hits 0
- ok 15
- hit 1
- hit-nolink 0
- boot-timeout 0
- error 0

The rate uses successful boots and genuine hits. Synthetic hits, errors, and boot timeouts are excluded.

16 eligible boots, rate 6.2500%, Wilson 95% interval 1.1119%–28.3287%.

## Environment

- Guest kernel 7.3.4-300.fc45.x86_64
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
      <source network='{domain}-20261126T202437Z-e5ceaa465d36'/>
      <model type='virtio'/>
      
    </interface>
```

Flags

```text
["--state" "{workdir}/state" "--profile" "sysd" "--count" "16" "--concurrency" "8"]
```

## Iterations

| Boot | Class | Since boot (ms) | Gain to loss (ms) | Frozen | Synthetic |
| ---: | --- | ---: | ---: | --- | --- |
| 1 | ok | 13011 |  | false | false |
| 2 | ok | 12400 |  | false | false |
| 3 | ok | 12338 |  | false | false |
| 4 | ok | 12760 |  | false | false |
| 5 | ok | 12157 |  | false | false |
| 6 | ok | 12643 |  | false | false |
| 7 | hit | 9797 | 10.606 | true | false |
| 8 | ok | 12845 |  | false | false |
| 9 | ok | 12233 |  | false | false |
| 10 | ok | 11538 |  | false | false |
| 11 | ok | 12212 |  | false | false |
| 12 | ok | 11925 |  | false | false |
| 13 | ok | 12038 |  | false | false |
| 14 | ok | 12165 |  | false | false |
| 15 | ok | 11815 |  | false | false |
| 16 | ok | 11956 |  | false | false |
