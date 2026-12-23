#!/usr/bin/env bash
set -euo pipefail

case "${1:-}" in
  amd64)
    zip_arch=x64
    alpine_arch=x86_64
    elf_arch='Advanced Micro Devices X86-64'
    zip_sha=2b539cf067b2ad48e1baa5093dbaa8818b73542d1222a0ffde9dc5f2922ea62e
    bwrap_sha=e57f0f08f2a7310f5bdbdb9866a8f3dfee45f925c21440114ab2fc1a61bae31e
    ;;
  arm64)
    zip_arch=arm64
    alpine_arch=aarch64
    elf_arch=AArch64
    zip_sha=edcc408aacce77da5223728f2eceb5e9f6dc713b8a9df934ad21e2a7f7560627
    bwrap_sha=ca3759aa3ffc1c4ae1d97d31e90ff863bd007bf6c97dd15e83fec8b5636dcd86
    ;;
  *) printf '不支持的 Linux 架构：%s\n' "${1:-}" >&2; exit 1 ;;
esac

assets=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../backend/internal/server/archive-tools" && pwd)
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
cd "$work"

download() {
  curl --fail --silent --show-error --location --retry 3 --max-time 120 --output "$1" "$2"
  printf '%s  %s\n' "$3" "$1" | sha256sum --check --strict
}

download 7zip.tar.xz "https://github.com/ip7z/7zip/releases/download/26.06/7z2606-linux-$zip_arch.tar.xz" "$zip_sha"
download bwrap.apk "https://dl-cdn.alpinelinux.org/alpine/v3.23/main/$alpine_arch/bubblewrap-static-0.12.0-r0.apk" "$bwrap_sha"
download bubblewrap-license.txt https://raw.githubusercontent.com/containers/bubblewrap/v0.12.0/COPYING \
  dc626520dcd53a22f727af3ee42c770e56c97a64fe3adb063799d8ab032fe551

# 7zzs 是官方发行包中的静态版本。APK 由多个 gzip 成员组成。
tar -xJf 7zip.tar.xz 7zzs License.txt
gzip -dc bwrap.apk | tar --ignore-zeros -xf - usr/bin/bwrap.static
for binary in 7zzs usr/bin/bwrap.static; do
  LC_ALL=C readelf -h "$binary" | grep -F "$elf_arch"
  LC_ALL=C readelf -lW "$binary" > program-headers
  LC_ALL=C readelf -dW "$binary" > dynamic-section
  if grep -q 'INTERP' program-headers || grep -q '(NEEDED)' dynamic-section; then
    printf '归档工具必须为静态可执行文件：%s\n' "$binary" >&2
    exit 1
  fi
done

install -m 0755 7zzs "$assets/7zz"
install -m 0755 usr/bin/bwrap.static "$assets/bwrap"
install -m 0644 License.txt "$assets/7zip-license.txt"
install -m 0644 bubblewrap-license.txt "$assets/bubblewrap-license.txt"
