# Virtio carrier run 20261126T234459Z-126913b76f3d

- Profile mini, requested kernel 7.3.4, Fedora network stack networkmanager
- Iterations 1 of 1, concurrency 1, wall time 775.33 s, 0.1 boots/min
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

- Guest kernel 7.1.0-rc4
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
      <source network='{domain}-20261126T234459Z-126913b76f3d'/>
      <model type='virtio'/>
      
    </interface>
```

Flags

```text
["--state" "{workdir}/state" "--profile" "mini" "--kernel-image" "{workdir}/kbuild/out/mainline-good/bzImage" "--nlrace" "{workdir}/bin/nlrace-ext" "--nlrace-c" "{workdir}/bin/nlrace-c-static" "--extra-cmdline" "repro.nlrace=30000 repro.nldummy=1 repro.nlflood=4" "--lease-timeout" "3000s" "--timeout" "3000s" "--count" "1" "--concurrency" "1"]
```

## Iterations

| Boot | Class | Since boot (ms) | Gain to loss (ms) | Frozen | Synthetic |
| ---: | --- | ---: | ---: | --- | --- |
| 1 | ok | 762493 |  | false | false |
