#!/usr/bin/env bash
set -euo pipefail

SOURCE_ROOT=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)
source "${SOURCE_ROOT}/install.sh"
test_directory=$(mktemp -d)
trap 'rm -rf -- "$test_directory"' EXIT
UNIT_PATH="${test_directory}/easy-deploy.service"
BINARY_PATH="${test_directory}/easy-deploy"
actions="${test_directory}/actions"

require_systemd() { return 0; }
uname() { printf 'x86_64\n'; }
id() { printf '0\n'; }
confirm_action() { [[ "$answer" == y ]]; }
registered_binary() { printf '%s\n' "$BINARY_PATH"; }
systemctl() { printf 'active\n'; }
perform_install() { printf 'install %s %s\n' "$1" "$2" >> "$actions"; }
perform_uninstall() { printf 'uninstall %s\n' "$1" >> "$actions"; }
curl() { printf '0.1.0-beta.12\n'; }

answer=n
main > "${test_directory}/status"
test ! -f "$actions"
grep -q '未注册' "${test_directory}/status"
grep -q '0.1.0-beta.12' "${test_directory}/status"

answer=y
main > "${test_directory}/status"
grep -q '^install amd64 0.1.0-beta.12$' "$actions"

printf '%s\n' "$UNIT_MARKER" > "$UNIT_PATH"
printf '#!/usr/bin/env bash\nprintf "0.1.0-beta.2\\n"\n' > "$BINARY_PATH"
chmod 0755 "$BINARY_PATH"
answer=n
main > "${test_directory}/status"
test "$(wc -l < "$actions")" -eq 1
grep -q '已安装' "${test_directory}/status"
grep -q '0.1.0-beta.2' "${test_directory}/status"

answer=y
main > "${test_directory}/status"
grep -q '^uninstall ' "$actions"

printf 'unrelated service\n' > "$UNIT_PATH"
if main > /dev/null 2>&1; then
    printf 'ERROR: unrelated service was accepted\n' >&2
    exit 1
fi
test "$(wc -l < "$actions")" -eq 2

curl() {
    local url='' output=''
    while [[ $# -gt 0 ]]; do
        case "$1" in
            https:*) url="$1" ;;
            --output) shift; output="$1" ;;
        esac
        shift
    done
    if [[ "$url" == */checksums.txt ]]; then
        printf '%s  easy-deploy_linux_amd64\n' "$checksum" > "$output"
    else
        printf 'fixture binary\n' > "$output"
    fi
}
checksum=$(printf 'fixture binary\n' | sha256sum | awk '{print $1}')
mkdir "${test_directory}/good" "${test_directory}/bad"
download_beta "${test_directory}/good" amd64 > /dev/null
test -x "${test_directory}/good/easy-deploy_linux_amd64"
checksum=$(printf '%064d' 0)
if download_beta "${test_directory}/bad" amd64 > /dev/null 2>&1; then
    printf 'ERROR: checksum mismatch was accepted\n' >&2
    exit 1
fi
test ! -x "${test_directory}/bad/easy-deploy_linux_amd64"
printf 'Installer tests passed: status, consent, install/uninstall dispatch, foreign unit refusal, and checksum validation.\n'
