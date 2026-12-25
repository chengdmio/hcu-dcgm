// Copyright (c) 2026 Hygon Information Technology Co., Ltd.
// SPDX-License-Identifier: Apache-2.0
package main

import "time"

// Only these four independent calls request/perform about a one-second sample
// in the reviewed Exporter. CU/Wave aliases share these tasks; UMC/XHCL use 10ms.
func slowQuery(t task) bool {
	switch t.API {
	case "PcieBw", "HCUSampledUsage", "HCUCUSampledUsage", "HCUWaveSampledUsage":
		return true
	}
	return false
}

// Ordinary queries run in their original relative order, before the slow pool.
// The two phases never overlap. Restore the original result order for comparison.
func collectSlowParallel(tasks []task, workers int) ([]result, time.Duration, time.Duration) {
	var slow, other []task
	var slowIndices, otherIndices []int
	for i, t := range tasks {
		if slowQuery(t) {
			slow = append(slow, t)
			slowIndices = append(slowIndices, i)
		} else {
			other = append(other, t)
			otherIndices = append(otherIndices, i)
		}
	}
	otherResults, otherElapsed := collect(other, 1)
	slowResults, slowElapsed := collect(slow, workers)
	results := make([]result, len(tasks))
	for i, r := range otherResults {
		results[otherIndices[i]] = r
	}
	for i, r := range slowResults {
		results[slowIndices[i]] = r
	}
	return results, slowElapsed, otherElapsed
}
