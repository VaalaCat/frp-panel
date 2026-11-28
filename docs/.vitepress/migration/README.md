# SQLite 迁移开发资产

文档站的 `/migration` 和 `/en/migration` 提供旧 main SQLite 到 Agent/FRP 重构版 SQLite 的本地转换。用户选择一个一致的旧库快照，网页在 Worker 中用 sql.js 读取、映射业务记录、复制新版空库并参数化写入，通过完整性和外键检查后下载新 `.db`。数据库字节不会上传；WASM 和模板随 VitePress 构建并从本站加载。

从仓库根目录重新生成、验证：

```sh
go run ./docs/.vitepress/migration/schema
bash docs/.vitepress/migration/fixtures/generate-legacy.sh
go test ./docs/.vitepress/migration/schema -count=1
pnpm --dir docs install --frozen-lockfile
MIGRATION_DB_OUT=/tmp/frpp-migrated.db pnpm --dir docs migration:test
go run ./docs/.vitepress/migration/acceptance -db /tmp/frpp-migrated.db -fixture
pnpm --dir docs docs:build
pnpm --dir docs docs:preview --host 0.0.0.0 --port 5467
```

`target.sqlite` 由当前 `models.DBManager.Init` 和 Casbin adapter 初始化，包含表、索引、外键和关联表，所有表均为空。`target-schema.json` 记录源 commit、工作区是否 dirty、结构和文件 SHA-256；浏览器拒绝文件与清单不匹配的模板。当前模板包含尚未提交的 WireGuard 模型，因此 commit 本身不能代表完整结构。模型变化后重新生成并运行测试，测试会将发布模板与实际重新初始化的结构比较，发现漂移即失败。生成器只允许替换带有匹配清单的空模板，拒绝已有业务数据或 SQLite sidecar。`frp-fields.json` 同时由实际 FRP 配置和插件类型生成，覆盖整数和自定义带宽 JSON 类型，避免浏览器写入 Go 无法读取的配置。

指纹对 `sqlite_master` 中非 NULL DDL 按 `type,name` 排序，序列化为 JSON 数组；每项字段依次为 `type,name,table,sql`。DDL 去掉两端空白，并将 `CREATE TABLE` 的顶层命名 `CONSTRAINT` 按字符串排序后放在其他声明之后，保留列、默认值、主键及索引列顺序。这样排除 GORM 关系 map 导致的外键声明顺序变化，仍能发现实际结构变化。

`fixtures/legacy-main.sqlite` 来自旧 main `1a58b856d7de19de8669b7072872986d2fa1604a` 的真实模型。脚本用 `git archive` 在临时目录执行 `legacy-generator.go.txt`，通过 `VACUUM INTO` 输出单文件快照，结束后删除临时目录；不切换当前分支，不注册 worktree，不访问真实数据库。`.go.txt` 不参与当前模块编译。

样例包含两个账户（ID 7/42）、一个用户组、三个真实 Client 根，其中一个 Shadow 根有两个子实例、两个 Server、四条独立 Proxy（其中一条停止且不在 Client 运行配置中）、一个 Visitor、一个 Worker、一个网络及两套 WireGuard 成员/端点/有向链路。普通账户使用管理员创建的共享 FRPS，覆盖 creator-only 迁移警告；Worker 同时关联根和 Shadow 子节点，覆盖根 Agent 映射。`legacy-main.json` 记录旧 commit、各表数量及数据库文件 SHA-256。

所有凭据均为公开的合成测试值，两个测试账户密码均为 `migration-fixture-password`，不能用于部署。样例保留旧版的零值 AUTO 端点：一条 Link 的 `to_endpoint_id=0`，转换器必须将它写为新版 `NULL`，不能照抄 0。旧模型还会生成 `clients.client_id -> endpoints.client_id` 等无有效唯一目标的反向外键，旧运行路径未启用外键检查；因此忠实生成的旧库不能通过 `foreign_key_check`，不修改这些旧 DDL 来伪装为新版结构。旧库 `integrity_check` 通过，测试用实际记录联接检查业务引用；输出新库必须启用外键并通过 `foreign_key_check`。

`convert.ts` 负责业务映射，`sqlite.ts` 负责受限读取、模板校验、事务和导出，`worker.ts` 加载本站资产；`SQLiteMigration.vue` 在中英文页面复用并处理取消、换文件及下载 URL 释放。输入/输出各限 64 MiB 和 100000 条实体及关系。保留默认租户 0、封禁账户、原密码/token/节点密钥和业务归属；Shadow 子配置共享根 Agent，停止 Proxy 从独立表恢复。旧组成员生成新版 Casbin g，旧接口 p 规则排除。共享 FRPS 只认创建者，其他账户移除正式关联并提示。

WireGuard BLOB 序列化沿用当前模型，旧 DNS/标签列表的 JSON `null` 转为空数组；单侧端点指定转换为 ACTIVE/PASSIVE，AUTO 为 NULL。不一致的链路启停值保留并提醒用户修复，缺少反向、链路引用失效端点或两侧端点冲突则阻止导出。未绑定 WG 的端点保留为独立端点；指向不存在 WG 的端点跳过并提醒。无引用且无配置的 Server 转为空 Agent，保留归属和密钥并提醒。指向不存在 Server 的 Client 跳过 FRPC、Proxy 和 Visitor，保留根 Agent/Worker/WG 关系；指向不存在 Worker 的部署绑定跳过，正常部署关系保留。跳过项累计到报告 `excluded`。证书、历史流量及运行缓存不复制。报告不含凭据，Agent 升级清单单独标注含密钥。

验收 CLI 在临时副本中读取所有实际模型/关系，检查 FRP/WG 配置、密码、默认值和后续数字 ID，并确认正常模型初始化不会改变结构。`-fixture` 只适用于公开合成样例。浏览器验收应针对 `docs:build` 静态产物，上传 fixture、实际下载，再用该 CLI 验证下载文件；重建后需重启 preview 以刷新资产。

Go/脚本只用于开发时生成资产和验收，不进入后端启动路径，不会在 GitHub Pages 执行。既有 Pages workflow 构建 `docs/.vitepress/dist` 即包含本工具，无额外服务。Go 默认的 `./...` 会跳过隐藏的 `.vitepress` 目录，必须显式运行上面的测试包。
