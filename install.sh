#!/usr/bin/env bash
set -euo pipefail
umask 077

repo=wifi504/easy-deploy
release_source=${EASY_DEPLOY_SOURCE:-github}
github_proxy=${EASY_DEPLOY_GITHUB_PROXY:-}
binary=/usr/local/bin/easy-deploy
service=easy-deploy.service
unit=/etc/systemd/system/$service
data_dir=/root/.easy-deploy
config_file=$data_dir/config.yaml
marker='# 由 Easy Deploy 安装向导管理'
transaction_dir=/usr/local/bin/.easy-deploy-transaction
work_dir=
staged=
transaction_active=0
download_pids=()

fail() { printf '错误：%s\n' "$*" >&2; exit 1; }

clear_web_cache() {
    [[ ! -L $data_dir ]] || return 1
    rm -rf -- "$data_dir/web"
}

github_url() {
    if [[ -n $github_proxy ]]; then
        printf '%s/%s\n' "${github_proxy%/}" "$1"
    else
        printf '%s\n' "$1"
    fi
}

cleanup() {
    local status=$? pid
    trap '' INT TERM HUP
    for pid in "${download_pids[@]}"; do kill "$pid" 2>/dev/null || true; done
    for pid in "${download_pids[@]}"; do wait "$pid" 2>/dev/null || true; done
    if [[ -n $staged ]]; then rm -f -- "$staged"; staged=; fi
    if (( transaction_active )); then
        if recover_transaction; then
            printf '已撤销未完成的程序和服务变更，运行数据保留。\n' >&2
        else
            printf '无法自动恢复，请核对事务目录：%s\n' "$transaction_dir" >&2
            status=1
        fi
    fi
    if [[ -n $staged ]]; then rm -f -- "$staged"; fi
    if [[ -n $work_dir ]]; then rm -rf -- "$work_dir"; fi
    exit "$status"
}

begin_transaction() {
    local state=$1 write_config=${2:-0}
    mkdir -- "$transaction_dir" || return 1
    transaction_active=1
    if [[ $state == update-* ]]; then
        install -m 0755 -- "$binary" "$transaction_dir/previous" || return 1
    fi
    if [[ $write_config == 1 ]]; then
        if [[ -f $config_file ]]; then
            cp -p -- "$config_file" "$transaction_dir/config.previous" || return 1
        fi
        : > "$transaction_dir/restore-config" || return 1
    fi
    printf '%s\n' "$state" > "$transaction_dir/pending.new" || return 1
    mv -fT -- "$transaction_dir/pending.new" "$transaction_dir/pending" || return 1
    sync
}

finish_transaction() {
    sync || return 1
    rm -f -- "$transaction_dir/pending" || return 1
    sync || return 1
    transaction_active=0
    rm -f -- "$transaction_dir/previous" "$transaction_dir/pending.new" \
        "$transaction_dir/config.previous" "$transaction_dir/restore-config" && rmdir -- "$transaction_dir"
}

recover_transaction() {
    local state
    if [[ ! -e $transaction_dir && ! -L $transaction_dir ]]; then return 0; fi
    [[ -d $transaction_dir && ! -L $transaction_dir ]] || return 1
    if [[ ! -f $transaction_dir/pending ]]; then finish_transaction; return; fi
    read -r state < "$transaction_dir/pending" || return 1
    case $state in
        install)
            if [[ -f $unit ]]; then
                systemctl daemon-reload && systemctl disable --now "$service" || return 1
            fi
            clear_web_cache || return 1
            rm -f -- "$unit" "$binary" && systemctl daemon-reload || return 1
            if [[ -f $transaction_dir/restore-config ]]; then
                if [[ -f $transaction_dir/config.previous ]]; then
                    write_install_config "$transaction_dir/config.previous" || return 1
                else
                    rm -f -- "$config_file" || return 1
                fi
            fi ;;
        update-active|update-inactive)
            [[ -f $transaction_dir/previous ]] || return 1
            systemctl stop "$service" && clear_web_cache && replace_binary "$transaction_dir/previous" || return 1
            if [[ $state == update-active ]]; then
                systemctl reset-failed "$service" >/dev/null 2>&1 || true
                systemctl start "$service" && systemctl is-active --quiet "$service" || return 1
            fi ;;
        *) return 1 ;;
    esac
    finish_transaction
}

confirm() {
    local answer
    printf '%s [y/N] ' "$1"
    read -r answer </dev/tty && [[ $answer == [yY] ]]
}

display_width() { printf '%s\n' "$1" | wc -L; }

clear_screen() {
    if [[ -t 1 && ${TERM:-} != dumb ]]; then
        printf '\033[H\033[2J'
    fi
}

box() {
    local title=$1 row line char title_width row_width width columns terminal_size divider
    local padding i
    shift
    terminal_size=$(stty size </dev/tty 2>/dev/null) || terminal_size='0 80'
    columns=${terminal_size##* }
    [[ $columns =~ ^[1-9][0-9]*$ ]] || columns=80
    title_width=$(display_width "$title")
    width=$((title_width + 2))
    for row in "$@"; do
        row_width=$(display_width "$row")
        if (( row_width > width )); then width=$row_width; fi
    done
    if (( width > 76 )); then width=76; fi
    if (( width > columns - 4 && columns > title_width + 5 )); then width=$((columns - 4)); fi
    printf -v divider '%*s' "$((width + 2))" ''
    divider=${divider// /─}
    clear_screen
    printf '╭─ %s %s╮\n' "$title" "${divider:0:width-title_width-1}"
    for row in "$@"; do
        row=${row//[[:cntrl:]]/ }
        row_width=$(display_width "$row")
        if (( row_width > width )); then
            line=''
            row_width=0
            for ((i=0; i<${#row}; i++)); do
                char=${row:i:1}
                padding=$(display_width "$char")
                if (( row_width + padding > width )); then
                    printf '│ %s%*s │\n' "$line" "$((width - row_width))" ''
                    line=''
                    row_width=0
                fi
                line+=$char
                row_width=$((row_width + padding))
            done
            row=$line
        fi
        printf '│ %s%*s │\n' "$row" "$((width - row_width))" ''
    done
    printf '╰%s╯\n' "$divider"
}

valid_version() {
    local value=$1 pre id
    local pattern='^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-([0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*))?(\+([0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*))?$'
    local -a identifiers
    [[ $value =~ $pattern ]] || return 1
    pre=${BASH_REMATCH[5]}
    if [[ -z $pre ]]; then return 0; fi
    IFS=. read -r -a identifiers <<< "$pre"
    for id in "${identifiers[@]}"; do
        if [[ $id =~ ^0[0-9]+$ ]]; then return 1; fi
    done
}

read_version() {
    local version
    version=$(timeout 5s "$1" version 2>/dev/null 9>&-) || return 1
    [[ $version == DEV ]] || valid_version "$version" || return 1
    printf '%s\n' "$version"
}

scan() {
    local fragment summary port=5200 count='0' data_state='不存在' port_state
    installed=0
    current='未知'
    fragment=$(systemctl show -p FragmentPath --value "$service") || fail '无法查询 systemd。'
    if [[ -e $unit || -L $unit || -n $fragment ]]; then
        [[ $fragment == "$unit" && -f $unit && ! -L $unit ]] || fail "已有其他位置的 $service，请先核对。"
        grep -Fxq -- "$marker" "$unit" || fail "已有非本向导管理的 $service，请先核对。"
        installed=1
    fi
    if [[ -e $binary || -L $binary ]]; then
        [[ ! -L $binary && -f $binary && $installed == 1 ]] || fail "发现孤立或非普通文件 $binary，请先核对。"
        current=$(read_version "$binary") || current='未知'
    elif [[ $installed == 1 ]]; then
        fail "已注册 $service，但缺少 $binary，请先核对。"
    else
        current='无'
    fi
    service_state=$(systemctl is-active "$service" || true)
    if [[ -d $data_dir ]]; then data_state='存在'; fi
    if [[ -e $config_file || -L $config_file ]]; then
        count='安装时读取'
        if [[ $installed == 1 ]]; then
            if summary=$(inspect_config "$binary"); then
                read -r port count <<< "$summary"
            else
                count='读取失败'
            fi
        fi
    fi
    port_state='空闲'
    if ! port_available "$port"; then port_state='已占用'; fi
    local install_state='未安装'
    if [[ $installed == 1 ]]; then install_state='已安装'; fi
    box 'Easy Deploy 安装向导' "安装状态：$install_state" "当前版本：$current" \
        "服务状态：${service_state:-未知}" "端口 $port：$port_state" \
        "程序路径：$binary" '运行用户：root' "数据目录：$data_dir（$data_state）" "用户配置项：$count"
}

inspect_config() {
    local result
    result=$(HOME=/root timeout 5s "$1" installer inspect-config 9>&-) || return 1
    [[ $result =~ ^[0-9]{1,5}\ [0-9]+$ ]] || return 1
    printf '%s\n' "$result"
}

port_available() {
    local listening
    listening=$(ss -H -ltn "sport = :$1") || fail '无法检查 TCP 监听端口。'
    [[ -z $listening ]]
}

choose_port() {
    local requested config_count=$1 back can_keep
    while :; do
        can_keep=0
        if port_available "$install_port"; then
            can_keep=1
            back='返回端口确认'
            box '配置监听端口' "用户配置项：$config_count" "当前端口：$install_port（可用）"
            confirm '更改监听端口？' || return 0
        else
            back='返回安装来源'
            box '配置监听端口' "用户配置项：$config_count" "当前端口：$install_port（已占用）"
            printf '请选择其他端口。\n'
        fi
        while :; do
            printf '请输入端口（1–65535，q %s）：' "$back"
            read -r requested </dev/tty || return 1
            if [[ $requested == [qQ] ]]; then
                if (( ! can_keep )); then return 2; fi
                break
            fi
            if [[ ! $requested =~ ^[1-9][0-9]{0,4}$ ]] || (( requested > 65535 )); then
                printf '端口必须是 1 到 65535 之间的整数。\n'
            elif port_available "$requested"; then
                install_port=$requested
                return 0
            else
                printf '端口 %s 已占用。\n' "$requested"
            fi
        done
    done
}

write_install_config() {
    [[ ! -L $data_dir && ! -L $config_file ]] || return 1
    mkdir -p -- "$data_dir" || return 1
    staged=$(mktemp "$data_dir/.config.yaml.XXXXXX") || return 1
    install -m 0600 -- "$1" "$staged" && mv -fT -- "$staged" "$config_file" || return 1
    staged=
}

# 只读取发布元数据和附件名称，排除旧版归档及缺少当前架构制品的发布。
release_tag() {
    awk -v channel="$1" -v source="$release_source" -v binary_asset="easy-deploy_linux_$arch" '
        function consume(token) {
            if (depth == 0 && !started) {
                started = 1
                release_depth = channel == "specific" ? 1 : 2
                if (token != (release_depth == 2 ? "[" : "{")) exit 1
            }
            if (token == "{" || token == "[") {
                depth++
                if (token == "{" && depth == release_depth) {
                    tag = draft = prerelease = field = ""
                    has_binary = has_checksums = 0
                }
                if (token == "[" && depth == release_depth + 1 && field == "\"assets\"") asset_depth = depth
                if (token == "{" && asset_depth && depth == asset_depth + 1) asset_field = ""
            } else if (token == "}" || token == "]") {
                if (token == "}" && depth == release_depth) {
                    count++
                    if (tag != "" && (draft == "false" || (source == "gitee" && draft == "")) && has_binary && has_checksums &&
                        (channel == "specific" || (channel == "stable" && prerelease == "false") ||
                         (channel == "beta" && prerelease == "true" && tag ~ /-beta([.+-]|[0-9]|$)/))) {
                        print tag
                    }
                }
                if (token == "]" && depth == asset_depth) asset_depth = 0
                depth--
            } else if (asset_depth && depth == asset_depth + 1) {
                if (token == ",") asset_field = ""
                else if (asset_field == "" && token ~ /^"/) asset_field = token
                else if (asset_field == "\"name\"" && token ~ /^"/) {
                    name = substr(token, 2, length(token)-2)
                    if (name == binary_asset) has_binary = 1
                    if (name == "SHA256SUMS") has_checksums = 1
                }
            } else if (depth == release_depth) {
                if (token == ",") field = ""
                else if (field == "" && token ~ /^"/) field = token
                else if (field == "\"tag_name\"" && token ~ /^"/) tag = substr(token, 2, length(token)-2)
                else if (field == "\"draft\"" && token ~ /^(true|false)$/) draft = token
                else if (field == "\"prerelease\"" && token ~ /^(true|false)$/) prerelease = token
            }
        }
        {
            rest = $0
            while (length(rest)) {
                if (match(rest, /^[[:space:]]+/)) rest = substr(rest, RLENGTH+1)
                else if (match(rest, /^("([^"\\]|\\.)*"|[][{},:]|true|false|null|-?[0-9][0-9.eE+-]*)/)) {
                    token = substr(rest, 1, RLENGTH)
                    rest = substr(rest, RLENGTH+1)
                    consume(token)
                } else exit 1
            }
        }
        END {
            if (!started || depth != 0) exit 1
            if (channel != "specific" && count == 100) print "next-page"
        }
    '
}

find_release() {
    local channel=$1 requested=${2:-} page=1 tags tag best='' more status
    local api
    if [[ $release_source == gitee ]]; then
        api="https://gitee.com/api/v5/repos/$repo/releases"
    else
        api=$(github_url "https://api.github.com/repos/$repo/releases")
    fi
    case $channel in
        specific)
            status=$(curl -sSL --retry 3 --retry-delay 1 --max-time 30 -w '%{http_code}' \
                -o "$work_dir/releases.json" "$api/tags/$requested") || return 1
            [[ $status != 404 ]] || return 2
            [[ $status == 200 ]] || return 1
            if [[ $release_source == gitee && $(< "$work_dir/releases.json") =~ ^[[:space:]]*null[[:space:]]*$ ]]; then
                return 2
            fi
            tags=$(release_tag specific < "$work_dir/releases.json") || return 1
            [[ $tags == "$requested" ]] || return 2
            printf '%s\n' "$tags" ;;
        stable|beta)
            while :; do
                curl -fsSL --retry 3 --retry-delay 1 --max-time 30 -o "$work_dir/releases.json" "$api?per_page=100&page=$page" || return 1
                tags=$(release_tag "$channel" < "$work_dir/releases.json") || return 1
                more=0
                while IFS= read -r tag; do
                    if [[ $tag == next-page ]]; then more=1; continue; fi
                    if [[ $channel == stable && ${tag%%+*} == *-* ]]; then continue; fi
                    if valid_version "$tag" && { [[ -z $best ]] || version_less "$best" "$tag"; }; then best=$tag; fi
                done <<< "$tags"
                if (( ! more )); then break; fi
                page=$((page + 1))
            done
            [[ -n $best ]] || return 2
            printf '%s\n' "$best" ;;
    esac
}

select_remote() {
    local channel=$1 requested=${2:-} status=0
    target=$(find_release "$channel" "$requested") || status=$?
    if (( status == 2 )); then
        case $channel in
            stable) fail "尚无可安装的 Easy Deploy 稳定版（Linux $arch）。请在发布二进制和 SHA256SUMS 后重试。" ;;
            beta) fail "尚无可用的 Easy Deploy beta 版（Linux $arch）。" ;;
            specific) fail "发布 $requested 缺少 Linux $arch 二进制或 SHA256SUMS，或尚未发布。" ;;
        esac
    fi
    (( status == 0 )) || fail "无法查询发布（$release_source），请检查网络或稍后重试。"
    valid_version "$target" || fail "发布标签格式无效：$target"
}

format_size() {
    awk -v bytes="$1" 'BEGIN {
        split("B KB MB GB TB PB", units, " ")
        i = 1
        while (bytes >= 1000 && i < 6) { bytes /= 1000; i++ }
        text = sprintf("%.1f", bytes)
        sub(/\.0$/, "", text)
        printf "%s%s", text, units[i]
    }'
}

show_progress() {
    local percent=$1 received=$2 total=$3 speed=$4 label total_label='未知'
    local phase=${5:-}
    local fill bar track=------------------------
    local blocks='########################'
    if (( total > 0 )); then total_label=$(format_size "$total"); fi
    if (( percent >= 0 )); then
        fill=$((percent * 24 / 100))
        bar="${blocks:0:fill}${track:fill}"
        label="$percent%"
    else
        fill=$((SECONDS % 24))
        bar="${track:0:fill}#${track:fill+1}"
        label='--%'
    fi
    printf '\r\033[2K[%s] %s (%s/%s) %s/s%s' \
        "$bar" "$label" "$(format_size "$received")" "$total_label" "$(format_size "$speed")" "${phase:+  $phase}" >/dev/tty
}

monitor_download() {
    local total=$1 size file pid active failed=0 percent index
    local uptime now previous_time=0 elapsed delta previous
    local -a previous_sizes=()
    download_speed=0
    while :; do
        read -r uptime _ </proc/uptime || return 1
        now=$((10#${uptime%.*} * 100 + 10#${uptime#*.}))
        downloaded_bytes=0
        delta=0
        for index in "${!transfer_files[@]}"; do
            file=${transfer_files[index]}
            size=0
            if [[ -f $file ]]; then
                size=$(stat -c %s -- "$file") || return 1
            fi
            downloaded_bytes=$((downloaded_bytes + size))
            previous=${previous_sizes[index]:-$size}
            # 重试可能截断某个分段，仍分别统计其他分段新增的字节。
            if (( size >= previous )); then delta=$((delta + size - previous)); fi
            previous_sizes[index]=$size
        done
        elapsed=$((now - previous_time))
        if (( previous_time > 0 && elapsed > 0 )); then
            download_speed=$((delta * 100 / elapsed))
        fi
        previous_time=$now
        percent=-1
        if (( total > 0 )); then
            percent=$((downloaded_bytes * 100 / total))
            if (( percent > 99 )); then percent=99; fi
        fi
        show_progress "$percent" "$downloaded_bytes" "$total" "$download_speed"
        active=0
        for pid in "${download_pids[@]}"; do
            if kill -0 "$pid" 2>/dev/null; then active=1; fi
        done
        if (( active == 0 )); then break; fi
        sleep 0.2
    done
    for pid in "${download_pids[@]}"; do
        if ! wait "$pid"; then failed=1; fi
    done
    download_pids=()
    return "$failed"
}

verify_download() {
    printf '%s  %s\n' "$1" "$2" | sha256sum --check --status
}

download_binary() {
    local url=$1 destination=$2 checksum=$3 metadata ranges start end index part content_range
    local -a transfer_files=() expected_ranges=() sizes=()
    local valid=1
    download_total=0
    metadata=$(curl -fsSIL --connect-timeout 10 --max-time 20 "$url" 2>/dev/null | awk '
        /^HTTP\// { size=0; ranges=0 }
        tolower($1) == "content-length:" { size=$2+0 }
        tolower($1) == "accept-ranges:" && tolower($2) ~ /^bytes/ { ranges=1 }
        END { printf "%.0f %d\n", size, ranges }
    ') || metadata='0 0'
    read -r download_total ranges <<< "$metadata"
    if (( download_total >= 8000000 && ranges == 1 )); then
        for index in 0 1 2 3; do
            start=$((download_total * index / 4))
            end=$((download_total * (index + 1) / 4 - 1))
            part="$destination.part.$index"
            transfer_files+=("$part")
            sizes+=("$((end - start + 1))")
            expected_ranges+=("$start-$end/$download_total")
            curl -fsSL --retry 3 --retry-delay 1 --connect-timeout 15 --max-time 900 \
                --speed-limit 1024 --speed-time 30 --max-filesize "${sizes[index]}" -r "$start-$end" \
                -D "$part.headers" -o "$part" -w '%{http_code}' "$url" > "$part.status" 2> "$part.error" 9>&- &
            download_pids+=("$!")
        done
        if monitor_download "$download_total"; then
            for index in 0 1 2 3; do
                part=${transfer_files[index]}
                content_range=$(awk '/^HTTP\// { range="" } tolower($1)=="content-range:" && tolower($2)=="bytes" { sub(/\r$/, "", $3); range=$3 } END { print range }' "$part.headers")
                if [[ $(< "$part.status") != 206 || $content_range != "${expected_ranges[index]}" ||
                    $(stat -c %s -- "$part") != "${sizes[index]}" ]]; then
                    valid=0
                    break
                fi
            done
            if (( valid )) && cat -- "${transfer_files[@]}" > "$destination" && verify_download "$checksum" "$destination"; then
                return 0
            fi
        fi
        printf '\n分段下载或校验失败，改用单连接。\n' >/dev/tty
    fi
    transfer_files=("$destination")
    curl -fsSL --retry 3 --retry-delay 1 --connect-timeout 15 --max-time 900 --speed-limit 1024 --speed-time 30 \
        -o "$destination" "$url" 2> "$destination.error" 9>&- &
    download_pids=("$!")
    if ! monitor_download "$download_total"; then
        printf '\n' >/dev/tty
        cat -- "$destination.error" >&2
        return 1
    fi
    download_total=$downloaded_bytes
    show_progress 99 "$downloaded_bytes" "$download_total" "$download_speed"
    if ! verify_download "$checksum" "$destination"; then
        printf '\nSHA256 校验失败。\n' >&2
        return 1
    fi
}

fetch_remote() {
    local base checksum
    local asset=easy-deploy_linux_$arch
    local download_total downloaded_bytes download_speed
    if [[ $release_source == gitee ]]; then
        base="https://gitee.com/$repo/releases/download/$target"
    else
        base=$(github_url "https://github.com/$repo/releases/download/$target")
    fi
    show_progress 0 0 0 0 '正在连接下载源…'
    if ! curl -fsSL --retry 3 --retry-delay 1 --max-time 30 -o "$work_dir/SHA256SUMS" "$base/SHA256SUMS" 2> "$work_dir/checksum.error"; then
        printf '\n' >/dev/tty
        cat -- "$work_dir/checksum.error" >&2
        fail '下载 SHA256SUMS 失败。'
    fi
    checksum=$(awk -v file="$asset" '$2 == file || $2 == "*" file { print $1 }' "$work_dir/SHA256SUMS")
    if [[ ! $checksum =~ ^[0-9a-fA-F]{64}$ ]]; then
        printf '\n' >/dev/tty
        fail "找不到唯一且有效的 $asset 校验值。"
    fi
    download_binary "$base/$asset" "$work_dir/candidate" "$checksum" || fail '下载或校验二进制失败。'
    show_progress 100 "$downloaded_bytes" "$download_total" "$download_speed"
    printf '\n' >/dev/tty
}

check_candidate() {
    local machine bytes
    local -a header
    case $arch in amd64) machine=62 ;; arm64) machine=183 ;; esac
    bytes=$(od -An -v -t u1 -N 64 -- "$work_dir/candidate") || fail '无法读取二进制文件。'
    read -r -a header <<< "${bytes//$'\n'/ }"
    [[ ${#header[@]} == 64 && ${header[*]:0:6} == '127 69 76 70 2 1' &&
        ( ${header[16]} == 2 || ${header[16]} == 3 ) && ${header[17]} == 0 &&
        ${header[18]} == "$machine" && ${header[19]} == 0 ]] || fail '文件不是当前架构的 Linux ELF 可执行文件。'
    chmod 0700 -- "$work_dir/candidate"
    candidate_version=$(read_version "$work_dir/candidate") || fail '无法从二进制读取构建版本。'
}

wait_for_https() {
    local pid ports port host status address deadline=$((SECONDS + 25))
    while (( SECONDS < deadline )); do
        pid=$(systemctl show -p MainPID --value "$service") || return 1
        if [[ $pid =~ ^[1-9][0-9]*$ ]]; then
            ports=$(ss -H -ltnp | awk -v process="pid=$pid," 'index($0, process) { sub(/^.*:/, "", $4); if (!seen[$4]++) print $4 }') || return 1
            for port in $ports; do
                [[ $port =~ ^[0-9]+$ ]] || continue
                for host in 127.0.0.1 '[::1]'; do
                    (( SECONDS < deadline )) || return 1
                    address="https://$host:$port"
                    # 仅在本机探测当前服务 PID 的监听端口，不在这里验证对外使用的证书名称。
                    status=$(curl -g -ks --noproxy '*' --max-time 1 -o /dev/null -w '%{http_code}' "$address/healthz") || continue
                    if [[ $status == 204 && $(systemctl show -p MainPID --value "$service") == "$pid" ]] &&
                        systemctl is-active --quiet "$service"; then
                        printf '%s/\n' "$address"
                        return 0
                    fi
                done
            done
        fi
        sleep 1
    done
    return 1
}

show_running_result() {
    box "$1" "当前版本：$target" '请使用证书上配置的 HTTPS 地址访问面板。'
}

replace_binary() {
    staged=$(mktemp /usr/local/bin/.easy-deploy.XXXXXX) || return 1
    if ! { install -m 0755 -- "$1" "$staged" && mv -fT -- "$staged" "$binary"; }; then
        rm -f -- "$staged"
        staged=
        return 1
    fi
    staged=
}

select_local_file() {
    local source
    printf '请输入服务器上的文件绝对路径：'
    read -r source </dev/tty || return 1
    [[ $source == /* && -f $source && -r $source ]] || fail '需要可读取的本地文件绝对路径。'
    confirm '向导将以 root 执行此文件以读取版本。确认文件来源可信？' || return 1
    cp -- "$source" "$work_dir/candidate" || fail '无法复制本地文件。'
    check_candidate
    target=$candidate_version
}

download_remote_candidate() {
    box "$1" "目标版本：$target" "程序路径：$binary"
    fetch_remote
    check_candidate
}

install_service() {
    local choice summary install_port original_port count address write_config=0 management_ip='' admin_details=''
    [[ ! -L $data_dir && ! -L $config_file ]] || fail '数据目录或配置文件是符号链接，请先核对。'
    if [[ -e $config_file && ! -f $config_file ]]; then fail '用户配置不是普通文件。'; fi
    while :; do
        box '选择安装来源' "系统架构：Linux $arch"
        printf '1. 最新正式版（默认）\n2. 最新 beta 版\n3. 本地文件\n0. 返回\n请选择：'
        read -r choice </dev/tty || return 0
        case $choice in
            ''|1) select_remote stable; download_remote_candidate '下载安装文件' ;;
            2) select_remote beta; download_remote_candidate '下载安装文件' ;;
            3) select_local_file || return 0 ;;
            0) return 0 ;;
            *) fail '无效选项。' ;;
        esac
        [[ $candidate_version == "$target" ]] || fail '制品的内嵌版本和发布标签不一致。'
        HOME=/root timeout 5s "$work_dir/candidate" installer inspect-config --https-install 9>&- ||
            fail '此制品不支持强制 HTTPS 初始化，请选择当前版本。'
        summary=$(inspect_config "$work_dir/candidate") || fail '无法读取用户配置和默认端口。'
        read -r original_port count <<< "$summary"
        install_port=$original_port
        if choose_port "$count"; then break; elif [[ $? != 2 ]]; then return 0; fi
    done
    box '确认安装' "目标版本：$target" "监听端口：$install_port" "程序路径：$binary"
    confirm '安装 Easy Deploy？' || return 0
    printf '请输入浏览器访问面板时使用的服务器 IP（公网 NAT 时填公网 IP）：'
    read -r management_ip </dev/tty || return 0
    [[ -n $management_ip ]] || return 0
    if [[ $install_port != "$original_port" || ! -e $config_file ]]; then
        HOME=/root timeout 5s "$work_dir/candidate" installer render-config-port "$install_port" \
            > "$work_dir/config.yaml" 9>&- || fail '无法生成用户配置。'
        write_config=1
    fi
    cat > "$work_dir/service" <<EOF
$marker
[Unit]
Description=Easy Deploy
After=network.target

[Service]
Type=simple
User=root
Environment=HOME=/root
UMask=0077
ExecStart=$binary
Restart=on-failure
RestartSec=2
TimeoutStopSec=30s

[Install]
WantedBy=multi-user.target
EOF
    port_available "$install_port" || fail "端口 $install_port 已被占用，请重新选择。"
    command -v systemd-run >/dev/null && command -v runuser >/dev/null &&
        [[ -d /run/systemd/system && -r /sys/fs/cgroup/cgroup.controllers ]] ||
        fail '网页终端需要 systemd、cgroup v2 和 util-linux runuser。'
    begin_transaction install "$write_config" || fail '无法记录安装事务。'
    local load_state
    load_state=$(systemctl show --property=LoadState --value "$service") || fail '无法检查服务状态。'
    if [[ $load_state != not-found ]]; then
        systemctl stop "$service" || fail '无法停止服务。'
    fi
    clear_web_cache || fail '无法清理前端缓存。'
    if (( write_config )); then
        write_install_config "$work_dir/config.yaml" || fail '无法写入用户配置。'
    fi
    replace_binary "$work_dir/candidate" || fail '无法安装程序。'
    staged=$(mktemp "${unit%/*}/.easy-deploy.XXXXXX") || fail '无法创建 systemd unit 临时文件。'
    install -m 0644 -- "$work_dir/service" "$staged" && mv -fT -- "$staged" "$unit" || fail '无法写入 systemd unit。'
    staged=
    admin_details=$(HOME=/root timeout 60s "$binary" installer prepare-install "$management_ip" 9>&-) || fail '无法准备面板自签名证书或登录信息。'
    systemctl daemon-reload && systemctl enable --now "$service" && address=$(wait_for_https) || fail '安装未通过服务就绪检查。'
    finish_transaction || fail '无法完成安装事务。'
    show_running_result '安装完成'
    if [[ -n $admin_details ]]; then
        printf '%s\n%s\n' "$admin_details" '请在浏览器核对面板自签名证书的 SHA-256 指纹并完成信任设置，再初始化或登录面板。'
    fi
}

number_less() {
    local left=$1 right=$2 LC_ALL=C
    left=${left#"${left%%[!0]*}"}
    right=${right#"${right%%[!0]*}"}
    (( ${#left} < ${#right} )) || { (( ${#left} == ${#right} )) && [[ $left < $right ]]; }
}

version_less() {
    local left=$1 right=$2 left_pre right_pre i a b LC_ALL=C
    local pattern='^v?([0-9]+)\.([0-9]+)\.([0-9]+)(-([^+]+))?(\+.+)?$'
    local -a left_core right_core left_parts right_parts
    [[ $left =~ $pattern ]] || return 1
    left_core=("${BASH_REMATCH[@]:1:3}") left_pre=${BASH_REMATCH[5]}
    [[ $right =~ $pattern ]] || return 1
    right_core=("${BASH_REMATCH[@]:1:3}") right_pre=${BASH_REMATCH[5]}
    for i in 0 1 2; do
        if number_less "${left_core[i]}" "${right_core[i]}"; then return 0; fi
        if number_less "${right_core[i]}" "${left_core[i]}"; then return 1; fi
    done
    [[ -n $left_pre ]] || return 1
    [[ -n $right_pre ]] || return 0
    IFS=. read -r -a left_parts <<< "$left_pre"
    IFS=. read -r -a right_parts <<< "$right_pre"
    for ((i=0; i<${#left_parts[@]} && i<${#right_parts[@]}; i++)); do
        a=${left_parts[i]} b=${right_parts[i]}
        if [[ $a == "$b" ]]; then continue; fi
        if [[ $a =~ ^[0-9]+$ ]]; then
            [[ $b =~ ^[0-9]+$ ]] || return 0
            if number_less "$a" "$b"; then return 0; fi
            if number_less "$b" "$a"; then return 1; fi
        elif [[ $b =~ ^[0-9]+$ || $a > $b ]]; then
            return 1
        else
            return 0
        fi
    done
    (( ${#left_parts[@]} < ${#right_parts[@]} ))
}

update_service() {
    local choice requested address comparison state=update-inactive
    box '选择更新来源' "当前版本：$current"
    printf '1. 最新稳定版（默认）\n2. 最新 beta 版\n3. 指定版本\n4. 本地文件\n0. 返回\n请选择：'
    read -r choice </dev/tty || return 0
    case $choice in
        ''|1) select_remote stable ;;
        2) select_remote beta ;;
        3)
            printf '请输入完整发布标签：'
            read -r requested </dev/tty || return 0
            valid_version "$requested" || fail '发布标签格式无效。'
            select_remote specific "$requested" ;;
        4) select_local_file || return 0 ;;
        0) return 0 ;;
        *) fail '无效选项。' ;;
    esac
    comparison='更新'
    if [[ $current == "$target" ]]; then comparison='覆盖安装'; elif version_less "$target" "$current"; then comparison='降级'; fi
    box "确认$comparison" "$current → $target" "程序路径：$binary" '失败时恢复程序，运行数据不会自动回退。'
    confirm "执行$comparison？" || return 0
    if [[ $choice != 4 ]]; then download_remote_candidate '下载更新文件'; fi
    [[ $candidate_version == "$target" ]] || fail '制品的内嵌版本和发布标签不一致。'
    if systemctl is-active --quiet "$service"; then state=update-active; fi
    begin_transaction "$state" || fail '无法备份当前程序或记录更新事务。'
    systemctl stop "$service" || fail '无法停止服务。'
    clear_web_cache || fail '无法清理前端缓存。'
    replace_binary "$work_dir/candidate" || fail '无法替换程序。'
    if [[ $state == update-active ]]; then
        systemctl start "$service" && address=$(wait_for_https) || fail '新版未通过服务就绪检查。'
        finish_transaction || fail '无法完成更新事务。'
        show_running_result '更新完成'
    else
        finish_transaction || fail '无法完成更新事务。'
        box '更新完成' "当前版本：$target" '服务保持停止，启动后才会检查 HTTP 就绪状态。'
    fi
}

uninstall_service() {
    local terminals='' terminal_count=0
    if compgen -G "$data_dir/terminal-sessions/*/worker.json" >/dev/null; then
        terminals=$("$binary" installer terminal-list "$data_dir") || fail '无法核对活跃终端，已暂停卸载。'
        if [[ -n $terminals ]]; then
            terminal_count=$(printf '%s\n' "$terminals" | wc -l)
        fi
    fi
    box '确认卸载' "将移除：$unit" "将移除：$binary" "默认保留数据：$data_dir" \
        "活跃终端：$terminal_count" '确认后将中断终端命令，未保存内容和终端输出历史会丢失。'
    if [[ -n $terminals ]]; then
        printf '%s\n' "$terminals"
    fi
    confirm '卸载 Easy Deploy？' || return 0
    systemctl stop "$service" || fail '无法停止服务。'
    if compgen -G "$data_dir/terminal-sessions/*/worker.json" >/dev/null; then
        "$binary" installer terminal-stop-all "$data_dir" || fail '终端进程未能完全清理，已暂停删除程序和数据。'
    fi
    systemctl disable "$service" || fail '无法禁用服务。'
    clear_web_cache || fail '无法清理前端缓存。'
    rm -f -- "$unit" "$binary"
    systemctl daemon-reload || fail '文件已移除，但 systemd 重载失败。'
    if [[ -d $data_dir ]] && confirm '同时删除运行数据？'; then
        box '确认删除运行数据' "$data_dir"
        if confirm '永久删除上述目录？'; then
            [[ ! -L $data_dir ]] || fail '数据目录是符号链接，请手动核对。'
            rm -rf -- "$data_dir"
            box '卸载完成' '运行数据已删除。'
            return
        fi
    fi
    box '卸载完成' "运行数据保留于：$data_dir"
}

[[ $EUID == 0 ]] || fail '请以 root 身份运行安装向导。'
[[ $(uname -s) == Linux ]] || fail '仅支持 Linux。'
[[ $release_source == github || $release_source == gitee ]] || fail 'EASY_DEPLOY_SOURCE 必须是 github 或 gitee。'
if [[ $release_source == github && -n $github_proxy && ! $github_proxy =~ ^https://[^[:space:]/?#@]+(/[^[:space:]?#]*)?$ ]]; then
    fail 'EASY_DEPLOY_GITHUB_PROXY 必须是无凭据、查询参数或片段的 HTTPS URL 前缀。'
fi
for command in curl systemctl ss ip flock timeout sha256sum awk od wc stty stat uname grep mktemp install chmod mv rm cp cat sleep mkdir rmdir sync; do
    command -v "$command" >/dev/null || fail "缺少必要命令：$command"
done
# 在默认字符集为 ASCII 的系统上，优先使用系统提供的 UTF-8 locale。
if command -v locale >/dev/null && [[ $(locale charmap 2>/dev/null) != UTF-8 ]] &&
    [[ $(LC_ALL=C.UTF-8 locale charmap 2>/dev/null) == UTF-8 ]]; then
    export LC_ALL=C.UTF-8
fi
[[ -r /dev/tty ]] && ( : </dev/tty ) 2>/dev/null || fail '需要交互终端。'
case $(uname -m) in
    x86_64) arch=amd64 ;;
    aarch64) arch=arm64 ;;
    *) fail '仅支持 Linux amd64 和 arm64。' ;;
esac
exec 9>/run/easy-deploy-install.lock
flock -n 9 || fail '另一个安装向导正在运行。'
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP
recover_transaction || fail "存在未恢复的事务：$transaction_dir"
work_dir=$(mktemp -d /usr/local/bin/.easy-deploy-install.XXXXXX)
scan
if [[ $installed == 1 ]]; then
    printf '1. 更新\n2. 卸载\n0. 退出\n请选择：'
    read -r action </dev/tty || exit 0
    case $action in 1) update_service ;; 2) uninstall_service ;; ''|0) exit 0 ;; *) fail '无效选项。' ;; esac
else
    printf '1. 安装\n0. 退出\n请选择：'
    read -r action </dev/tty || exit 0
    case $action in 1) install_service ;; ''|0) exit 0 ;; *) fail '无效选项。' ;; esac
fi
