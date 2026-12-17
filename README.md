# Easy Deploy

Easy Deploy 是面向软件工程师的 Linux 部署管理工具，由目标服务器主动拉取制品并执行部署。

## 安装向导

在使用 systemd 的 Linux 服务器（amd64 或 arm64）上，以 root 身份运行：

```bash
bash <(curl -fsSL https://raw.githubusercontent.com/wifi504/easy-deploy/main/install.sh)
```

向导默认安装最新稳定版，程序路径固定为 `/usr/local/bin/easy-deploy`。首次安装会检查监听端口（默认 5200），可在启动前更改。再次运行可更新或卸载。更新可选稳定版、beta、指定版本或服务器上的本地二进制文件，卸载默认保留 `/root/.easy-deploy/`。

本项目采用 [MIT 许可证](LICENSE)。
