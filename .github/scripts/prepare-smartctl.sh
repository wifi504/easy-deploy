#!/usr/bin/env bash
set -euo pipefail
case "${1:-}" in
  amd64) compiler=x86_64-linux-gnu; machine='Advanced Micro Devices X86-64' ;;
  arm64) compiler=aarch64-linux-gnu; machine='AArch64' ;;
  *) exit 1 ;;
esac
assets=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../backend/internal/server/archive-tools" && pwd)
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
cd "$work"
curl --fail --silent --show-error --location --retry 3 --max-time 120 -o source.tar.gz https://downloads.sourceforge.net/project/smartmontools/smartmontools/7.5/smartmontools-7.5.tar.gz
echo '690b83ca331378da9ea0d9d61008c4b22dde391387b9bbad7f29387f2595f76e  source.tar.gz' | sha256sum --check --strict
tar -xzf source.tar.gz
cd smartmontools-7.5
./configure --host="$compiler" CC="$compiler-gcc" CXX="$compiler-g++" LDFLAGS=-static --without-libsystemd
make -j2 smartctl
"$compiler-strip" smartctl
LC_ALL=C readelf -h smartctl | grep -F "$machine"
LC_ALL=C readelf -lW smartctl > segments
LC_ALL=C readelf -dW smartctl > dynamic
if grep -q INTERP segments || grep -q NEEDED dynamic; then exit 1; fi
install -m 0755 smartctl "$assets/smartctl"
