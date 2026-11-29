# Provenance

This investigation was carried out by AI agents under the reporter's
direction. The reporter personally ran nlrace.c on a development
machine and saw the reported failures; reviewed nlrace.c and
identified races in it, which the agents then fixed; reviewed
rtnl_getlink() in the kernel source; and searched lore for related
bugs, reports and patches (one related report with a different cause,
cited in the ordering mail). For the netns bug the reporter reviewed
rtnl_getlink() and __dev_change_net_namespace(), reviewed nlnetns.c
and reproduced the bug with it on the same machine. The reporter
reviewed the offered fix patches, and has not reviewed the Go netns
reproducer or the selftest.
Each claim in the reports carries a run ID in reports/results.md or a
source reference.

Status terms: **measured** means observed in a run with an ID;
**source** means read from kernel or systemd source; **inferred** means
reasoning from either. **Author-only** marks results no one other than
their author has checked.

## Roles and models

| Role | Model | Produced | Independent check |
|---|---|---|---|
| Orchestrator | Claude Opus 5.5 | Briefs, experiment design (no-flood control, the amplifier A/B, the live-hit probe design), the investigation log, fixes to the reproducers | Read rtnl_getlink() in the Fedora 7.3.4 source and confirmed the unlock-then-unicast window; checked e896e5c0734b and its parent, MAINTAINERS and linux-7.3.y through the GitHub API |
| Design and review | Claude Fable 5.2 | Isolation plan and the amplifier idea; the series review (findings F1 to F6); the ordering and netns fix designs and their reconciliation into a two-patch series; the selftest designs; the review of the minimised nlrace.c; final review of the package (two independent passes) | F2 to F5 are source-only and author-only. F1, the netns bug, was reproduced (measured, results.md) |
| Harness and test-host runs | Claude Sonnet 5.5 | Harness extensions, hit 7, the kernel matrix, the amplifier smoke, the recovery probes, pass 1 and pass 2, the fix verification, the A/B and taint checks | The orchestrator recounted headline counts from the per-run records |
| Kernel builds | Claude Sonnet 5.5 | kernel.org 7.3.4 base/amp/fix builds with the Fedora config; the mainline points, v7.3.6, v7.4-rc4 and v6.18.65 with the small config | The orchestrator checked the patches; the harness booted base and amp (Linux version lines in the console) |
| Upstream search | Claude Sonnet 5.5 | Commit history, the Fixes: follow-up, absence of reports, Cc list | The orchestrator checked linux-7.3.y; lore was not searchable automatically, so the reporter ran the duplicate check by hand |
| Reproducers | Claude Sonnet 5.5; Claude Opus 5.5 | nlrace.c; its minimisation and reader comments; the review fixes (receiver filter, bounded drains, exit status 125 on setup error); the Go netns and dump extensions | A fresh review found the oracle unchanged by the minimisation; the orchestrator reproduced violations with a static build |
| Netns reproducer oracle check | Claude Opus 5.5 | Event-order check of the netns reproducer on a distribution 7.3.5 kernel (64 of 150 iterations foreign) | Own check; the vanilla counts come from the serialised passes |
| Drafting and packaging | Claude Sonnet 5.5 | The mail texts, the systemd issue, the explainer; the bundle layout and publish scrub | The orchestrator briefed every factual claim; counts are copied from results.md |
| First harness and Go nlrace; fingerprint tool | OpenAI gpt-6.2-sol (Codex) | First version of the repro harness; the Go reproducer (unit-tested ordering checker); the memory-dump fingerprint classifier | Extended and exercised by the harness runs; the classifier has a golden test against the hit 7 values and has not been used on a second hit |
| Source analysis and reviews | OpenAI gpt-6.2-astra (Codex) | Kernel and networkd 262.1 ordering analysis with file:line; the hit 7 memory-dump analysis; a rename-timing comparison of CI hits against control boots (does not discriminate; author-only); read-only reviews of the ordering fix and of the reconciled series | The series review reached the same window independently and corrected the linkwatch_sync_dev ordering; the networkd claims are author-only apart from the reading of `link_initialized_handler()` |

## What is measured and what is inferred

- **Measured:**
  - the nlrace violation counts and controls on each kernel, and the
    bisect to e896e5c0734b (results.md);
  - the fix verification against a same-binary control, the lockdep
    and KASAN run, and the selftest results;
  - amp 4/20 against base 0/20 persistent hits, and the A/B on a
    stock guest (17/100 against 0/100) with its taint checks;
  - the recovery-probe outcomes and the live no-action control;
  - the hit-7 kernel state at freeze, and hit 7 and restored amp hits
    healing after restore;
  - the CI console sequences.
- **Source:**
  - the unlock-then-unicast window in rtnl_getlink() since
    e896e5c0734b;
  - pre-7.2 dispatch holding RTNL across the doit;
  - networkd applying GETLINK replies through link_update() and using
    GETLINK as a barrier;
  - F2 to F5; the mechanism of the netns bug (F1, the missing netns
    recheck), whose behaviour is measured.
- **Inferred:**
  - that the stale message in a real hit is the reply to networkd's
    post-SETLINK GETLINK (no traced natural hit);
  - that QEMU's post-restore announce heals restored hits;
  - that CI hits are the same mechanism, which rests on the matching
    signature only;
  - that networkd versions other than 255.4 and 262.1 behave alike.
