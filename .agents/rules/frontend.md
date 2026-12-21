# 前端规则

- 前端放在 `frontend/`，使用 Vue 3、TypeScript、Vite、Arco Design Vue、Tailwind CSS 和 pnpm。
- `src/views/` 放页面，`src/layouts/` 放共用布局，`src/components/` 放可复用组件。按内容需要新增 `assets/`、`data/`、`router/`、`stores/` 和 `utils/`。
- 源码内部导入统一使用 `@/` 指向 `src/`。路由表放在 `src/router/routes.ts`，路由实例在 `src/router/index.ts` 创建。
- 优先复用 Arco 组件和主题变量，布局、间距和响应式用 Tailwind 工具类。主题映射集中在 `src/styles.css`，页面中避免手写样式。
- 页面统一使用 `src/layouts/` 下的公共 Layout，由 Layout 按视口分配页头、侧栏和内容区空间。
- 内容超出可用空间时，在对应区域使用 Arco 原生 `<a-scrollbar>`，滚动留在区域内部。
- 管理列表复用 `ResponsiveManagementList`，按内容区宽度切换宽屏表格和窄屏卡片，两种布局使用同一数据与操作，横向滚动限制在表格区域。
- 管理列表按[后端分页约定](backend.md)加载，切换页大小时从第 1 页读取，卡片布局固定每页 10 条并隐藏页大小选择器。无可用翻页时隐藏上一页和下一页按钮。表格布局在可翻页或页大小偏离默认值时显示页大小选择器。
- 卡片列表的空状态使用 Arco Empty，跨满网格并在整个列表区域居中。卡片底部的操作区和只读提示与正文之间使用主题分隔线。状态卡片与所属面板使用相同背景，窄屏列表卡片使用主题表面色。
- 列表的新增入口放在列表标题栏或页签工具区。切换页签加载新数据时保留列表占位，数据返回前隐藏上一页签的分页信息。
- 二次确认弹窗的正文至少用一句话说明用户要确认的操作及其结果。
- [试用变更](project.md#试用变更)的待确认状态复用 `ConfigurationTrialCard`，显示回退时间及「确认保留」「立即回退」操作。试用期间禁用的相关操作应在悬浮或聚焦时说明原因，弹窗里的常规说明用正文呈现。
- 卡片操作区和表格操作列统一使用带图标和文字的 Arco Button，设置 `type="secondary"`、`size="mini"`，并按操作语义选择 `status`：常规用 `normal`，正向用 `success`，需谨慎用 `warning`，危险用 `danger`。
- 页面和卡片标题栏的工具按钮（如刷新、新增）使用带图标和文字的 Arco Button，便于与静态状态标签区分。
- 模板中的共用布局和组件由 `unplugin-vue-components` 自动导入，Arco 的 `a-` 组件及其样式由 `ArcoResolver` 按需导入。脚本中使用的 Arco API 显式导入。生成的 `src/components.d.ts` 由 Git 忽略，干净检出时先构建再检查类型。
- 开发 Arco 页面或组件时使用 [官方 Arco Design Vue Skill](../skills/arco-design-vue/SKILL.md)，按需查阅对应组件的参考文档。引入方式按本项目的自动导入约定执行。
- 用 `pnpm lint` 检查 Antfu 代码风格，`pnpm lint:fix` 自动整理，`pnpm typecheck` 检查类型，`pnpm build` 生成产物。
