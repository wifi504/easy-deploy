# Linux beta 验证记录

更新：2026-12-08。

## 当前验证范围

- 本机执行保留功能的纯逻辑测试，前端格式检查与生产构建。
- Linux amd64/arm64 交叉构建，发布矩阵已去除其他系统。
- 测试覆盖认证／CSRF、SQLite 加密／修订、自动尝试去重、临时网络退避、部署并发、静态发布／恢复、路径安全及保留策略。
- 删除的飞书、取消、快照重发和容器归档 API 返回 404；容器包不能提交部署。
- schema 2 迁移移除旧通知队列和凭据，同时保留 Gitea 连接与解密能力。
- beta 序号使用数字比较，稳定版／rc／本地开发版本不会被误认为可发布 beta。
- 根目录安装脚本覆盖状态显示、y/n 分支、安装／卸载分派、拒绝修改其他 service、SHA256 成功／失败。

## 指定 Linux 测试机

通过 DBX MCP 的 SSH 插件连接 cicd-test Local SSH（10.10.10.12）。初始核对：Ubuntu 26.04 LTS、amd64、root；没有 easy-deploy service／程序／运行数据，5200 空闲。测试目录由 mktemp 创建，避免覆盖现有应用。

已在该服务器实际执行：

- app、artifact、deploy、platform、store、system 六个包的 Linux 测试全部通过。
- 安装脚本状态、确认分支、外来 unit 拒绝及校验和测试通过。
- systemd install 后 active/enabled，systemd-analyze verify 通过。
- 单实例拒绝第二个服务端；uninstall 后 unit 为 not-found，二进制和数据哨兵保留；重新 install 成功。
- unit 使用常规 control-group；数据目录 0700、数据库与密钥 0600。
- 首次设置和登录 API 完成，服务器名称为 cicd-test，管理地址保存为 10.10.10.12:5200 并重启成功。

实机发现并修复了 WorkingDirectory 不能使用 ExecStart 式引号的问题，已添加回归测试。网页验收及真实 beta 下载／更新将在发布后补记。

## 尚未覆盖的外部环境

真实 Gitea 实例的包 API／Actions 兼容性、实际业务 Nginx reload 和 Docker daemon 配置重启，不能由替身测试或交叉编译代替。当前不再测试容器部署、转发或飞书，因为这些能力已按决策删除。
