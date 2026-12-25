// Copyright (c) 2026 Hygon Information Technology Co., Ltd.
// SPDX-License-Identifier: Apache-2.0

// 对照查看 DCGM 日志级别与 API 返回的 error；模拟查询仅在子进程内注入。
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/golang/glog"

	"github.com/HYGON-AI/hcu-dcgm/v3/pkg/dcgm"
)

type options struct {
	scenario string
	device   int
	repeat   int
	timeout  time.Duration
	umc      bool
	child    bool
}

func main() {
	var opt options
	flag.StringVar(&opt.scenario, "scenario", "all", "all, unsupported, failure, success, mixed, or real")
	flag.IntVar(&opt.device, "device", 0, "physical device index")
	flag.IntVar(&opt.repeat, "repeat", 2, "number of calls per API (1..20)")
	flag.DurationVar(&opt.timeout, "timeout", 30*time.Second, "timeout per scenario")
	flag.BoolVar(&opt.umc, "umc", false, "also query UMCBandwidth in the real scenario")
	flag.BoolVar(&opt.child, "child", false, "internal subprocess flag")
	flag.Parse()
	if opt.device < 0 || opt.repeat < 1 || opt.repeat > 20 || opt.timeout <= 0 || flag.NArg() != 0 ||
		!validScenario(opt.scenario) || (opt.umc && opt.scenario != "real") {
		fmt.Fprintln(os.Stderr, "Invalid arguments; use -h for help. -umc requires -scenario real.")
		os.Exit(2)
	}
	if opt.child {
		_ = flag.Set("logtostderr", "true")
		code := runChild(opt)
		glog.Flush()
		os.Exit(code)
	}
	os.Exit(run(opt))
}

func validScenario(s string) bool {
	return s == "all" || s == "unsupported" || s == "failure" || s == "success" || s == "mixed" || s == "real"
}

func run(opt options) int {
	scenarios := []string{opt.scenario}
	if opt.scenario == "all" {
		scenarios = []string{"unsupported", "failure", "success", "mixed"}
	}
	executable, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	passed, failed, observed := 0, 0, 0
	for _, scenario := range scenarios {
		fmt.Printf("\n=== scenario=%s device=%d repeat=%d ===\n", scenario, opt.device, opt.repeat)
		ctx, cancel := context.WithTimeout(context.Background(), opt.timeout)
		args := []string{"-child", "-scenario=" + scenario, fmt.Sprintf("-device=%d", opt.device),
			fmt.Sprintf("-repeat=%d", opt.repeat), fmt.Sprintf("-umc=%t", opt.umc)}
		cmd := exec.CommandContext(ctx, executable, args...)
		// 不继承外部 LD_PRELOAD，确保真实模式和模拟模式不会混淆。
		for _, entry := range os.Environ() {
			if !strings.HasPrefix(entry, "LD_PRELOAD=") && !strings.HasPrefix(entry, "DCGM_UNSUPPORTED_DEMO_SCENARIO=") {
				cmd.Env = append(cmd.Env, entry)
			}
		}
		if scenario != "real" {
			library := os.Getenv("DCGM_UNSUPPORTED_DEMO_LIBRARY")
			if library == "" {
				cancel()
				fmt.Fprintln(os.Stderr, "Fixture library is missing; start this demo with run.sh.")
				return 1
			}
			cmd.Env = append(cmd.Env, "LD_PRELOAD="+library, "DCGM_UNSUPPORTED_DEMO_SCENARIO="+scenario)
		}
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		timedOut := ctx.Err() != nil
		cancel()
		fmt.Print(stdout.String())
		fmt.Print(stderr.String())
		info, warning, failure, legacy := countLogs(stderr.String())
		ok := err == nil
		if scenario == "unsupported" {
			ok = ok && failure == 0 && warning == 0 && legacy == 0 &&
				strings.Count(stderr.String(), "(RSMI)") >= opt.repeat && strings.Count(stderr.String(), "(DMI)") >= opt.repeat
			for _, line := range strings.Split(stdout.String()+stderr.String(), "\n") {
				lower := strings.ToLower(line)
				if strings.Contains(lower, "failed") || strings.Contains(lower, "detail=\"error ") ||
					strings.Contains(lower, "error getting") || strings.Contains(lower, "mig error:") {
					ok = false
					fmt.Printf("WORDING_CHECK: unexpected failure wording: %s\n", line)
				}
			}
		} else if scenario == "failure" {
			ok = ok && failure >= opt.repeat && legacy >= opt.repeat
		} else if scenario == "success" {
			ok = ok && failure == 0 && warning == 0 && legacy == 0
		}
		status := "PASS"
		if !ok {
			status = "FAIL"
			failed++
			fmt.Printf("SUBPROCESS error=%v timeout=%t\n", err, timedOut)
		} else if scenario == "real" {
			status = "OBSERVED"
			observed++
		} else {
			passed++
		}
		fmt.Printf("CHECK scenario=%s INFO=%d WARNING=%d ERROR=%d legacy_errors=%d result=%s\n", scenario, info, warning, failure, legacy, status)
	}
	fmt.Printf("\nSUMMARY PASS=%d FAIL=%d OBSERVED=%d\n", passed, failed, observed)
	if failed != 0 {
		return 1
	}
	return 0
}

func countLogs(text string) (info, warning, failure, legacy int) {
	for _, line := range strings.Split(text, "\n") {
		if len(line) > 1 && strings.ContainsRune("IWEF", rune(line[0])) && line[1] >= '0' && line[1] <= '9' {
			switch line[0] {
			case 'I':
				info++
			case 'W':
				warning++
			case 'E', 'F':
				failure++
			}
		} else if strings.Contains(line, "Error getting power profile presets:") {
			legacy++
		}
	}
	return
}

func runChild(opt options) (code int) {
	if opt.scenario == "real" {
		if err := dcgm.Init(); err != nil {
			fmt.Printf("INIT_FAILED detail=%q\n", err)
			return 1
		}
		defer func() {
			if err := dcgm.ShutDown(); err != nil {
				fmt.Printf("SHUTDOWN_FAILED detail=%q\n", err)
				code = 1
			}
		}()
	} else if os.Getenv("DCGM_UNSUPPORTED_DEMO_SCENARIO") != opt.scenario || os.Getenv("LD_PRELOAD") == "" {
		fmt.Println("FIXTURE_MISSING: refusing to query devices in a simulated scenario")
		return 1
	}
	for n := 1; n <= opt.repeat; n++ {
		if opt.scenario == "mixed" {
			results, err := dcgm.GetHyUMCStatus()
			report(n, "GetHyUMCStatus", len(results), err)
			if err == nil || !strings.HasPrefix(err.Error(), "some devices failed: ") || len(results) != 2 ||
				!strings.Contains(results[0].Err, "RSMI_STATUS_NOT_SUPPORTED") ||
				!strings.Contains(results[1].Err, "RSMI_STATUS_FILE_ERROR") {
				fmt.Println("RETURN_CHECK_FAILED: mixed errors must retain both device results and the failure summary")
				code = 1
			}
			continue
		}
		id, rsmiErr := dcgm.DevTypeID(opt.device)
		report(n, "DevTypeID", id, rsmiErr)
		info, dmiErr := dcgm.GetDeviceInfo(opt.device)
		report(n, "GetDeviceInfo", info.Name, dmiErr)
		profiles, profileErr := dcgm.ShowProfile([]int{opt.device})
		report(n, "ShowProfile", fmt.Sprintf("profiles=%d", len(profiles)), profileErr)
		if opt.scenario == "real" {
			if opt.umc {
				bw, err := dcgm.UMCBandwidth(opt.device, dcgm.MAX_UMC_CHAN_NUM, 10)
				report(n, "UMCBandwidth", fmt.Sprintf("channel0_read=%v channel0_write=%v", bw.ReadBW[0], bw.WriteBW[0]), err)
			}
			continue // 真机只记录实际结果，不要求每项功能都受支持。
		}
		wantError := opt.scenario != "success"
		if (rsmiErr != nil) != wantError || (dmiErr != nil) != wantError || profileErr != nil {
			fmt.Println("RETURN_CHECK_FAILED: unexpected error return")
			code = 1
		}
		if opt.scenario == "unsupported" && (rsmiErr == nil || dmiErr == nil ||
			!strings.Contains(rsmiErr.Error(), "RSMI_STATUS_NOT_SUPPORTED") || !strings.Contains(strings.ToLower(dmiErr.Error()), "not supported")) {
			fmt.Println("RETURN_CHECK_FAILED: original unsupported details were lost")
			code = 1
		}
		if opt.scenario == "failure" && (rsmiErr == nil || !strings.Contains(rsmiErr.Error(), "RSMI_STATUS_FILE_ERROR")) {
			fmt.Println("RETURN_CHECK_FAILED: ordinary RSMI error was lost")
			code = 1
		}
		wantProfiles := 0
		if !wantError {
			wantProfiles = 1
			if id != "6210" || info.Name != "fixture_model" {
				fmt.Println("RETURN_CHECK_FAILED: successful values changed")
				code = 1
			}
		}
		if len(profiles) != wantProfiles {
			fmt.Println("RETURN_CHECK_FAILED: unexpected ShowProfile results")
			code = 1
		}
		if !checkExtendedFixture(n, opt.scenario) {
			code = 1
		}
	}
	return
}

func checkExtendedFixture(call int, scenario string) bool {
	wantError := scenario != "success"
	ok := true
	check := func(api string, err error, nativeDetail string) {
		report(call, api, "-", err)
		if (err != nil) != wantError || (scenario == "unsupported" &&
			(err == nil || !strings.Contains(err.Error(), nativeDetail) || !isUnsupportedResult(err.Error()))) {
			fmt.Printf("RETURN_CHECK_FAILED: unexpected %s return\n", api)
			ok = false
		}
	}
	const rsmiUnsupported = "RSMI_STATUS_NOT_SUPPORTED"
	_, err := dcgm.DFBandwidth(0, dcgm.RSMI_DF_BW_TYPE_ALL)
	check("DFBandwidth", err, rsmiUnsupported)
	for _, device := range []int{0, 1} {
		_, err = dcgm.MemoryReservedPages(device)
		check(fmt.Sprintf("MemoryReservedPages(%d)", device), err, rsmiUnsupported)
	}
	_, err = dcgm.ProcessInfoByPid(123)
	check("ProcessInfoByPid", err, rsmiUnsupported)
	_, err = dcgm.ProcessHCUInfo()
	check("ProcessHCUInfo", err, rsmiUnsupported)
	_, _, err = dcgm.GetClocksByType(0, dcgm.RSMI_CLK_TYPE_SYS)
	check("GetClocksByType", err, rsmiUnsupported)
	_, _, err = dcgm.SystemMigMode()
	check("SystemMigMode", err, "NOT_SUPPORTED (code=")
	bw, err := dcgm.UMCBandwidth(0, dcgm.MAX_UMC_CHAN_NUM, 10)
	check("UMCBandwidth", err, rsmiUnsupported)
	results, err := dcgm.GetHyUMCStatus()
	check("GetHyUMCStatus", err, rsmiUnsupported)
	if len(results) != 2 || (!wantError && (bw.ReadBW[0] != 10 || results[0].Read != 10)) {
		fmt.Println("RETURN_CHECK_FAILED: unexpected UMC measurements")
		ok = false
	}
	_, err = dcgm.XHCLBandwidth(0, 0, 0, 10)
	report(call, "XHCLBandwidth", "-", err)
	if (err != nil) != (scenario == "failure") {
		fmt.Println("RETURN_CHECK_FAILED: XHCL return behavior changed")
		ok = false
	}
	_, err = dcgm.HyLinkStatusByHcuId(0)
	report(call, "HyLinkStatusByHcuId", "-", err)
	if (err != nil) != (scenario == "failure") {
		fmt.Println("RETURN_CHECK_FAILED: per-device XHCL summary behavior changed")
		ok = false
	}
	_, err = dcgm.GetHyLinkStatus()
	report(call, "GetHyLinkStatus", "-", err)
	if (err != nil) != (scenario == "failure") {
		fmt.Println("RETURN_CHECK_FAILED: multi-device XHCL summary behavior changed")
		ok = false
	}
	return ok
}

func isUnsupportedResult(detail string) bool {
	summary, _, _ := strings.Cut(detail, ":")
	return strings.HasSuffix(summary, " is not supported by the current device or driver") ||
		strings.HasPrefix(summary, "driver does not support ") ||
		summary == "UMC bandwidth queries unavailable" ||
		summary == "Process queries unavailable"
}

func report(call int, api string, value interface{}, err error) {
	detail := ""
	status := ""
	if err != nil {
		detail = err.Error()
		if isUnsupportedResult(detail) {
			status = " status=UNSUPPORTED"
		}
		value = "<unavailable>" // 查询失败时不把 Go 零值展示成有效测量值。
	}
	fmt.Printf("RESULT call=%d api=%s%s returned_error=%t detail=%q value=%v\n", call, api, status, err != nil, detail, value)
}
