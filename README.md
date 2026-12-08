# Easy Deploy · Linux beta

面向 Linux 服务器的单机部署与容器管理工具。Go 二进制内嵌 Vue 3 + Arco 管理页面，使用本地 SQLite，不需要安装 Go、Node 或外部数据库。

当前仅支持 **Linux amd64 / arm64**，所有 Go 发布均为 **beta 预发布**。Shell 旧版保存在 [archive/shell](https://github.com/wifi504/easy-deploy/tree/archive/shell) 与 [shell-final](https://github.com/wifi504/easy-deploy/releases/tag/shell-final)。

## 一条命令安装／卸载

在运行 systemd 的 Linux 服务器执行：

```bash
bash <(curl -fsSL https://github.com/wifi504/easy-deploy/releases/download/beta/install.sh)
```

同一个命令会先显示当前是否安装、已安装版本、目标版本和即将执行的操作，随后询问 `y/n`：

- 尚未注册 service：下载最新 beta 对应架构的二进制，校验 SHA256，授予执行权限，安装到 `/usr/local/bin/easy-deploy`，调用 `install` 注册并启动服务。
- 已注册 service：调用 `uninstall` 停止服务并取消注册，保留二进制与运行数据。
- 输入 `n` 或其他非 `y` 回答：不执行安装／卸载。需要交互终端；普通用户确认后通过 sudo 执行必要的系统操作。

脚本需要 Bash、curl、sha256sum 和 systemd。卸载后再次执行同一命令可以重新安装。安装位置固定；手动移动程序后需要重新注册。脚本不会安装 Docker、Nginx 或改动它们的权限。

## 程序命令

```text
easy-deploy                 打印版本和帮助，不启动服务
easy-deploy start           前台启动 HTTP 服务
sudo easy-deploy install    注册 systemd service，开机自启并立即启动
sudo easy-deploy uninstall  停止、禁用并移除 systemd service，保留程序和数据
sudo easy-deploy update     更新到最新 Linux beta
easy-deploy reset-identity  克隆数据首次启动前重置实例身份
easy-deploy version         打印版本
```

默认监听 `127.0.0.1:5200`，端口被占用时从 5201 继续尝试，实际访问地址会输出到启动日志。后台修改监听地址或起始端口后重启生效。首次初始化需填写启动日志中的一次性令牌。

所有应用数据保存在运行用户的 `~/.easy-deploy/`。经 sudo 安装时，service 默认使用原调用用户及其 home；root 直接安装则使用 `/root/.easy-deploy/`。同一台机器只允许一个服务端。Docker 命令、Nginx reload 和静态目录需要运行用户拥有实际操作权限。

查看服务与日志：

```bash
systemctl status easy-deploy
journalctl -u easy-deploy -n 100 --no-pager
```

## 当前功能范围

- 项目下管理多个独立服务、环境标签和变量，敏感变量加密并脱敏。
- Gitea URL／Token 全实例复用，查看 generic/container 包、版本和文件；容器包保留目录查看，不提供容器部署。
- generic ZIP/tar.gz 静态发布；每服务独立自动开关与周期，默认 10 秒，也可手动选版部署一次。
- 自动版本只尝试一次，失败不循环重发；临时网络错误退避重试。全局部署并发与同服务互斥。
- 全局 Nginx reload 命令及测试，支持宿主或容器内 Nginx；可选文件／HTTP 验证，失败恢复旧目录。
- 容器、已有编排成员、镜像、网络、卷管理；保护受管资源并记录手工操作。
- 独立 Gitea Actions 观察，在概览和日志中记录排队、运行、job/step 与最终状态，不关联制品或触发部署。
- 蓝色 Arco 页面、概览 SSE、业务日志筛选和翻页、删除服务／项目时级联清理日志。
- Docker 仓库与镜像加速设置、部署维护模式、一致性备份下载和克隆身份重置。

不包含 Docker Run/Compose 部署、端口转发、失败容器归档、历史快照重发、任务取消／专门的中断恢复流程或飞书通知。服务正常退出和静态发布失败时仍保留必要的资源清理与恢复处理。

## beta 构建与发布

推送 `main` 或手动运行 `Publish Linux beta` 后，GitHub Actions 在 Linux 上检查、测试和构建两个架构。成功后更新滚动预发布 [beta](https://github.com/wifi504/easy-deploy/releases/tag/beta)，版本形如 `0.1.0-beta.12`。

Release 提供 `easy-deploy_linux_amd64`、`easy-deploy_linux_arm64`、`checksums.txt`、`compatibility.json`、`version.txt` 和 `install.sh`。`beta` 是固定下载入口，每次成功构建会替换其附件。程序的 `update` 命令也使用这个 beta 发布渠道，不依赖 GitHub 的稳定版 `latest` 接口。

源码均在 `src/`，根目录的 `install.sh` 仅负责下载和安装／卸载。Linux 手动构建：

```bash
cd src
corepack enable
corepack prepare pnpm@11.21.0 --activate
pnpm --dir web install --frozen-lockfile
pnpm --dir web run build
mkdir -p internal/webembed/dist
cp -R web/dist/. internal/webembed/dist/
go test ./...
go vet ./...
CGO_ENABLED=0 go build -trimpath -o bin/easy-deploy ./cmd/easy-deploy
```

备份包包含凭据解密密钥，需妥善保管。停机恢复说明见 [备份与恢复](docs/backup-restore.md)，验证范围见 [验证记录](docs/validation.md)。

MIT License。
