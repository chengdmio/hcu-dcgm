// Copyright (c) 2026 Hygon Information Technology Co., Ltd.
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"fmt"
	"sync"
	"time"
)

// 一个query对应“某一张卡的一次DCGM查询”，不一定只产生一个指标。
// 例如一次PcieBw同时产生收、发、合计三个指标，不能拆成三次底层调用。
type query struct {
	Device  int
	API     string
	Slow    bool                               // 只有本次核对的四种独立慢查询为true；其他查询保持false。
	Metrics []string                           // 本轮实际启用的指标；未启用的同义指标不会导出。
	Run     func() (map[string]float64, error) // 返回自己拥有的结果，禁止直接写Exporter共享map。
}

type queryResult struct {
	Device int                `json:"device"`
	API    string             `json:"api"`
	MS     float64            `json:"ms"`
	Values map[string]float64 `json:"values,omitempty"`
	Error  string             `json:"error,omitempty"`
}

type measurement struct {
	Round      int                        `json:"round"`
	Mode       string                     `json:"mode"`
	TotalMS    float64                    `json:"total_ms"`
	OrdinaryMS float64                    `json:"ordinary_ms"`
	SlowMS     float64                    `json:"slow_ms"`
	Results    []queryResult              `json:"results"`
	Values     map[int]map[string]float64 `json:"values"`
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// collect对应“一整轮”的调度，而不是每张卡分别创建一个池。
// 调用前完成Init和枚举，调用后才允许Shutdown；workers由main校验为正数。
func collect(queries []query, parallel bool, workers int) measurement {
	m := measurement{Mode: "serial", Results: make([]queryResult, len(queries))}
	start := time.Now()
	run := func(i int) {
		q := queries[i]
		begin := time.Now()
		values, err := q.Run()
		r := queryResult{Device: q.Device, API: q.API, MS: ms(time.Since(begin))}
		if err != nil {
			// 失败保留卡号、API和底层错误；不能把失败数据当成成功的0。
			r.Error = fmt.Sprintf("device=%d api=%s: %v", q.Device, q.API, err)
		} else {
			r.Values = make(map[string]float64)
			for _, metric := range q.Metrics {
				if value, ok := values[metric]; ok {
					r.Values[metric] = value
				}
			}
		}
		// 每个任务只写预先分配好的独立槽位。worker不append切片、不写共享map。
		// i始终是原任务索引，结果不会因完成先后错配到另一张卡。
		m.Results[i] = r
	}
	if !parallel {
		// 对照组：普通/慢查询按原任务列表交错执行，一次只调用一个。
		for i, q := range queries {
			run(i)
			if q.Slow {
				m.SlowMS += m.Results[i].MS
			} else {
				m.OrdinaryMS += m.Results[i].MS
			}
		}
	} else {
		m.Mode = "slow-parallel"
		// 第一阶段：所有普通任务保持原相对顺序串行，包括扩展/全局/虚拟查询。
		// 接入Exporter时，其余既有查询也在这一阶段执行，不随卡数创建额外池。
		ordinaryStart := time.Now()
		var slowIndices []int
		for i, q := range queries {
			if q.Slow {
				slowIndices = append(slowIndices, i)
			} else {
				run(i)
			}
		}
		m.OrdinaryMS = ms(time.Since(ordinaryStart))
		// 第二阶段：所有卡的慢任务共用一个池。最多4个任务同时调用底层API；
		// 单个任务仍约1秒，只是等待窗口能够重叠。普通阶段与这里不重叠。
		slowStart := time.Now()
		jobs := make(chan int)
		var wg sync.WaitGroup
		for n := 0; n < workers && n < len(slowIndices); n++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					run(i) // 取出一个任务，执行完，再取下一个；不是为每个任务另开协程。
				}
			}()
		}
		for _, i := range slowIndices {
			jobs <- i
		}
		close(jobs)
		wg.Wait() // 等所有结果槽位写好，才进入下面的统一合并。
		m.SlowMS = ms(time.Since(slowStart))
	}
	// 第三阶段：只由调用collect的协程合并结果，之后再转换Prometheus指标。
	// 每个worker返回独立map不等于共享map可以并发写，合并必须等Wait后进行。
	m.Values = make(map[int]map[string]float64)
	for _, r := range m.Results {
		if r.Error != "" {
			continue
		}
		if m.Values[r.Device] == nil {
			m.Values[r.Device] = make(map[string]float64)
		}
		for metric, value := range r.Values {
			m.Values[r.Device][metric] = value
		}
	}
	m.TotalMS = ms(time.Since(start))
	return m
}
