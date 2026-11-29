#!/bin/sh
# Copied verbatim from https://github.com/systemd/systemd/issues/43928
# ("Steps to reproduce the problem"), fetched 2026-11-27. Run as root
# while following `journalctl -fu systemd-networkd`.
for i in $(seq 1 30); do
    ip link add "nrh$i" type veth peer name "nrp$i"
    ip netns add "nrns$i"
    ip link set "nrp$i" netns "nrns$i"
    ip netns del "nrns$i"
done
