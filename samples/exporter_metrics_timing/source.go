// Copyright (c) 2026 Hygon Information Technology Co., Ltd.
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

//go:embed exporter-source.json
var sourceJSON []byte

var snapshot = func() struct {
	Hashes  map[string]string `json:"source_sha256"`
	Metrics []string          `json:"metrics_high_order"`
} {
	var s struct {
		Hashes  map[string]string `json:"source_sha256"`
		Metrics []string          `json:"metrics_high_order"`
	}
	if err := json.Unmarshal(sourceJSON, &s); err != nil {
		panic(err)
	}
	return s
}()

func fileHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func checkSource(root string) error {
	for path, want := range snapshot.Hashes {
		got, err := fileHash(filepath.Join(root, path))
		if err != nil {
			return fmt.Errorf("Exporter source %s: %w", path, err)
		}
		if got != want {
			return fmt.Errorf("Exporter source changed: %s; review workload and snapshot before measuring", path)
		}
	}
	return nil
}

func libraryHashes() map[string]string {
	result := make(map[string]string)
	maps, _ := os.ReadFile("/proc/self/maps")
	for _, line := range strings.Split(string(maps), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		path := fields[5]
		if strings.Contains(path, "librocm_smi64.so") || strings.Contains(path, "libhydmi.so") {
			if _, ok := result[path]; !ok {
				if digest, err := fileHash(path); err == nil {
					result[path] = digest
				}
			}
		}
	}
	return result
}

// Exporter high iterates metricsLevelLow, MediumExtra, HighExtra before extras.
func orderByMetric(tasks []task) {
	rank := make(map[string]int)
	for i, name := range snapshot.Metrics {
		rank[name] = i
	}
	sort.SliceStable(tasks, func(i, j int) bool {
		return rank[tasks[i].Metrics[0]] < rank[tasks[j].Metrics[0]]
	})
}
