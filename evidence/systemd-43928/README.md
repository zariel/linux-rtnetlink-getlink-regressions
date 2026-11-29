# Related reproducer loop

A 30-cycle veth and netns loop (`repro-loop.sh`) and the `.network`
file (`00-veth-repro.network`) from an unrelated systemd-networkd
report, copied verbatim from that report's body. It was run to see
whether the reported "Failed to update link state: No such device"
retry bursts depend on the kernel change under study.

What ran: v7.4-rc4 and v7.4-rc4 plus the fix, on a Fedora 45 GA guest
with systemd 262 (262-3.fc45), 3 runs per mode with and without the
`Unmanaged=yes` file. The counted lines were "Failed to update link
state: No such device", "entered the failed state frequently" and
"Failed to wait for the interface to be initialized: No such device".
Result: 0, 0 and 0 in every run on both kernels. No change; the
symptom was not reproduced. The console shows no networkd line naming
the loop's veth links, so the zeros do not show that the code path was
exercised. Results are in `reports/results.md`.
