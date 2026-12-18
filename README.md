# <img src="frontend/public/logo.svg" width="32" height="32" alt=""> Easy Deploy

Easy Deploy 是面向软件工程师的 Linux 部署管理工具，由目标服务器主动拉取制品并执行部署。

## 安装向导

在使用 systemd 的 Linux 服务器（amd64 或 arm64）上，通过 `sudo` 以 root 身份运行：

```bash
sudo -H bash -c 'bash <(curl -fsSL https://raw.githubusercontent.com/wifi504/easy-deploy/main/install.sh)'
```

<details>
<summary>GitHub 访问不稳定？查看第三方加速入口</summary>

```bash
sudo -H bash -c 'EASY_DEPLOY_GITHUB_PROXY=https://gh-proxy.com bash <(curl -fsSL https://gh-proxy.com/https://raw.githubusercontent.com/wifi504/easy-deploy/main/install.sh)'
```

```bash
sudo -H bash -c 'EASY_DEPLOY_GITHUB_PROXY=https://gh-proxy.org bash <(curl -fsSL https://gh-proxy.org/https://raw.githubusercontent.com/wifi504/easy-deploy/main/install.sh)'
```

这两个域名属于同一个第三方服务。`EASY_DEPLOY_GITHUB_PROXY` 只对本次运行生效，向导会用这个前缀查询版本、下载二进制和校验文件。向导以 root 运行，请只使用你信任的入口。

</details>

首次安装可选最新正式版（默认）、最新 beta 版或服务器上的本地二进制文件。向导会检查监听端口（默认 5200），可在启动前更改。程序路径固定为 `/usr/local/bin/easy-deploy`。再次运行可更新或卸载，更新还可指定版本，卸载默认保留 `/root/.easy-deploy/`。

### SSH 管理

首次安装强制启用 HTTPS。向导会询问浏览器访问面板所用的 IP，并在终端显示访问地址、证书 SHA-256 指纹和一次性初始化码。核对浏览器证书的完整指纹后，用初始化码创建首位管理员。登录后即可使用 SSH 管理。

修改 SSH 端口前请先在云安全组和主机防火墙放行新端口，并保持面板可访问。应用后，从另一终端验证新 SSH 登录，再在网页确认。超时未确认会自动回退。

## 本地开发

1. 在开发机可访问的 Linux 机器上，通过安装向导的「本地文件」安装或更新本地构建的后端。仅联调 API 时，可以使用未嵌入前端的二进制。
2. 将 `frontend/.env.example` 复制为 `frontend/.env.local`，将 `EASY_DEPLOY_DEV_API_TARGET` 填为 Linux 后端的 HTTPS 地址，例如 `https://<Linux 地址>:5200`。Vite 的代理目标只从这个文件读取，`.env.local` 由 Git 忽略，改动后重启 Vite。
3. 从仓库根目录启动前端，然后打开 [http://localhost:5201](http://localhost:5201)。开发时 Vite 将同源的 `/api/v1` 请求原样转发到 Linux 后端。

Vite 默认校验后端证书。可从可信的服务器控制台通过 `sudo easy-deploy admin-cert` 取得公开证书，复制到开发机并用 `EASY_DEPLOY_DEV_API_CA_FILE` 指定文件路径。仅在本地联调时，也可在 `.env.local` 设置 `EASY_DEPLOY_DEV_SKIP_TLS_VERIFY=true` 临时跳过校验。

```bash
pnpm --dir frontend install --frozen-lockfile
pnpm --dir frontend dev
```

## 构建与发布

在 Linux 开发环境的仓库根目录运行，使用 `backend/go.mod` 指定的 Go 版本。

```bash
go -C backend build -o bin/easy-deploy ./cmd/easy-deploy
```

开发构建使用源码中的 `DEV`。推送 `vX.Y.Z` 或 `vX.Y.Z-beta.N` 标签后，发布 workflow 先运行 CI Check，再将标签写入构建环境的 `VERSION`，用 `go build` 生成 Linux amd64、arm64 制品，并将它们和 `SHA256SUMS` 上传到 Release。

本项目采用 [MIT 许可证](LICENSE)。
