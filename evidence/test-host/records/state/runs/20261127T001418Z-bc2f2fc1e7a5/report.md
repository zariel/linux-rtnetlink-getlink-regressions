# Virtio carrier run 20261127T001418Z-bc2f2fc1e7a5

- Profile mini, requested kernel 7.3.4, Fedora network stack networkmanager
- Iterations 80 of 80, concurrency 8, wall time 42.57 s, 112.8 boots/min
- Genuine hits 0, synthetic hits 0
- ok 80
- hit 0
- hit-nolink 0
- flap-recovered 0
- boot-timeout 0
- error 0

The rate uses successful boots and genuine hits. Synthetic hits, errors, and boot timeouts are excluded.

80 eligible boots, rate 0.0000%, Wilson 95% interval 0.0000%–4.5818%.
Rule-of-three upper bound 3.7500%.

## Environment

- Guest kernel 7.3.4-300.fc45.x86_64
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
      <source network='{domain}-20261127T001418Z-bc2f2fc1e7a5'/>
      <model type='virtio'/>
      
    </interface>
```

Flags

```text
["--state" "{workdir}/state" "--profile" "mini" "--kernel" "7.3.4" "--count" "80" "--concurrency" "8"]
```

## Iterations

| Boot | Class | Since boot (ms) | Gain to loss (ms) | Frozen | Synthetic |
| ---: | --- | ---: | ---: | --- | --- |
| 1 | ok | 4174 |  | false | false |
| 2 | ok | 4119 |  | false | false |
| 3 | ok | 4044 |  | false | false |
| 4 | ok | 4154 |  | false | false |
| 5 | ok | 4216 |  | false | false |
| 6 | ok | 4131 |  | false | false |
| 7 | ok | 4094 |  | false | false |
| 8 | ok | 4123 |  | false | false |
| 9 | ok | 3928 |  | false | false |
| 10 | ok | 3989 |  | false | false |
| 11 | ok | 3829 |  | false | false |
| 12 | ok | 4046 |  | false | false |
| 13 | ok | 3987 |  | false | false |
| 14 | ok | 3962 |  | false | false |
| 15 | ok | 4054 |  | false | false |
| 16 | ok | 3926 |  | false | false |
| 17 | ok | 3935 |  | false | false |
| 18 | ok | 3862 |  | false | false |
| 19 | ok | 3768 |  | false | false |
| 20 | ok | 4012 |  | false | false |
| 21 | ok | 4059 |  | false | false |
| 22 | ok | 4092 |  | false | false |
| 23 | ok | 4012 |  | false | false |
| 24 | ok | 3959 |  | false | false |
| 25 | ok | 3982 |  | false | false |
| 26 | ok | 3983 |  | false | false |
| 27 | ok | 3900 |  | false | false |
| 28 | ok | 4016 |  | false | false |
| 29 | ok | 4033 |  | false | false |
| 30 | ok | 4157 |  | false | false |
| 31 | ok | 3999 |  | false | false |
| 32 | ok | 3996 |  | false | false |
| 33 | ok | 2777 |  | false | false |
| 34 | ok | 2852 |  | false | false |
| 35 | ok | 2876 |  | false | false |
| 36 | ok | 2892 |  | false | false |
| 37 | ok | 2695 |  | false | false |
| 38 | ok | 2775 |  | false | false |
| 39 | ok | 3098 |  | false | false |
| 40 | ok | 2735 |  | false | false |
| 41 | ok | 2730 |  | false | false |
| 42 | ok | 2471 |  | false | false |
| 43 | ok | 2616 |  | false | false |
| 44 | ok | 2828 |  | false | false |
| 45 | ok | 2730 |  | false | false |
| 46 | ok | 2733 |  | false | false |
| 47 | ok | 2744 |  | false | false |
| 48 | ok | 2785 |  | false | false |
| 49 | ok | 2696 |  | false | false |
| 50 | ok | 2647 |  | false | false |
| 51 | ok | 2776 |  | false | false |
| 52 | ok | 2753 |  | false | false |
| 53 | ok | 2997 |  | false | false |
| 54 | ok | 2841 |  | false | false |
| 55 | ok | 2800 |  | false | false |
| 56 | ok | 2843 |  | false | false |
| 57 | ok | 2775 |  | false | false |
| 58 | ok | 2740 |  | false | false |
| 59 | ok | 2713 |  | false | false |
| 60 | ok | 2719 |  | false | false |
| 61 | ok | 2750 |  | false | false |
| 62 | ok | 2838 |  | false | false |
| 63 | ok | 2815 |  | false | false |
| 64 | ok | 2797 |  | false | false |
| 65 | ok | 2825 |  | false | false |
| 66 | ok | 2669 |  | false | false |
| 67 | ok | 2646 |  | false | false |
| 68 | ok | 2693 |  | false | false |
| 69 | ok | 2807 |  | false | false |
| 70 | ok | 2532 |  | false | false |
| 71 | ok | 3044 |  | false | false |
| 72 | ok | 2843 |  | false | false |
| 73 | ok | 2790 |  | false | false |
| 74 | ok | 2643 |  | false | false |
| 75 | ok | 2552 |  | false | false |
| 76 | ok | 2726 |  | false | false |
| 77 | ok | 2969 |  | false | false |
| 78 | ok | 2807 |  | false | false |
| 79 | ok | 2553 |  | false | false |
| 80 | ok | 2662 |  | false | false |
