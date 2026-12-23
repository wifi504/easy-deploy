# <img src="frontend/public/logo.svg" width="32" height="32" alt=""> Easy Deploy

Easy Deploy 是面向软件工程师的 Linux 部署管理工具，由目标服务器主动拉取制品并执行部署。

## 安装向导

在使用 systemd 的 Linux 服务器（amd64 或 arm64）上，通过 `sudo` 以 root 身份运行：

```bash
sudo -H bash -c 'bash <(curl -fsSL https://raw.githubusercontent.com/wifi504/easy-deploy/main/install.sh)'
```

国内用户可使用 Gitee 源快速安装：

```bash
sudo -H bash -c 'EASY_DEPLOY_SOURCE=gitee bash <(curl -fsSL https://gitee.com/wifi504/easy-deploy/raw/main/install.sh)'
```

首次安装需要选择已同步到 Gitee、支持 HTTPS 初始化的版本。正式版尚未同步时，可选择满足此条件的 beta 版。

首次安装可选最新正式版（默认）、最新 beta 版或服务器上的本地二进制文件。向导会检查监听端口（默认 5200），可在启动前更改。程序路径固定为 `/usr/local/bin/easy-deploy`。再次运行可更新或卸载，更新还可指定版本，卸载默认保留 `/root/.easy-deploy/`。

### SSH 管理

首次安装强制启用 HTTPS。向导会根据浏览器访问面板所用的 IP 生成自签名证书，并在终端显示访问地址、公开自签名证书的 SHA-256 指纹和一次性初始化码。在浏览器核对完整指纹并完成信任设置后，用初始化码创建首位管理员。登录后即可使用 SSH 管理。

修改 SSH 端口前请先在云安全组和主机防火墙放行新端口，并保持面板可访问。选择「试用变更」后，配置立即生效。请从另一终端验证新 SSH 登录，再回到网页确认保留。超时未确认会自动回退。

## 命令行

| 命令 | 用途 |
| --- | --- |
| `easy-deploy` | 启动 HTTPS 服务。 |
| `easy-deploy version` | 输出构建时嵌入的版本号。 |
| `easy-deploy admin-cert` | 输出面板的公开自签名证书（PEM 格式）。 |
| `sudo easy-deploy recover-user <用户名>` | 在终端交互式重置已有面板用户的密码，并重新启用该用户。 |

### 安装向导命令

| 命令 | 用途 |
| --- | --- |
| `easy-deploy installer inspect-config` | 输出监听端口和用户配置项数量。 |
| `easy-deploy installer inspect-config --https-install` | 探测二进制是否支持 HTTPS 安装。 |
| `easy-deploy installer render-config-port <端口>` | 输出更新了端口的 YAML，供安装向导写入配置。 |
| `sudo easy-deploy installer prepare-install <面板 IP>` | 准备面板自签名证书并签发首位管理员的初始化码。初始化码过期后也可运行此命令重新签发。 |

### 系统服务命令

以下命令由 systemd 服务和定时任务调用。

| 命令 | 用途 |
| --- | --- |
| `easy-deploy firewall-restore` | 开机时加载已确认且启用的 nftables 或 iptables 配置。 |
| `easy-deploy firewall-rollback <试用变更 ID>` | 自动回退超时未确认的防火墙试用变更。 |

## 本地开发

1. 在开发机可访问的 Linux 机器上，通过安装向导的「本地文件」安装或更新本地构建的后端。仅联调 API 时，可以使用未嵌入前端的二进制。
2. 将 `frontend/.env.example` 复制为 `frontend/.env.local`，将 `EASY_DEPLOY_DEV_API_TARGET` 填为 Linux 后端的 HTTPS 地址，例如 `https://<Linux 地址>:5200`。Vite 的代理目标只从这个文件读取，`.env.local` 由 Git 忽略，改动后重启 Vite。
3. 从仓库根目录启动前端，然后打开 [http://localhost:5201](http://localhost:5201)。开发时 Vite 将同源的 `/api/v1` 请求原样转发到 Linux 后端。

Vite 默认校验后端证书。可从可信的服务器控制台通过 `sudo easy-deploy admin-cert` 取得面板的公开自签名证书，复制到开发机并用 `EASY_DEPLOY_DEV_API_CA_FILE` 指定文件路径。仅在本地联调时，也可在 `.env.local` 设置 `EASY_DEPLOY_DEV_SKIP_TLS_VERIFY=true` 临时跳过校验。

```bash
pnpm --dir frontend install --frozen-lockfile
pnpm --dir frontend dev
```

## 构建与发布

在 Linux 开发环境的仓库根目录运行，使用 `backend/go.mod` 指定的 Go 版本。

```bash
go -C backend build -o bin/easy-deploy ./cmd/easy-deploy
```

开发构建使用源码中的 `DEV`。本地需要构建含归档功能的 Linux 二进制时，先在 Linux 仓库根目录运行 `bash .github/scripts/prepare-archive-tools.sh amd64`。构建 arm64 时将参数改为 `arm64`，每次切换架构都重新准备。

推送 `vX.Y.Z` 或 `vX.Y.Z-beta.N` 标签后，发布 workflow 先运行 CI Check，再将标签写入构建环境的 `VERSION`，用 `go build` 生成内置 7-Zip 和 Bubblewrap 的 Linux amd64、arm64 制品，并将它们和 `SHA256SUMS` 上传到 Release。

本项目采用 [MIT 许可证](LICENSE)。
