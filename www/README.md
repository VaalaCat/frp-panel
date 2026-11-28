# FRP Panel Web

Vite + React SPA。生产环境由 Master 承载静态文件和 API，无需 Node 服务。

## 页面与组件

沿用 legacy 的分类和命名习惯。`src/app` 只放页面入口，路由与守卫放在 `src/router.tsx`；页面组装 `src/components` 下的组件。`components/app-layout.tsx`、`app-sidebar.tsx` 组织控制台，`providers.tsx` 恢复会话，`login.tsx`、`register.tsx` 实现表单。通用错误和复制组件归 `components/base`；概览、外观归 `components/platform`。API、外观状态和纯函数仍归 `lib`。

路由为 `/login`、`/register`、受保护的 `/` 和 `/settings/appearance`。登录回跳只接受站内路径，保留 query/hash；刷新通过 cookie 恢复身份，退出后受保护页面回到登录。注册成功后自动登录，若自动登录失败则显示账户已创建及登录入口。密码保持输入原值，只在表单和请求内存中使用。

概览消费真实 `getPlatformInfo`：资源总数、FRP 已绑定/总数、Agent RPC/API 地址。数量直接格式化 bigint；加载失败显示错误与重试，空地址显示未提供。

## 开发与验证

使用 Node 24、pnpm 11.10.0：

```sh
corepack enable
pnpm install --frozen-lockfile
pnpm dev
pnpm typecheck
pnpm lint
pnpm test
pnpm build
```

开发服务监听 `0.0.0.0:9890`，允许任意 Host，可通过 `http://<主机 IP>:9890` 或指向该主机的域名访问，端口被占用时直接报错。将 `/api`（含 WebSocket）代理到 `http://127.0.0.1:9881`。可用 `VITE_MASTER_URL` 指定隔离 Master，例如 `VITE_MASTER_URL=http://127.0.0.1:19000 pnpm dev`。浏览器 history 路由使用 search params 传递资源 ID。

`build` 只输出 `www/out`。同目录的 `embed.go` 将产物嵌入 Go 包，其他 Go 文件导入 `github.com/VaalaCat/frp-panel/www` 并使用 `www.Assets`；Go 编译前先构建前端，无需同步产物到其他源码目录。`www/legacy` 仅供参考，不参与新应用的编译、lint、测试、Tailwind 扫描、代码生成或镜像输入。

## 协议与 API

安装系统 protoc 后运行 `pnpm generate:types`。唯一协议来源是仓库 `idl`；锁定 protobuf-ts 2.11.1，使用 `long_type_bigint,generate_dependencies,ts_nocheck`。最后一项仅豁免生成器输出的内部实现检查；手写调用仍使用强类型。生成目录不可手改。

`src/lib/api` 对齐当前 v2 HTTP 路由。函数明确关联 method/path/request/response codec，统一使用原生 fetch 和 `application/x-protobuf`，GET 同样设置 Content-Type。整数使用 bigint，配置字节使用 Uint8Array；`frp/config.ts` 提供 UTF-8 文本与 JSON 转换。使用生成 codec 的 `.create()` 准备包含默认字段的请求。

页面通过 TanStack Query v5 管理服务端状态。`src/lib/query` 按平台、认证、节点和 FRP 提供共用 `queryOptions` / `mutationOptions`，复用下层 API；`Providers` 挂载唯一 QueryClient。组件直接使用 `useQuery`、`useQueries` 和 `useMutation`，表单草稿、URL 与弹窗状态保留在组件。

客户端全局状态使用 Nano Stores：`lib/api/session.ts` 的 `$session` 保存内存会话，`lib/appearance/preferences.ts` 的 `$appearance` 保存外观偏好。React 使用 `@nanostores/react` 的 `useStore` 订阅，非 React 调用方通过 `.get()` 读取；身份变化用 `.listen()` 同步清理私有 Query 缓存。会话不持久化，外观仍使用 `frp-panel.appearance`；语言由 i18next 管理，侧栏由 shadcn Context 管理，表单和弹窗草稿使用局部状态，搜索、分页和页签使用 URL。

```tsx
const client = useQueryClient()
const nodes = useQuery(agentListOptions({ page, pageSize, keyword }))
const createNode = useMutation(agentCreateOptions(client))
```

查询函数将 Query 的 signal 传给原有 API，列表取数期间显示骨架并禁用分页，返回旧查询也重新读取。平台信息共享 30 秒缓存；节点详情和实例查询不在失去调用方后保留缓存，详情 Secret 随页面离开释放。节点、连接探测和当前实例的运行状态每 5 秒读取，后台或非活动页签暂停并取消读取。单个实例读取失败不影响其他实例，旧运行信息只作为上次状态。

写请求不自动重试、不乐观推断运行结果；节点操作发送原 bigint 版本号。无论成功、冲突还是响应丢失，都让相关查询失效并重读；创建和删除也刷新节点列表及平台统计。两个创建入口共用一个持续挂载的弹窗，列表刷新不会丢失提交结果。Mutation 本身不自动取消网络请求：登录/注册仍在离开表单时显式 abort，其他写入以服务端结果为准。切换身份同步取消并清理私有查询；迟到请求只能影响它发起时的会话，不能清除或续签替换账号。

错误通过 ApiError 返回，保留 HTTP/业务状态、后端消息和实际响应中的 TraceID / request ID。错误响应无法解析时，message 说明 HTTP 状态及失败格式，cause 保留原始解析异常。底层不 toast、不跳转、不自动重试写请求。认证复用 cookie 和 Bearer；续签消费 `x-set-authorization`。token 和安全用户身份只放在内存，刷新通过 cookie 恢复，退出清理本地状态。

日志 URL 对应现有按行 JSON 的 streaming HTTP 响应，并非标准 SSE EventSource 协议；包名使用 `pkgs` 参数。PTY 与 tunnel URL 使用同源 ws/wss，可选 token 仅供明确需要 query 鉴权的调用者。连接/读流的完整界面在业务阶段实现。

## shadcn 与外观

官方 CLI 4.21.0 初始化：

```sh
pnpm dlx shadcn@4.21.0 init --preset b3E954Ab3Y --template vite --base base --no-monorepo
```

配置为 Base UI / `base-lyra`，stone、Lucide、Noto Serif 正文和 JetBrains Mono 标题。字体通过 fontsource 随构建打包，不在浏览器运行时访问第三方字体服务。

`src/lib/appearance` 在 React 挂载前校验浏览器偏好并应用到根节点。业务页面只消费组件和语义 tokens。运行时可切换颜色、明暗、字体、token 圆角；Lyra 的固定直角组件保留官方行为。外观设置的预览区域展示 token 圆角，按钮和卡片继续保持直角。

增加组件遵循官方流程，无需适配另一套组件：

`src/components/ui` 和 CLI 生成的 `use-mobile.ts` 保留官方源码，格式化时也排除这些文件。项目组合组件在目录之外实现，通过公开 props 和布局类使用官方组件；升级继续由 CLI 管理。

```sh
pnpm exec shadcn docs <component>
pnpm exec shadcn add <component>
```

Nova/Vega 等完整风格变化使用 `pnpm exec shadcn apply <preset-code>` 后重新检查、构建、部署。该命令会更新官方组件和主题配置，先审阅改动；它不是浏览器运行时切换。根级外观默认值/字体/主题扩展应与所选 preset 同步审核。

## 项目 Tailwind 语义类

业务直接使用 `className`，文字和颜色在 `src/index.css` 的 `@utility` 中集中定义：

| 类                  | 用途                                        |
| ------------------- | ------------------------------------------- |
| `text-body`         | 14px/20px，段落正文和操作说明               |
| `text-ui`           | 12px/16px，导航和辅助说明                   |
| `text-table`        | 12px/20px，表格及详情字段的值、名称和地址   |
| `text-title`        | 16px/24px，页面主标题、标题字体与中等字重   |
| `text-section`      | 14px/24px，内部章节、卡片、弹窗和空状态标题 |
| `text-metric`       | 20px/24px，资源数量、中等字重和等宽数字     |
| `text-link`         | 文字跳转，1px 实线下划线、2px 偏移          |
| `text-help`         | 术语解释，1px 点线下划线、2px 偏移          |
| `color-default`     | 继承所在表面的前景色                        |
| `color-muted`       | 次要信息                                    |
| `color-primary`     | 主要强调                                    |
| `color-destructive` | 错误信息                                    |

业务不自行指定字号、字体、字重和具体色值；背景、边框与交互色使用官方 UI variants。官方组件内部样式按安装的风格维护。布局使用 Tailwind flex/grid/padding/gap：顶栏和品牌区 40px，页面及普通面板四周、同级区域间距 16px；字段间距 16px、标签与控件间距 8px。

前端开发约束见 [AGENTS.md](./AGENTS.md)。页面主标题使用 `text-title`，内部章节、卡片、弹窗和空状态标题使用 `text-section`，段落正文使用 `text-body`，基本信息和概览中的字段值、名称、地址使用 `text-table`，说明和浮层提示使用 `text-ui`。项目样式保证显式文字角色优先于官方组件的默认文字样式；链接类继承所在文字角色，不独立指定字号。

## 页面与列表规范

`AppLayout` 管理侧栏、40px 顶栏和主内容四周的 16px 间距；`PageLayout` 管理标题、操作、工具栏、正文和页脚。业务只填区域内容，可选区域没有内容就不占空间。区域之间 16px，同组控件 8px，窄屏折行。app 只放页面入口；组件归 components 下的业务目录。

`PageLayout` 的 `title` 和可选 `parent={{ label, to }}` 同时提供顶栏面包屑信息。列表只显示栏目，详情显示「栏目 > 资源名称」，加载前使用详情标题，创建页显示栏目与创建页名称。父级列表链接在同类 `returnTo` 存在时恢复筛选与分页，当前项不跳转，无页面的分组省略 `to`。面包屑使用 `text-ui` 和 `text-link`，长名称单行省略并保留完整标题提示。

```tsx
<PageLayout
  title={t("agent.title")}
  toolbar={searchForm}
  toolbarActions={refreshButton}
  footer={<DataTablePagination {...pagination} />}
>
  <DataTable {...tableProps} />
</PageLayout>
```

能使用 shadcn/ui 的场合全部使用：搜索组合 InputGroup，分页组合 Pagination + Select，数据用 Table，加载用 Skeleton/Spinner，空状态用 Empty，状态用 Badge，错误用 Alert。官方 ui 源码不手工修改；项目共用组件负责组合和统一规范。原生 form/main/section/标题用于语义和布局。表单继续使用 FieldGroup/Field；小型创建用 Dialog，长配置用独立页面，只读预览用 Sheet，不可逆操作用 AlertDialog。

列表使用后端分页与过滤；URL 为 page/pageSize/keyword 的来源，默认 1/20/空，页大小为 10/20/50/100。搜索和页大小变化回第一页，保留无关查询参数；超出实际总页数时 replace 到有效页。后端不支持的排序与筛选不提供入口。loading/ready/error 明确区分，未获得真实总数不显示分页；无资源与无匹配分别提示，错误提供原始诊断、追踪标识和重试。新查询取消旧请求并展示骨架，迟到结果不能覆盖当前查询。

业务文字使用 text-body/text-ui/text-table/text-title/text-section/text-metric，颜色使用项目 color-* 和官方 variants。ID 和地址保留原文，复制使用原值；当前连接状态与目标运行状态分别展示。表格不默认整行点击，操作使用明确链接或按钮。

## 国际化

四种语言静态打包：zh-CN、zh-TW、en、fr。i18next 是唯一语言状态，业务直接使用 useTranslation/t 和受类型约束的 key。偏好保存在 frp-panel.language；未保存时匹配浏览器语言，最后回退简中。切换不改变路由、认证、输入或列表查询，数字和时间使用当前语言的 Intl 格式化，数量保留 bigint 精度。

词库按 common/navigation/auth/platform/appearance/agent 分组，修改后运行 `pnpm check:i18n` 检查缺失、空字符串、插值和原生复数类别，并报出没有源码引用的 key，以及拼接 key 的前缀是否在 `scripts/check-i18n.mjs` 的 `dynamicKeys` 里声明、是否过宽、是否已过期；不依靠 fallback 掩盖缺失。后端、浏览器诊断原文保留，项目自产错误通过 key 按当前语言展示。官方内部固定隐藏文案由官方源码管理，通过公开 props 能覆盖的文案由调用方翻译。

第一份真实模板为 `/agents`：只读 Agent 列表。页面入口为 `app/agents.tsx`，资源业务为 `components/agent/agent-list.tsx`。名称搜索、分页与刷新调用真实 v2 listAgents；接入、Token、启停、删除、日志与 PTY 作为后续业务接入，不在本阶段提供占位操作。

`CodeBlock` 接收原始 `value`、可选 `displayValue`、`label` 和 `copyLabel`；显示值可以遮蔽凭据，复制始终使用原始值。命令内容与凭据展示策略由业务组件负责。

节点详情由 `AgentDetail` 组合节点查询、连接探测和版本 Mutation；`AgentSummary` 只展示，`AgentConnection` 持有本节点接入草稿，`AgentSettings` 组合确认与诊断。

服务、网关、连接器和访问者列表各只有一个组件：`ServiceList`、`FRPServerList`、`FRPClientList`、`FRPVisitorList`。独立列表页直接渲染它们；节点详情用 `agent` 和各自的 URL 前缀嵌入 `FRPServerList`、`FRPClientList`；节点、网关、连接器和 Worker 详情用 `embedded` 和固定的 `agentId`、`serverId`、`clientId`、`workerId` 嵌入 `ServiceList`；节点和连接器详情嵌入 `FRPVisitorList`。`AgentInstances` 只装配类型页签和激活条件；新页面优先复用基础组件与 Layout，不复制请求状态或四周间距。

## 公网入口

路由：`/frp/servers`、`/frp/servers/create?agentId=...`、`/frp/servers/detail?id=...&tab=overview|configuration|settings`。

`FRPServerList` 复用于独立列表与节点页签；`FRPServerForm`/`FRPServerEditor` 复用于创建和详情。`AgentCombobox`、`FRPServerCombobox` 各自负责实体搜索、分页和选中名称回填，复用 `EntityCombobox` 对官方 shadcn Combobox 的组合。搜索防抖 250ms，支持单选和多选；多选闭合时显示第一个名称和 `… +n`。`FormInput` 和 `UnsavedChangesGuard` 为项目基础组件。字段标题独立于输入行；右侧操作通过 `FormInput.action` 与输入框对齐，字段宽度由外层 `className` 控制。确认操作使用 shadcn `AlertDialog`。

公网入口复用 FRPServer。服务端数据归 TanStack Query/mutation，表单及完整版本基线留在页面内存，页签和列表条件归 URL。只有明确提交后更新基线；后台读取不覆盖未提交输入。会话切换通过资源页面 key 和 Query session binding 回收私有数据。

服务发布使用 `/services`、`/services/create` 与 `/services/detail?id=...`。列表筛选和详情页签存放在 URL；节点和公网入口通过同一页面带入 placement 与 `returnTo`。`ServiceEditor` 复用基础输入、布局和官方确认组件，创建与编辑共用完整原文、表单补丁和预览流程。TOML/JSON/YAML 源由后端解析，前端不维护另一份 FRP schema。

服务表单按外部访问、入口与连接/路由、内网目标分段；手动编辑配置文件支持 TOML/JSON/YAML。入口监听的协议、端口、域名和路径单向生成外部访问，默认只读并提示一般无需修改；TCP/UDP 使用入口登记的可访问地址，不把通配监听地址作为访问地址。外部访问标题上的“覆盖编辑”开启后才可修改，覆盖地址不反向修改监听，关闭后恢复自动生成。`publicUrl` 非空表示显式覆盖，空值表示自动生成，创建和详情共用 `ServiceAccess`；配置文件手动编辑时沿用同一规则。HTTP 路由 path 不自动改写内网路径，监听、域名和路由使用 FRP 原生字段。服务列表的节点、入口多选采用重复 `agentId`/`serverId` URL 参数，过滤及 total 在后端完成。

TanStack Query 管读取、mutation、父实例运行报告与失效；同父服务复用 runtime key。Nano Stores 管会话，i18next 管语言。服务表单只在页面内存中，离开资源有确认，刷新会丢失未提交输入。运行状态取当前服务的 fresh、版本匹配报告，整体停止与单服务目标分别显示；离线删除等待重连收敛，不能由记录消失推断映射已撤销。

地址字段复用 `AddressInput`（协议、主机、端口、路径）、`AddressList`（有序连接地址或访问主机）和 `ConfigurationLayout`。`AddressList.required` 在空列表时直接展示首个必填输入，展示本身不更新草稿；“添加”用于额外地址，唯一必填行不能删除。`FormInput.description` 与 `AddressList.description` 提供用途和填写说明，并关联到输入的 `aria-describedby`；校验错误继续由 Tooltip 展示。编辑器持有原始编辑文本，`AddressInput` 通过 `value: string`、`onChange(text, segment?)` 和 `error` 受控渲染；候选只替换当前片段，并回传片段意图，普通输入和粘贴只回传原文；光标事件按帧合并，业务层决定受控段、子域名后缀及候选来源。受控段冲突保留输入、显示 Tooltip 并阻止应用，不静默恢复内容。服务表单按公网访问 → 公网入口/连接与路由 → 内网目标组合，公网地址使用独立的 `publicUrl` 字段，不写入代理原文；单独修改它不推进 FRPC 运行版本或通知节点，不得重写监听端口。公网入口首条连接为默认，现有 FRPC 继续保留所选连接快照。

`ConfigurationLayout` 统一配置节的边框、标题操作和正文间距，同级标题统一使用 `text-ui font-medium`，不随正文或折叠状态改变。地址输入仅保留框内清除按钮，整条单行，窄屏使用原生输入框的横向滚动。入口 HTTP 关闭时隐藏端口和子域名根，当前页面内再次开启恢复原输入；服务的子域名显示完整域名，转换时剥离入口根域名；根域名冲突会阻止应用，入口未设置根域名时禁用该选项。

服务表单的 SSOT 位于 `ServiceEditor`：`ServiceFormDraft` 保存用户输入，纯函数派生解析结果、错误、dirty、补丁和生成地址，输入组件不复制内容、不回传有效性。清空和半输入仅影响当前字段，受管段冲突保留原文，修正后按当前输入恢复；插件目标不合成内网 IP/端口。表单与手动编辑以当前模式为配置来源，转换前校验当前草稿；原文异步解析只消费对应 raw/format 快照。

服务编辑器通过后端只读预览合并表单补丁，始终沿用当前 TOML/JSON/YAML 格式。文件展示、转换前和提交读取同一份当前文件；生成期间仍可编辑，点击应用会等待当前生成请求，后续修改使旧提交失效。生成查询按来源原文、补丁和格式隔离并取消旧请求。

服务的“手动编辑”只切换编辑方式；未改动的原文、注释、排版和数字精度保持不变，切换本身不产生未提交状态。只有明确选择另一种文件格式才展示转换预览；生成的 JSON 使用原生缩进编码。高级字段由后端在完整原文上合并，公网地址保留在独立草稿字段。入口原文编辑继续复用后端预览转换，保留未知 FRPS 参数，不可投影时保持原文方式。

配置表单从基础组件向上组合：`AddressInput` 使用单个原生输入框，按光标所在片段提供建议，`FieldTooltip` 管不改变布局的错误/提醒，`EntityCombobox` 管选择交互，业务 Combobox 提供实体数据。`ConfigurationLayout` 管独立折叠及 12px 正文内边距，分节之间由外层布局提供 16px；标题动作、摘要和最右配置点始终保留，标题动作不触发折叠。

`FRPConfigFileSection` 只处理原文显示、导入和手动开关；解析、格式转换、无损预览与提交由业务编辑器处理。`ConfigurationChangeDialog` 只组合变化行和确认动作，不执行 mutation。页面主要提交按钮通过稳定的 `form` id 关联表单，顶部只有一处。后台刷新不得重建当前资源的编辑输入。
