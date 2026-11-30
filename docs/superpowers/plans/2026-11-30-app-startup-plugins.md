# App Startup Plugins Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** 将 app 启动层拆成可组合的 Launcher、Command 和只读 Source，提供默认 run 与可选 Manager，同时保留简单的内核和既有库接口。

**Architecture:** 宿主解析最小启动前缀，执行默认或显式 bootstrap 图；命令选中后才开启独立的业务/Manager 子作用域。复用 WithRoot/OperationError，固定解码器保持普通工具函数，Manager 仅复用纯 Handler。

**Tech Stack:** Go 1.26.1、标准库 flag/net/http、现有 yaml.v3；不新增第三方依赖。

**Spec:** [已确认设计](../specs/2026-11-30-app-startup-plugins-design.md)。本计划编写时仅交付规划；后续用户已授权本会话顺序实施、独立审查、验证后创建新 PR。实施开始时 PR #4 尚未合并，先在其上建立隔离分支；提交前已确认 #4 合并为 main 的 98bf375，代码树与 aa0e1e2 相同，本次新 PR 直接以 main 为目标。

## Global Constraints

- 保留当前 app.Main() 的默认用法，继续执行 config.yaml 的 main。
- 启动根固定为 bootstrap，使用普通 use/config/deps；不猜唯一根，不新增专用 bootstrap 语言或业务配置保留字段。
- bootstrap 文件替换整个启动图，不与默认图隐式合并，也不递归加载另一个 bootstrap。
- Source 只负责取得原文，不选择 root、不构造图、不决定命令、不写回、不自动合并。
- 所有启动图里的框架 Launcher/Command/Source 实例在 New/Prepare 阶段仅组装和校验描述，不读业务文件、不绑定端口、不启动目标业务。
- 只有 app.Main 订阅/释放进程信号与 os.Exit。
- 标准插件包不通过 init 自动登记；标准预设在 Main 中显式启用，库路径无新注册副作用。
- 相对路径沿用进程工作目录，不 os.Chdir、不隐式改成 bootstrap 文件目录。
- 不改根包/build 的生命周期和错误结果模型；不实现热更新、自动保存、远程源、动态加载、validate/template 命令或 TrialBuilder。
- 保留 app.Run/RunFile、manager.New/Run、manager.Options 字段布局及原回调；新 API 为增量。

## Review Focus

以下五类风险分别加入所属任务的验证，不依赖审查者人工猜测：

1. --config --bootstrap 与 -- 分隔符不能被早期解析抢走（任务 7）。
2. 启动图包含 Manager 或自定义 Source 时，help 不能触发读取、端口绑定或业务 New（任务 3、6、8）。
3. 内层 UsageError/取消与外层清理失败并存时，退出码不能误报成功或用法错误（任务 7）。
4. Manager 初始文档包含大整数、共享节点或未知 kind 时，桥接不能额外损失数值或偷偷试装配（任务 5、6）。
5. import app 与并发/重复默认预设注册不能污染库用户的 registry 或掩盖 kind 冲突（任务 4、8）。

---

## 文件与依赖布局

路径均相对仓库根目录；只新增本功能需要的文件，不顺带重构其他模块。

| 文件 | 职责 |
| --- | --- |
| app/configio/{document,decode,diagnostic}.go | 字节快照、本地读取、严格解码与安全解析错误 |
| app/{file,diagnostic,errors}.go | 保留旧入口/错误展示，通过薄适配复用 configio |
| app/launch/{launch,errors}.go | 中立协议、固定 bootstrap 根执行、UsageError |
| app/plugins/cli/cli.go | 显式命令表、路由与帮助 |
| app/plugins/file/file.go | 只读文件 Source |
| app/plugins/run/run.go | run 参数解析、读取/解码、业务 WithRoot |
| app/presets/standard/standard.go | 默认图工厂与显式幂等注册 |
| manager/{document,manager,api}.go | 显式 root 导入、纯初始文档 Handler |
| app/plugins/manager/{command,service,register}.go | 可选命令、HTTP 生命周期、显式引入注册 |
| app/{main,bootstrap}.go | 进程宿主、最小前缀、退出分类 |
| 对应 *_test.go、examples/app-startup/、README.md、app/doc.go | 组件/子进程验证、组合示例和用法 |

依赖严格为 app→standard→内置插件→launch/configio/build；run 插件不得 import app。可选 Manager 插件可 import manager，app/standard 不得反向引入 Manager。launch 不依赖插件、app 或标准预设。

## 执行前置检查

- [x] 核对当前分支、工作区和 PR #4 状态。设计基于 aa0e1e2 的 WithRoot/OperationError；正式新分支以包含该能力的已合并基线创建。若尚未合并，不暗自合并，也不让新 PR 混入旧 PR 提交；报告前置依赖后再确定分支方式。
- [x] 阅读设计及仓库 AGENTS.md；确认实施授权后按 using-git-worktrees 选择隔离工作区，保留用户现有改动和两份设计/计划文档。
- [x] 使用 Go 1.26.1 运行基线 `go test ./...`；失败先定位，不把既有失败归为本次变更。

## Task 1: 提取配置原文与严格解码工具

**Files:** 新增 app/configio/{document,decode,diagnostic}.go 与 *_test.go；修改 app/file.go、app/diagnostic.go、app/errors.go 及相关测试。

**Interfaces:**
- Produces: `type Document struct { Data []byte; Origin string }`；`ReadFile(path string) (Document, error)`；`Decode(doc Document) (map[string]any, error)`，均位于 configio。
- Produces: `type ParseError`，实现 Error/Unwrap；提供安全诊断及原始错误链。app 内部薄适配维持原来的 parse/load 展示和外层操作识别，不导出旧私有类型。
- Consumes: 现有严格 JSON token/YAML Node 解码及诊断逻辑；不 import build/launch/app/registry。

- [x] **写回归测试**：`TestDecodeStrictDocuments` 固定 JSON 大整数为 json.Number，覆盖 Unicode/转义后重复键、YAML 别名键、非字符串键、空/非对象/多文档和安全行列诊断；`TestRunFileCompatibility` 覆盖原错误链、预取消不读文件、nil ctx 拒绝。保留已有 app 测试，不简单删除迁移失败的断言。
- [x] **确认新增测试先失败**：`go test ./app/configio ./app`，预期新工具缺失导致失败，记录原 app 测试基线。
- [x] **迁移实现**：复用现有算法；ReadFile 返回独立字节数据，Decode 不修改输入；保持 JSON 数值与 YAML 解析语义，不加入新格式或归一化。旧 app.loadGraph 组合 ReadFile/Decode 并适配错误；RunFile 的取消检查次序不变。
- [x] **验证**：`go test ./app/configio ./app` 全部通过，检查诊断不输出配置值、errors.Is/As 未断链。
- [x] **提交**：仅添加本任务文件，提交 `refactor(app): extract strict configuration IO`。

## Task 2: 中立启动协议与作用域入口

**Files:** 新增 app/launch/{launch,errors}.go、launch_test.go、errors_test.go。

**Interfaces:**
- Produces: `Invocation{Args []string; In io.Reader; Out io.Writer; Err io.Writer}`；`Launcher.Execute(context.Context, Invocation) error`；`Command` 增加 `Name() string`、`Help() string` 及同签名 Execute；`Source.Load(context.Context, string) (configio.Document, error)`。
- Produces: `Execute(ctx context.Context, bootstrap map[string]any, call Invocation) error`，固定根 bootstrap，直接返回自己的 WithRoot 操作结果；nil ctx 返回普通参数错误。
- Produces: `UsageError{Flag string; Reason string}`（指针实现 error）；Reason 仅由框架固定文本构造，不拼接原始参数值。无 Flag 的路由错误留空。

- [x] **写测试**：`TestExecuteScope` 断言 Prepare→Execute→Close 顺序、根接口不匹配、预取消/typed nil/清理错误和 outer OperationError；`TestInvocationBorrowedResources` 断言 Args 复制、nil 流归一化、传入流不被 Close，入口不读 os.Args/不注册信号/不输出最终错误。
- [x] **先失败验证**：`go test ./app/launch`，预期缺少协议/入口而失败。
- [x] **实现**：使用 `build.WithRoot[Launcher]`；空 In 用空 reader，空 Out/Err 用 io.Discard；回调只执行 Launcher，不另建运行时或取消判定模型。
- [x] **验证**：`go test ./app/launch ./build` 通过。
- [x] **提交**：`feat(app): add neutral launch protocols`。

## Task 3: 惰性 CLI 命令路由

**Files:** 新增 app/plugins/cli/cli.go、cli_test.go。

**Interfaces:**
- Consumes: launch.Command/Launcher/Invocation/UsageError。
- Produces: CLI 构造器 `New(cfg Config, deps Deps) (launch.Launcher, error)`；`Config{DefaultCommand string}` 对应 defaultCommand，`Deps{Commands []launch.Command}` 对应 commands。配置/依赖字段使用现有 json 标签；由 `pluginkit.Register(kind, New)` 推断 Spec，不新增 Spec 工厂。
- Kind: `pluginkit/app/cli`；本包不使用 init 注册。

- [x] **写表驱动测试**：`TestRouteCommands` 覆盖无参数/首个 flag→默认命令、显式命令、未知命令、help/help manager/命令 --help；`TestValidateCommandTable` 覆盖空名、以 - 开头、help、重名和 defaultCommand 不存在。`TestHelpIsInert` 用会报错的 Source/业务构造哨兵证明帮助仅访问元数据。
- [x] **先失败验证**：`go test ./app/plugins/cli`，预期缺少实现而失败。
- [x] **实现**：New 校验并快照命令表，Execute 只选择一个命令；移除显式命令 token 后传剩余参数。未知选项由选中命令处理，未知位置命令返回固定 UsageError。`--` 交给默认命令解析，不自行剥离。help 是路由器行为，不增加 help 插件。
- [x] **验证**：`go test ./app/plugins/cli ./app/launch` 通过；确保构造阶段无读取或监听。
- [x] **提交**：`feat(app): add explicit CLI command routing`。

## Task 4: file/run 插件与默认预设

**Files:** 新增 app/plugins/file/{file,file_test}.go、app/plugins/run/{run,run_test}.go、app/presets/standard/{standard,standard_test}.go。

**Interfaces:**
- file Produces: `New() (launch.Source, error)`，kind `pluginkit/source/file`，Load 使用 configio.ReadFile，先检查 ctx；无常驻 reader。
- run Produces: `New(_ struct{}, deps Deps) (launch.Command, error)`，`Deps{Source launch.Source}`（现有注册约定第一参数为 config，第二参数才是 deps），kind `pluginkit/command/run`，Name 返回 run。
- standard Produces: `Register()` 与 `Graph() map[string]any`。Register 用 sync.Once 注册三个内置 kind；真实冲突沿用 registry panic，不 Lookup 后跳过。Graph 每次返回独立图：bootstrap CLI、defaultCommand=run、commands=[run(source=files)]、files=file。

- [x] **写测试**：`TestRunCommand` 覆盖 config.yaml/main、显式 --config/--root、空值/位置参数/未知参数、help 不 Load、成功仅 Load 一次、解码失败不 New、子作用域回收后命令返回、预取消不 IO。`TestDefaultGraphDetached` 修改一份图不能影响另一份；`TestRegisterOnceAndConflict` 用独立子进程覆盖并发/重复注册及预占同名 kind 的冲突。
- [x] **先失败验证**：`go test ./app/plugins/file ./app/plugins/run ./app/presets/standard`。
- [x] **实现**：命令用 flag.ContinueOnError 且禁止 flag 自动打印；使用固定安全 UsageError。读取后 configio.Decode，再直接 WithRoot[pluginkit.Runnable] 调 root.Run；不 import app、不跨图借用实例。只读 Source 必须是依赖，不能隐式回退文件源。
- [x] **验证**：上述测试及 `go test ./app/...` 通过，确认没有 app→run→app 包环。
- [x] **提交**：`feat(app): provide standard file and run plugins`。

## Task 5: Manager 的显式文档桥接

**Files:** 新增 manager/initial_document.go、initial_document_test.go；修改 manager/manager.go、manager/api.go。显式 root 和快照逻辑保持独立，旧 document.go 导入行为不变。

**Interfaces:**
- Produces: `FromYAMLWithRoot(data []byte, rootID string) (Document, error)`；`NewWithDocument(opts Options, doc Document) (http.Handler, error)`。
- Consumes: 现有 Document/PluginNode、routes、静态诊断；不依赖 app/launch。

- [x] **写测试**：`TestFromYAMLWithRoot` 覆盖 main 默认由调用方传入、多顶层共享节点、缺失/空 root、未知 kind 可导入而非法结构失败；`TestNewWithDocument` 覆盖 InitialYAML 冲突、输入深复制、重复 bootstrap 请求互不污染、未知 kind 静态诊断、业务 New/Run 均零。
- [x] **补数值断言并先失败**：用大于 2^53 的整数检查桥接内部与原 Document 相同，不经 JSON clone/float64 或 YAML 二次导入；不把 UI 的既有 JS 数值精度当作新增承诺。运行 `go test ./manager` 确认新 API 测试失败。
- [x] **实现**：复用解析节点逻辑，显式 root 不走唯一根推断。纯 Handler 初始化保存深复制文档；bootstrap response 优先使用该文档，旧 New 的 InitialYAML 路径保持原行为。深复制支持现有解析产物/map/slice/json.Number/time.Time 的实际类型，不用 JSON 编解码替代复制；显式拒绝自定义可变 Go 对象，调用方应先转为文档值；保留 Options 布局和回调。
- [x] **验证**：`go test ./manager` 通过，旧 FromYAML 自动推断及旧 New/Run API 测试保持。
- [x] **提交**：`feat(manager): support explicit initial document roots`。

## Task 6: 可选 Manager 命令和受管 HTTP 服务

**Files:** 新增 app/plugins/manager/{command,service,register}.go、command_test.go、service_test.go。

**Interfaces:**
- Produces: 命令 kind `pluginkit/command/manager` 的 `New(cfg Config, deps Deps) (launch.Command, error)`，命令 `Config{Addr string}`（默认 :8080）、`Deps{Source launch.Source}`；Name=manager，接受 --config/--root（默认 main）与 --help。
- Produces: 服务 kind `pluginkit/service/manager`，私有构造器 `newService(cfg serviceConfig) (*service, error)`，`serviceConfig{Addr string; InitialYAML []byte; RootID string}` 使用对应 json 标签；*service 实现 `Run(context.Context) error`、`Prepare(context.Context) error`、`Close(context.Context) error`；命令选择后创建仅含该根的子图，config 携带 Addr 与可选原始 YAML/显式 RootID，服务 New 内通过任务 5 纯 API 构造 Handler；原文使用 []byte 经配置序列化无损传递，不先转为 string。
- Produces: `Register()` 使用 sync.Once 注册两个 kind；本可选包 init 调 Register，允许显式空白 import。默认预设不引用本包。

- [x] **写命令测试**：`TestManagerCommandInputs` 覆盖不带 --config 空工作台、显式坏路径报错、root 不存在/多候选明确选择；help 不 Load/不创建服务。通过替身记录服务子图回收、仅有静态诊断、不自动写回、不构造/运行业务。
- [x] **写生命周期测试并先失败**：`TestServiceLifecycle` 用 127.0.0.1:0 的真实 listener 断言 New 不监听、Prepare 才绑定、Run 可取消、Close 释放端口并等 worker；占用端口 Prepare 失败可正常返回且不退出测试进程。`TestShutdownFailure` 用私有注入 seam 验证兜底 Close/等待与错误保留。运行 `go test ./app/plugins/manager`。
- [x] **实现**：服务 Prepare 使用 net.Listen 再后台 Serve；Run 只等 ctx/Serve 错误；Close 用独立的 5 秒 Shutdown 上下文，超时再强制 Close，等待 Serve 退出，保留真实 Shutdown/Close 错误（正常 http.ErrServerClosed 不报错）。不复用 manager.Run，不订阅信号、不 os.Exit。命令在读取后只传服务配置，避免不可序列化 Handler 进入图。
- [x] **验证**：`go test ./app/plugins/manager ./manager` 与 `go test -race ./app/plugins/manager` 通过；监听失败、提前取消与正常关闭无悬挂 worker。
- [x] **提交**：`feat(app): add optional managed Manager command`。

## Task 7: 接通最小进程宿主与错误分类

**Files:** 修改 app/main.go、main_test.go；新增 app/bootstrap.go、bootstrap_test.go；复用 signal_*.go，不增加第二个订阅点。

**Interfaces:**
- Consumes: standard.Register/Graph、configio.ReadFile/Decode、launch.Execute/UsageError、现有 notifyTermination。
- Produces（私有）: `parseBootstrapPrefix(args []string) (path string, rest []string, help bool, err error)`；未指定 path 用默认图，显式空值直接报错。
- 保留现有 runCLI(args, stdout, stderr) 测试接口；内部增加接受 Invocation 的宿主函数以便 Main 显式传 os.Stdin，测试不依赖真实 stdin。保留或薄适配旧 runCommand，避免无关测试改写。

- [x] **写解析表测试**：`TestBootstrapPrefix` 覆盖 --bootstrap FILE/=FILE、重复/空/缺值、遇首个其他参数停止、--config --bootstrap、--、相对 cwd、不自动发现/合并/递归；基础 --help/-h 不读取错误路径、不构造图。仅前缀位置识别基础 help，其余由 Launcher/命令处理。
- [x] **写退出矩阵并先失败**：`TestLaunchExitCodes` 覆盖宿主前缀错误=2、bootstrap IO/解析/构造错误=1、直接最外层 StageUse UsageError 且无清理错误=2、业务内部 UsageError=1、任何清理失败=1、实际宿主信号+纯取消=0、无信号取消/截止/晚到信号=1、成功/帮助=0；错误只输出一次。运行 `go test ./app`。
- [x] **实现**：Main 才调用 standard.Register，基础帮助可直接返回。固定读取前检查取消；预取消走 launch.Execute(ctx,nil,call)，读取失败保持失败，读取成功后由 WithRoot 再检查取消。最终分类仅检查本次 launch 的直接 OperationError，其 PrimaryError 必须直接为 *build.Error 且 StageUse，Err 直接为 *launch.UsageError；禁止用 errors.As 搜遍嵌套树判用法错误。沿用信号订阅释放机制。
- [x] **验证**：`go test ./app/...` 通过，原 Run/RunFile 默认值、nil ctx、错误链测试全部保持；确保无自定义图时旧合法 CLI 调用结果一致。
- [x] **提交**：`feat(app): launch default or explicit bootstrap graphs`。

## Task 8: 组合验收、文档与独立审查

**Files:** 新增 app/startup_integration_test.go、examples/app-startup/{main.go,bootstrap.yaml,config.yaml,README.md}；更新 README.md、app/doc.go；测试 fixture 放各自 testdata。

**Interfaces:** 只使用前述公开接口，不增加新协议。

- [x] **先写组合验收测试**：独立进程证明仅 import app/调用 Run 不登记新 kind；默认二进制无需 Manager，显式引入 Manager 的二进制可用但未加入 commands 就不可路由。自定义 bootstrap 同时含 run/manager 与哨兵 Source 时，help 零 IO/零业务 New/零端口；真实 run 先回收子图再回收 bootstrap。支持平台上用子进程真实信号验证仅一次订阅与退出码，其他平台保持编译和 context 测试。
- [x] **运行组合测试确认覆盖**：`go test ./app/... ./manager`，失败仅修复本设计范围，不借机改生命周期核心。
- [x] **补齐示例和说明**：展示无 bootstrap 的旧入口、自定义图、Manager 显式空白 import、root 与路径规则、基础/详细帮助、只读编辑与无热更新、回调保留但不配置化。示例的业务插件必须可编译运行，不依赖网络服务。
- [x] **最终验证**：Go 1.26.1 执行 `go test ./...`、`go test -race ./...`、`go vet ./...`、`git diff --check`；`GOOS=windows GOARCH=amd64 go build ./...` 检查非 Unix 编译。只记录实际运行结果，真实信号测试说明平台限制；无需因文档改动反复全量测试。
- [x] **独立审查**：实施完成后交一位未参与实现的审查者，提供设计、计划、基线到 HEAD 的 diff 与验证证据；重点查包环/注册副作用、help 惰性、跨图所有权、HTTP 退出和退出码矩阵。修复有效问题，按影响重跑验证；仍有重要问题不宣称完成。
- [x] **提交文档/验收**：`docs(app): document pluggable startup composition`。确认工作区只含授权变更；实现后的提交、推送与新 PR 按届时授权执行，本次计划不触发这些动作。

## 计划自检与交付约束

设计第 1–3 节范围由 Global Constraints 限制；第 4/9 节由任务 2/7 覆盖；第 5 节由任务 1/2 覆盖；第 6 节由任务 4/8 覆盖；第 7 节由任务 3/4 覆盖；第 8 节由任务 5/6 覆盖；第 10 节由各任务及任务 8 组合验证覆盖。

任务按 1→8 顺序推进；Manager 桥接与命令虽然可单测，仍纳入同一计划，因为最终交付是一个启动层组合。每个任务先验证新增测试失败，再完成最小实现和组件验证；只在该任务验证通过后提交。设计和计划文档可在实施首个提交一并纳入，不能遗失。

实施以用户后续明确授权为准；本轮已获实施、提交、推送和新 PR 授权，不包含合并 PR #4 或发布。独立审查修复与验证结果记录在执行账本及 PR 中。
