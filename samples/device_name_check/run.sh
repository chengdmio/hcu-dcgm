#!/usr/bin/env bash
set -euo pipefail

# 必须是真正挂载的共享盘；缓存、编译中间文件和产物均写入共享目录。
if [[ "$(findmnt -n -T /public -o TARGET)" != /public ]]; then
    echo '/public 共享挂载缺失，停止构建。' >&2
    exit 1
fi
repo_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
node_name="$(hostname)"
export GOCACHE="/public/chengdm/.cache/$node_name/dcgm-go-build"
export GOMODCACHE="/public/chengdm/.cache/$node_name/go-mod"
export TMPDIR="/public/chengdm/.tmp/$node_name/dcgm-device-name-check"
export GOTMPDIR="$TMPDIR"
export CGO_ENABLED=1
mkdir -p "$GOCACHE" "$GOMODCACHE" "$TMPDIR"
cd "$repo_dir"
go build -o "$TMPDIR/device-name-check" ./samples/device_name_check
if [[ -n "${DCGM_NAMECHECK_FIXTURE_NAME:-}" ]]; then
    gcc -shared -fPIC -Wall -Wextra -Werror -I pkg/dcgm/include \
        samples/device_name_check/testdata/name_override.c -ldl -o "$TMPDIR/name_override.so"
    export LD_PRELOAD="$TMPDIR/name_override.so${LD_PRELOAD:+:$LD_PRELOAD}"
fi
cd "$TMPDIR"
ulimit -c 0
exec "$TMPDIR/device-name-check" "$@"
