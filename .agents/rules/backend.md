# 后端规则

- 后端放在 `backend/`，使用 Go、Gin 和 SQLite。Go 代码使用 `gofmt` 默认格式，以 Tab 缩进。
- `cmd/easy-deploy/main.go` 只负责参数解析、命令分发和退出码处理，命令的业务逻辑放在 `internal/` 下职责对应的包中。
- Easy Deploy 自身的运行时数据（包括 SQLite 数据库及其附属文件）统一存放在运行用户的 `~/.easy-deploy/` 下。系统用户、防火墙和系统服务的配置按操作系统约定的路径读取和修改。
- 后端统一使用 `github.com/wifi504/logo`，在 `backend/internal/logging` 集中注册日志域和模块，并接管 Gin 输出。访问日志记录方法、路径、状态码和耗时，省略查询参数。
- 在带注释的默认 YAML 中维护全部配置项和默认值。启动时若缺少 `~/.easy-deploy/config.yaml`，创建空白文件，并应用用户配置覆盖默认值。
- `GET /healthz` 用于安装向导和服务管理。必要依赖变更时同步更新检查，每次请求校验服务当前状态，全部就绪返回 `204`，否则返回 `503`。
- 管理列表统一使用服务端分页，接收从 1 开始的 `page` 和 `pageSize`（默认 10，可选 10、50、100），返回 `{ items, page, pageSize, hasNext, total, totalPages }`，其中 `total` 为符合条件的总条数，`totalPages` 为按当前页大小计算的总页数。按稳定且唯一的顺序分页，只为当前页补充详情。
