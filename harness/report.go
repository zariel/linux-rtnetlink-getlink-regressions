// SPDX-License-Identifier: GPL-2.0
package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

var classes = []class{ok, hit, noLink, recovered, bootTimeout, failed}

type proportion struct {
	Samples     int      `json:"samples"`
	Rate        float64  `json:"rate"`
	Lower       float64  `json:"wilson_95_lower"`
	Upper       float64  `json:"wilson_95_upper"`
	RuleOfThree *float64 `json:"rule_of_three_upper,omitempty"`
}

func wilson(hits, samples int) *proportion {
	if samples == 0 {
		return nil
	}
	const z = 1.959963984540054
	n := float64(samples)
	rate := float64(hits) / n
	denom := 1 + z*z/n
	center := (rate + z*z/(2*n)) / denom
	radius := z * math.Sqrt(rate*(1-rate)/n+z*z/(4*n*n)) / denom
	result := &proportion{Samples: samples, Rate: rate, Lower: max(0, center-radius), Upper: min(1, center+radius)}
	if hits == 0 {
		upper := min(1, 3/n)
		result.RuleOfThree = &upper
	}
	return result
}

type runReport struct {
	runManifest
	Counts         map[class]int `json:"counts"`
	Iterations     []iteration   `json:"iterations"`
	Hits           int           `json:"hits"`
	Synthetic      int           `json:"synthetic_hits"`
	Statistics     *proportion   `json:"statistics"`
	WallSeconds    float64       `json:"wall_seconds"`
	BootsPerMinute float64       `json:"boots_per_minute"`
}

func writeReport(dir string) (runReport, error) {
	m, err := readManifest(dir)
	if err != nil {
		return runReport{}, err
	}
	r := runReport{runManifest: m, Counts: make(map[class]int), Iterations: []iteration{}}
	for _, class := range classes {
		r.Counts[class] = 0
	}
	boots := filepath.Join(dir, "boots")
	entries, err := os.ReadDir(boots)
	if err != nil {
		return r, err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !ownDomain(m.ID, entry.Name()) {
			continue
		}
		file := filepath.Join(boots, entry.Name(), "iteration.json")
		it, err := readJSON[iteration](file)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return r, err
		}
		r.Counts[it.Class]++
		if it.Synthetic {
			r.Synthetic++
		}
		r.Iterations = append(r.Iterations, it)
	}
	slices.SortFunc(r.Iterations, func(a, b iteration) int { return a.Index - b.Index })

	r.Hits = r.Counts[hit] + r.Counts[noLink] - r.Synthetic
	r.Statistics = wilson(r.Hits, r.Hits+r.Counts[ok])
	finished := m.Finished
	if finished.IsZero() {
		finished = m.Started
		for _, it := range r.Iterations {
			finished = maxTime(finished, it.Started.Add(time.Duration(it.Seconds*float64(time.Second))))
		}
	}
	r.WallSeconds = finished.Sub(m.Started).Seconds()
	if r.WallSeconds > 0 {
		r.BootsPerMinute = float64(len(r.Iterations)) * 60 / r.WallSeconds
	}
	if err := writeJSON(filepath.Join(dir, "report.json"), r); err != nil {
		return r, err
	}
	return r, atomicWrite(filepath.Join(dir, "report.md"), []byte(r.markdown()))
}

func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func (r runReport) markdown() string {
	var out strings.Builder
	fmt.Fprintf(&out, "# Virtio carrier run %s\n\n", r.ID)
	fmt.Fprintf(&out, "- Profile %s, requested kernel %s, Fedora network stack %s\n", r.Profile, r.Kernel, r.NetStack)
	fmt.Fprintf(&out, "- Iterations %d of %d, concurrency %d, wall time %.2f s, %.1f boots/min\n",
		len(r.Iterations), r.Requested, r.Concurrency, r.WallSeconds, r.BootsPerMinute)
	fmt.Fprintf(&out, "- Genuine hits %d, synthetic hits %d\n", r.Hits, r.Synthetic)
	for _, c := range classes {
		fmt.Fprintf(&out, "- %s %d\n", c, r.Counts[c])
	}
	fmt.Fprintln(&out, "\nThe rate uses successful boots and genuine hits. Synthetic hits, errors, and boot timeouts are excluded.")
	if p := r.Statistics; p != nil {
		fmt.Fprintf(&out, "\n%d eligible boots, rate %.4f%%, Wilson 95%% interval %.4f%%–%.4f%%.\n",
			p.Samples, 100*p.Rate, 100*p.Lower, 100*p.Upper)
		if p.RuleOfThree != nil {
			fmt.Fprintf(&out, "Rule-of-three upper bound %.4f%%.\n", 100*(*p.RuleOfThree))
		}
	} else {
		fmt.Fprintln(&out, "\nNo eligible boots for a rate or confidence interval.")
	}
	if r.Failure != "" {
		fmt.Fprintf(&out, "\nRun error\n\n```text\n%s\n```\n", r.Failure)
	}

	var kernels, versions, vhosts, queues []string
	for _, it := range r.Iterations {
		kernels = append(kernels, it.Kernel)
		versions = append(versions, it.Systemd)
		vhosts = append(vhosts, it.Vhost)
		if it.Queues != 0 {
			queues = append(queues, fmt.Sprint(it.Queues))
		}
	}
	fmt.Fprintf(&out, "\n## Environment\n\n- Guest kernel %s\n- Guest systemd %s\n- Host kernel %s\n",
		observed(kernels), observed(versions), r.HostKernel)
	fmt.Fprintf(&out, "- Memory %d MiB, vCPUs %d, queues requested %d, observed %s\n",
		r.MemoryMiB, r.VCPUs, r.Queues, observed(queues))
	fmt.Fprintf(&out, "- vhost requested %s, observed %s, /dev/vhost-net visible %t\n", r.Vhost, observed(vhosts), r.VhostDevice)
	fmt.Fprintf(&out, "\n```text\n%s\n%s\n```\n", strings.TrimSpace(r.VirshVersion), strings.TrimSpace(r.Emulator))
	fmt.Fprintf(&out, "\n```xml\n%s\n```\n", r.InterfaceXML)
	fmt.Fprintf(&out, "\nFlags\n\n```text\n%q\n```\n", r.Flags)

	fmt.Fprintln(&out, "\n## Iterations\n\n| Boot | Class | Since boot (ms) | Gain to loss (ms) | Frozen | Synthetic |\n| ---: | --- | ---: | ---: | --- | --- |")
	for _, it := range r.Iterations {
		delta := ""
		if it.FlapMS != nil {
			delta = fmt.Sprintf("%.3f", *it.FlapMS)
		}
		fmt.Fprintf(&out, "| %d | %s | %d | %s | %t | %t |\n", it.Index, it.Class, it.SinceBootMS, delta, it.Frozen, it.Synthetic)
	}
	return out.String()
}

func observed(values []string) string {
	slices.Sort(values)
	values = slices.DeleteFunc(slices.Compact(values), func(s string) bool { return s == "" })
	if len(values) == 0 {
		return "unavailable"
	}
	return strings.Join(values, ", ")
}
