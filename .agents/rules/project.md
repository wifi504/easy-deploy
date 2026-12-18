# Easy Deploy 项目规则

## 产品范围

- 项目对外名称统一为 `Easy Deploy`。
- Easy Deploy 面向软件工程师，帮助他们在目标服务器上部署应用、查看当前版本和排查发布问题。涉及运维面板的功能时，以能否直接服务部署和排障为取舍依据。
- GitHub Actions、Gitea Actions 等负责构建和发布制品。目标服务器上的 Easy Deploy 主动拉取制品并执行部署。部署权限留在服务器侧，禁止要求将目标服务器的 SSH 凭据交给 Actions。

## 技术栈与目录

- 后端放在 `backend/`，使用 Go 和 SQLite。前端放在 `frontend/`，使用 Vue 3 和 Arco Design Vue。
- 前后端分开开发和构建。交付时由 Go 通过 `go:embed` 嵌入前端 `dist`，生成 Linux 可执行文件。
- 项目只支持 Linux。从 Windows 开发时，使用项目提供的本地 Linux 虚拟机运行后端、联调和验证 Linux 行为。
- Easy Deploy 的所有运行时数据（包括 SQLite 数据库及其附属文件）统一存放在运行用户的 `~/.easy-deploy/` 目录及其子目录中。

## 开发约定

- 代码和配置文件中的注释使用中文。
- Go 代码使用 `gofmt` 的默认格式，缩进使用 Tab。
- 后端统一使用 `github.com/wifi504/logo`，在 `backend/internal/logging` 集中注册日志域和模块，并接管 Gin 输出。访问日志记录方法、路径、状态码和耗时，省略查询参数。
- 后端在带注释的默认 YAML 中维护全部配置项和默认值，启动时创建空白的 `~/.easy-deploy/config.yaml`（若缺失），并用用户配置覆盖默认值。
- `GET /healthz` 是安装向导和服务管理的就绪检查。新增或变更任何影响服务整体可用的必要依赖时同步更新检查，每次请求验证当前状态，全部就绪返回 `204`，否则返回 `503`。
- 按当前任务逐步推进。
- 改动先保留在工作区。只有收到明确要求时才暂存、提交或推送。

## Commit 规范

格式为 `<type>(<scope>): <description>`。

- `type` 取 `feat`、`fix`、`docs`、`style`、`refactor`、`perf`、`test`、`build`、`ci`、`chore` 或 `revert`。
- `scope` 填写本次影响的模块，如 `user`、`order`。
- `description` 用中文，以动词开头。
- 非极简单变更必须有正文。标题后空一行，正文用 Markdown 无序列表分点，可用 `**加粗**`。

```text
feat(order): 支持批量订单导出

- 新增 Excel 导出接口
- 新增异步导出任务
- 新增导出记录管理
```

```text
fix(order): 解决支付超时的问题
```

## AI 文档维护

- 可复用的经验、专题说明和任务上下文统一维护在 `.agents/skills/`，每项技能按 Agent Skills 规范以 `SKILL.md` 为入口组织。
- 项目规范、规则和约定统一维护在 `.agents/rules/`，按 Rule 规范组织。
- AI Agent 要核对这些文档彼此一致，并与用户已确认的项目决策和实际实现相符。发现冲突或漂移时，主动指出并提出修订，获得用户明确授权后自行更新相关文档和规则。
- 所有规则、技能和配套文档都应精炼直白。一句话能说清就只用一句话。同一条规则只在一个地方定义，其他文档需要时引用。
