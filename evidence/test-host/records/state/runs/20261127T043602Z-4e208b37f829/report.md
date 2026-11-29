# Virtio carrier run 20261127T043602Z-4e208b37f829

- Profile ubuntu, requested kernel 7.3.4, Fedora network stack networkmanager
- Iterations 1 of 1, concurrency 1, wall time 11.56 s, 5.2 boots/min
- Genuine hits 1, synthetic hits 0
- ok 0
- hit 1
- hit-nolink 0
- flap-recovered 0
- boot-timeout 0
- error 0

The rate uses successful boots and genuine hits. Synthetic hits, errors, and boot timeouts are excluded.

1 eligible boots, rate 100.0000%, Wilson 95% interval 20.6549%–100.0000%.

## Environment

- Guest kernel 7.3.6-529736amp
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
      <source network='{domain}-20261127T043602Z-4e208b37f829'/>
      <model type='virtio'/>
      
    </interface>
```

Flags

```text
["--state" "{workdir}/state" "--profile" "ubuntu" "--image" "{workdir}/images/noble-server-cloudimg-amd64.img" "--kernel-image" "{workdir}/kbuild/out/736amp/bzImage" "--user-data" "{workdir}/serial-20vcpu/slot6-user-data.yaml" "--count" "1" "--concurrency" "1" "--max-frozen" "1" "--timeout" "180s"]
```

## Iterations

| Boot | Class | Since boot (ms) | Gain to loss (ms) | Frozen | Synthetic |
| ---: | --- | ---: | ---: | --- | --- |
| 1 | hit | 5251 | 6.010 | true | false |
