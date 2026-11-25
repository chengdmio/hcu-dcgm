// Copyright (c) 2026 Hygon Information Technology Co., Ltd.
// SPDX-License-Identifier: Apache-2.0

package deviceinfos_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/HYGON-AI/hcu-dcgm/v3/pkg/dcgm"
	"github.com/HYGON-AI/hcu-dcgm/v3/pkg/service/router"
)

// Exercise the public API and HTTP handler with native query fixtures. Preload
// only in a child process so the tests never initialize or query real devices.
func TestDeviceInfosNativeRegression(t *testing.T) {
	if os.Getenv("DCGM_DEVICEINFOS_TEST_CHILD") != "1" {
		library := filepath.Join(t.TempDir(), "deviceinfos_stub.so")
		build := exec.Command("gcc", "-shared", "-fPIC", "-Wall", "-Wextra", "-Werror",
			"-I../../../pkg/dcgm/include", "testdata/native_stub.c", "-o", library)
		if output, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build native fixture: %v\n%s", err, output)
		}
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		child := exec.CommandContext(ctx, executable, "-test.run=^TestDeviceInfosNativeRegression$", "-test.v")
		child.Env = append(os.Environ(), "LD_PRELOAD="+library, "DCGM_DEVICEINFOS_TEST_CHILD=1")
		output, err := child.CombinedOutput()
		t.Logf("native fixture regression:\n%s", output)
		if err != nil {
			t.Fatalf("regression subprocess: %v", err)
		}
		return
	}

	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name      string
		failIndex int
		zeroIndex int
	}{
		{"first_device_failure", 0, -1},
		{"later_device_failure", 1, -1},
		{"success", -1, -1},
		{"successful_zero_is_not_an_error", -1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DCGM_DEVICEINFOS_FAIL_INDEX", strconv.Itoa(tc.failIndex))
			t.Setenv("DCGM_DEVICEINFOS_ZERO_INDEX", strconv.Itoa(tc.zeroIndex))
			infos, err := dcgm.DeviceInfos()
			if tc.failIndex >= 0 {
				if err == nil {
					t.Fatalf("device %d query failed, but DeviceInfos returned success: %+v", tc.failIndex, infos)
				}
				if infos != nil {
					t.Fatalf("failed enumeration leaked partial/zero-valued results: %+v", infos)
				}
				if !strings.Contains(err.Error(), fmt.Sprintf("device %d", tc.failIndex)) {
					t.Fatalf("error lacks failing device index: %v", err)
				}
				_, cause := dcgm.GetDeviceInfo(tc.failIndex)
				if unwrapped := errors.Unwrap(err); cause == nil || unwrapped == nil || unwrapped.Error() != cause.Error() {
					t.Fatalf("DMI error not preserved: got %v, cause %v", err, cause)
				}
			} else {
				if err != nil || len(infos) != 2 {
					t.Fatalf("DeviceInfos = %+v, %v; want two devices", infos, err)
				}
				for i, info := range infos {
					wantCU, wantMemory := float64(120), float64(68702699520)
					if i == tc.zeroIndex {
						wantCU, wantMemory = 0, 0
					}
					if info.DvInd != i || info.ComputeUnit != wantCU || info.MemoryTotal != wantMemory {
						t.Errorf("device %d = %+v; want CU=%v memory=%v", i, info, wantCU, wantMemory)
					}
				}
			}

			// A direct caller must expose failure rather than HTTP 200 with zeros.
			handler := gin.New()
			handler.GET("/DeviceInfos", router.DeviceInfos)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/DeviceInfos", nil))
			if tc.failIndex >= 0 {
				var body struct {
					Error string `json:"error"`
				}
				if decodeErr := json.Unmarshal(response.Body.Bytes(), &body); decodeErr != nil {
					t.Fatal(decodeErr)
				}
				if response.Code != http.StatusInternalServerError || body.Error != err.Error() {
					t.Fatalf("HTTP response = %d %s; want 500 with API error", response.Code, response.Body)
				}
			} else if response.Code != http.StatusOK {
				t.Fatalf("HTTP response = %d %s; want 200", response.Code, response.Body)
			}
		})
	}
}
