# CI console excerpt

`run-ci-run-runtime-serial-excerpt.txt` holds the guest console lines around the failure in
a CI merge-group run (standard kernel 7.3.4-300.fc45, `{ci-test}`,
runtime boot). The last line, `Gained IPv6LL`, comes from later in the same log and is not contiguous
with the lines above it.

The excerpt is the only surviving copy: the run's `runtime-serial.log` artifact was expired, so the lines
were taken from a debugging session's captured output of that file rather than from the artifact itself.
The sequence is `Link UP`, `Gained carrier` (5.528 s), `Lost carrier` (5.534 s), then `Gained IPv6LL`
(7.059 s) with no DHCP.
