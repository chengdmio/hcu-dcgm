#!/usr/bin/env bash
set -euo pipefail

# 缓存、临时文件和产物均放共享盘；不修改本机驱动库。
mount_type="$(findmnt -n -T /public -o FSTYPE)"
if [[ "$(findmnt -n -T /public -o TARGET)" != /public ]] ||
   [[ "$mount_type" != nfs && "$mount_type" != nfs4 ]]; then
    echo '/public NFS 共享挂载缺失，停止构建。' >&2
    exit 1
fi
repo_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
node_name="$(hostname)"
artifact_dir="/public/chengdm/.tmp/$node_name/dcgm-unsupported-logging"
export GOCACHE="/public/chengdm/.cache/$node_name/dcgm-go-build"
export GOMODCACHE="${GOMODCACHE:-/public/chengdm/.cache/$node_name/go-mod}"
export TMPDIR="$artifact_dir/tmp"
export GOTMPDIR="$TMPDIR"
export CGO_ENABLED=1
export GOPROXY="${GOPROXY:-off}"
mkdir -p "$GOCACHE" "$GOMODCACHE" "$TMPDIR"
cd "$repo_dir"
go build -mod=readonly -o "$artifact_dir/unsupported-logging" ./samples/unsupported_logging
fixture_tmp="$(mktemp "$artifact_dir/native.XXXXXX.so")"
trap 'rm -f -- "$fixture_tmp"' EXIT
gcc -shared -fPIC -Wall -Wextra -Werror -I pkg/dcgm/include \
    samples/unsupported_logging/testdata/native_stub.c -o "$fixture_tmp"
mv -- "$fixture_tmp" "$artifact_dir/native_stub.so"
export DCGM_UNSUPPORTED_DEMO_LIBRARY="$artifact_dir/native_stub.so"
cd "$artifact_dir"
ulimit -c 0
exec "$artifact_dir/unsupported-logging" "$@"
