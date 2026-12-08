#!/usr/bin/env bash
set -euo pipefail

REPOSITORY="wifi504/easy-deploy"
BETA_BASE="https://github.com/${REPOSITORY}/releases/download/beta"
BINARY_PATH="/usr/local/bin/easy-deploy"
UNIT_PATH="/etc/systemd/system/easy-deploy.service"
UNIT_MARKER="# Managed by easy-deploy"

fail() {
    printf '错误：%s\n' "$*" >&2
    return 1
}

as_root() {
    if [[ $(id -u) -eq 0 ]]; then
        "$@"
    else
        sudo "$@"
    fi
}

confirm_action() {
    local answer
    if ! read -r -p "即将开始${1}：y/n? " answer </dev/tty; then
        fail "需要交互终端确认，未执行任何更改。"
        return 1
    fi
    [[ "$answer" == y || "$answer" == Y ]]
}

registered_binary() {
    local command
    command=$(systemctl show easy-deploy.service --property=ExecStart --value 2>/dev/null || true)
    printf '%s\n' "$command" | sed -n 's/.*path=\([^;]*\) ;.*/\1/p'
}

current_version() {
    local executable="$1"
    if [[ -x "$executable" ]]; then
        "$executable" version 2>/dev/null || printf '未知\n'
    else
        printf '未知（注册的二进制不可访问）\n'
    fi
}

download_beta() {
    local directory="$1"
    local architecture="$2"
    local asset="easy-deploy_linux_${architecture}"
    curl --fail --silent --show-error --location --retry 3 "${BETA_BASE}/${asset}" --output "${directory}/${asset}" || return 1
    curl --fail --silent --show-error --location --retry 3 "${BETA_BASE}/checksums.txt" --output "${directory}/checksums.txt" || return 1
    local expected
    expected=$(awk -v name="$asset" '$2 == name { print $1 }' "${directory}/checksums.txt")
    if [[ ! "$expected" =~ ^[a-f0-9]{64}$ ]]; then
        fail "Release 中没有匹配的 SHA256 校验值"
        return 1
    fi
    printf '%s  %s\n' "$expected" "$asset" > "${directory}/selected-checksum.txt"
    (cd "$directory" && sha256sum --check selected-checksum.txt) || return 1
    chmod 0755 "${directory}/${asset}"
}

perform_install() (
    local architecture="$1"
    local expected_version="$2"
    local temporary
    temporary=$(mktemp -d)
    trap 'rm -rf -- "$temporary"' EXIT
    download_beta "$temporary" "$architecture" || return 1
    local candidate="${temporary}/easy-deploy_linux_${architecture}"
    local candidate_version
    candidate_version=$("$candidate" version) || return 1
    if [[ "$candidate_version" != "$expected_version" ]]; then
        fail "下载期间 beta 已更新，请重新运行脚本"
        return 1
    fi
    as_root install -d -m 0755 "$(dirname "$BINARY_PATH")" || return 1
    as_root install -m 0755 "$candidate" "$BINARY_PATH" || return 1
    if ! as_root "$BINARY_PATH" install; then
        fail "二进制已下载，但 service 注册或启动失败，请修正权限后执行 install 重试。"
        return 1
    fi
)

perform_uninstall() {
    local executable="$1"
    if [[ -x "$executable" ]]; then
        as_root "$executable" uninstall || return 1
    else
        as_root systemctl disable --now easy-deploy.service || return 1
        as_root rm -f -- "$UNIT_PATH" || return 1
        as_root systemctl daemon-reload || return 1
    fi
    printf '已取消 service 注册。二进制和 ~/.easy-deploy/ 数据保留。\n'
}

require_systemd() {
    [[ $(uname -s) == Linux ]] || { fail "仅支持 Linux"; return 1; }
    command -v systemctl >/dev/null || { fail "需要 systemd/systemctl"; return 1; }
    [[ -d /run/systemd/system ]] || { fail "当前系统没有运行 systemd"; return 1; }
}

main() {
    require_systemd || return 1
    local architecture
    case $(uname -m) in
        x86_64 | amd64) architecture=amd64 ;;
        aarch64 | arm64) architecture=arm64 ;;
        *) fail "仅提供 Linux amd64/arm64 二进制"; return 1 ;;
    esac
    local executable="$BINARY_PATH"
    if [[ -f "$UNIT_PATH" ]]; then
        if [[ $(head -n 1 "$UNIT_PATH") != "$UNIT_MARKER" ]]; then
            fail "同名 service 不属于 easy-deploy，拒绝修改"
            return 1
        fi
        local registered
        registered=$(registered_binary)
        [[ -z "$registered" ]] || executable="$registered"
        printf '当前状态：已安装 easy-deploy\n当前版本：%s\n' "$(current_version "$executable")"
        printf '服务状态：%s\n' "$(systemctl is-active easy-deploy.service 2>/dev/null || true)"
        printf '下一步：停止并取消 service 注册，保留二进制和数据。\n'
        if confirm_action "卸载"; then
            if [[ $(id -u) -ne 0 ]]; then
                command -v sudo >/dev/null || { fail "请以 root 运行，或安装 sudo"; return 1; }
            fi
            perform_uninstall "$executable" || return 1
        else
            printf '已取消。\n'
        fi
        return
    fi
    command -v curl >/dev/null || { fail "需要 curl"; return 1; }
    command -v sha256sum >/dev/null || { fail "需要 sha256sum"; return 1; }
    local version
    version=$(curl --fail --silent --show-error --location --retry 3 "${BETA_BASE}/version.txt") || return 1
    if [[ ! "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+-beta\.[0-9]+$ ]]; then
        fail "最新 beta Release 版本信息无效"
        return 1
    fi
    printf '当前状态：未注册 easy-deploy service\n'
    if [[ -x "$BINARY_PATH" ]]; then
        printf '本机保留的二进制版本：%s\n' "$(current_version "$BINARY_PATH")"
    else
        printf '当前版本：未安装\n'
    fi
    printf '目标版本：%s（Linux %s）\n' "$version" "$architecture"
    printf '下一步：下载并校验 beta，安装到 %s，注册并启动 systemd service。\n' "$BINARY_PATH"
    if confirm_action "安装"; then
        if [[ $(id -u) -ne 0 ]]; then
            command -v sudo >/dev/null || { fail "请以 root 运行，或安装 sudo"; return 1; }
        fi
        perform_install "$architecture" "$version"
    else
        printf '已取消。\n'
    fi
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
    main "$@"
fi
