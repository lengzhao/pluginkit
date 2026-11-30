# Main Entry Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** 为 PluginKit 提供可选 main 根约定和通用启动器，让应用通过插件组合完成执行与退出。

**Architecture:** 根包定义 Runnable；新增 app 包提供 Run、RunFile、Main。内部复用 build.Open → Runtime.Use → Runtime.Close，只运行一次，不暴露更新入口。对现有生命周期错误补充阶段信息，保留原有 errors.Is/As 链及所有权规则。

**Tech Stack:** Go 1.26.1、标准库 context/errors/flag/os/signal、已有 gopkg.in/yaml.v3；不新增依赖。

**Spec:** `docs/superpowers/specs/2026-11-30-main-entry-design.md`（用户已确认）。

## Global Constraints

- “本次不提供热更新、文件监听、运行图替换、自动重启、动态加载 Go 插件，也不迁移 AgentKit 等下游应用。”
- “现有 Build、BuildInto、Open、Runtime 和配置语义保持兼容。”
- “通用启动器默认选择实例 ID main；RootID 或 --root 可以显式选择其他 ID。”
- “Run 是嵌入式入口：不读文件、不解析进程参数、不注册信号、不打印、不调用 os.Exit。”
- “每个 Close 获得独立、未被运行 context 取消的五秒 context，与现有 Runtime 一致。”
- “用法错误退出码 2；加载/构建/准备/执行/清理失败退出码 1；成功或正常信号退出码 0。”
- 不自动执行依赖的 Run，不自动 Collect/Wire，不更改现有 YAML 图格式；nil context 明确报错。
- 只做本计划文件范围内的修改，保护已有 main 分支超前提交和未跟踪 .codegraph/；执行前再次核对 Git 状态并按 worktree 技能隔离。当前计划阶段不创建工作树、不实现、不提交或推送。

## Review Focus

以下五项均已在所属任务中安排回归测试：

1. 信号取消与 Close 返回 context.Canceled 同时发生时，必须失败，不能被 errors.Is 掩盖（任务 1、4）。
2. 第一次信号后根 Run/Prepare 不返回时，第二次信号仍可终止进程（任务 4）。
3. YAML 多文档、嵌套重复键、非字符串键和顶层显式 ID，不能静默选择错误入口（任务 2、3）。
4. 根 Run panic 或返回前仍使用共享依赖时，不能死锁或提前关闭依赖（任务 2）。
5. --help、错误参数及正常快速返回路径不能留下进程级信号监听或多次打印错误（任务 4）。

## 文件结构与依赖

- 修改 `lifecycle.go`、`doc.go`：Runnable 协议及包导航。
- 修改 `build/errors.go`、`build/runtime.go`；扩展 `build/runtime_test.go`：准备/关闭阶段错误元数据，沿用现有受管理构建和清理。
- 新增 `app/doc.go`、`app/run.go`、`app/errors.go`、`app/run_test.go`：嵌入式执行与错误分类。
- 新增 `app/file.go`、`app/file_test.go`：严格单文档 YAML 加载。
- 新增 `app/main.go`、`app/signal_unix.go`、`app/signal_other.go`、`app/main_test.go`、`app/signal_unix_test.go`：参数、进程边界和信号测试。
- 新增 `examples/main/main.go`、`examples/main/plugins/plugins.go`、`examples/main/config.yaml`；修改 `README.md`：可运行示例与使用说明。

按任务 1 → 2 → 3 → 4 → 5 执行；每项先写失败测试、验证失败，再实现并验证。下文测试名和断言为验收约束，测试辅助类型由实现者用标准 testing 编写，不增加测试框架。每项通过后仅提交本项文件。

---

### Task 1: 执行协议与可识别的生命周期错误

**Files:** 修改 `lifecycle.go`、`build/errors.go`、`build/runtime.go`、`build/runtime_test.go`。

**Interfaces:**
- Consumes: 现有 `Preparer`、`Closer`、`build.Error`、`build.Open[T]`、`Runtime.Close()`。
- Produces: `pluginkit.Runnable interface { Run(context.Context) error }`；`build.StagePrepare Stage = "prepare"`、`build.StageClose Stage = "close"`；生命周期错误支持 `errors.As(err, *build.Error)` 并保留原始错误链。

- [x] **Step 1: 写测试。** `TestManagedLifecycleErrorMetadata` 验证 Prepare 失败和 Close 失败分别含 stage/ID/kind，`errors.Is` 能找到原始哨兵；Prepare 失败实例也关闭，后续清理继续。`TestManagedCancelAndCleanupError` 令 Prepare 返回取消、Close 返回取消，断言聚合中仍有 StageClose。通过已有 runtime 测试的事件记录方式新增 fixture，注册唯一 kind，避免覆盖全局 registry。
- [x] **Step 2: 验证失败。** `go test ./build -run 'TestManaged(LifecycleErrorMetadata|CancelAndCleanupError)' -count=1`；预期因新阶段常量缺失或缺少结构化元数据失败。
- [x] **Step 3: 最小实现。** 生命周期协议增加 Runnable。`managedRecord` 增加 kind 信息并在创建时记录；Prepare 及 Close 错误包装现有 `*build.Error`，填 ID、Use 和新 Stage。仅补错误元数据，不改变顺序、重建、五秒清理 context、聚合和重复 Close 行为。原有非生命周期错误保持原链。
- [x] **Step 4: 验证通过。** `go test ./build -count=1`，预期所有既有和新增测试 PASS。
- [x] **Step 5: 提交本项。** `git add lifecycle.go build/errors.go build/runtime.go build/runtime_test.go`，`git commit -m "feat: define runnable and identify lifecycle failures"`。

### Task 2: 一次性嵌入式执行入口

**Files:** 新增 `app/doc.go`、`app/run.go`、`app/errors.go`、`app/run_test.go`。

**Interfaces:**
- Consumes: 任务 1 的 Runnable、生命周期错误及 `build.Open[pluginkit.Runnable]`、`Runtime.Use(ctx, func(pluginkit.Runnable) error)`、`Runtime.Close() error`。
- Produces: `type Options struct { RootID string }`；`Run(ctx context.Context, graph map[string]any, opts Options) error`。
- 内部错误：`type phaseError struct { phase string; err error }`，实现 Error/Unwrap；`onlyCancellation(err error) bool` 供任务 4 使用，不导出。

- [x] **Step 1: 写根选择测试。** `TestRunRootSelection` 表驱动覆盖默认 main、显式根、顶层显式 id 不覆盖键名、缺失 main 不猜根、不支持的根类型、typed nil 根、未注册 kind、nil context 和预先取消；断言 nil context 不构造、预先取消保持 errors.Is(context.Canceled)，不可达实例不构造，依赖 Runnable 不自动 Run，根恰好一次。
- [x] **Step 2: 写生命周期测试。** `TestRunLifecycle` 用事件序列断言依赖 New/Prepare → 根 New/Prepare → 根 Run → 根 Close → 依赖 Close；共享依赖一次关闭；根正常返回后其运行 context 在 Close 前已取消，而 Close 的 context 未取消、deadline 约为五秒。`TestRunFailureCleanup` 覆盖 New/Prepare/Run 错误、运行中取消、根收到取消但返回 nil、业务错误与清理错误聚合、失败 Prepare 实例清理、Close 失败不跳过其他实例。
- [x] **Step 3: 写异常边界测试。** `TestRunWaitsBeforeClose` 使用 channel 屏障断言取消后 Run 未返回时没有 Close；释放屏障后能退出。`TestRunPanicCleanup` 在测试边界 recover，断言原 panic 传播且 Close 已执行。`TestOnlyCancellation` 覆盖 nil、纯取消、包装取消、多取消 join、取消+业务错误、StageClose 内取消、StageValidate 内取消；仅运行/准备期间纯取消可判为取消，任何清理失败和校验失败都不能判为正常取消。
- [x] **Step 4: 验证失败。** `go test ./app -run 'Test(Run|OnlyCancellation)' -count=1`；预期缺少 API/实现而失败。
- [x] **Step 5: 实现 Run。** nil context 拒绝；空 RootID 默认 main；创建派生可取消 context。Open 成功后以 defer 统一取消再 Close，并聚合普通返回的运行/清理错误；Open 失败不重复清理。完整根 Run 放在 Use 回调内，禁止在回调内 Close；运行结束先检查派生 context 的错误，再主动 cancel，防止把成功返回误判为取消。Run panic 的 defer 清理后原样传播，不新增 recover 转换策略。
- [x] **Step 6: 实现错误分类。** app 用 phaseError 标记 open/run/close 等阶段并保留 Unwrap；仅在上下文确已取消时归一化根 nil 返回。onlyCancellation 递归检查 `Unwrap() []error` 和 `Unwrap() error` 的所有分支，遇 app close 或 build StageClose/非运行非准备错误即拒绝，不用一次 errors.Is 对聚合错误下结论。Open 阶段取消后的清理错误由任务 1 元数据识别。此辅助函数只判断错误组成，任务 4 还必须确认确实收到进程信号。
- [x] **Step 7: 验证通过。** `go test ./app ./build -count=1`；预期全部 PASS，channel 测试有测试超时保护，不靠长 sleep 判断顺序。
- [x] **Step 8: 提交本项。** `git add app/doc.go app/run.go app/errors.go app/run_test.go`，`git commit -m "feat: add managed application run entry"`。

### Task 3: 严格配置文件入口

**Files:** 新增 `app/file.go`、`app/file_test.go`。

**Interfaces:**
- Consumes: 任务 2 的 `Options`、`Run`、`phaseError`。
- Produces: `RunFile(ctx context.Context, path string, opts Options) error`；内部 `loadGraph(path string) (map[string]any, error)`。

- [x] **Step 1: 写测试。** `TestRunFileFormats` 用 t.TempDir 写单文档 YAML、JSON 和任意后缀文件，断言可执行同一根；大整数 9007199254740993 到达插件 int64 Config 后保持精度。`TestRunFileRejectsInvalidDocuments` 表驱动覆盖空白、null、空对象、序列/标量顶层、顶层与嵌套重复键、非字符串 map key、两个文档（含第二个空文档）、尾部语法错误；不构造任何实例。空对象可解析，但因缺 main 报图错误。`TestRunFileErrors` 覆盖不存在文件、nil context、预先取消，断言包装阶段与 errors.Is/As 链。
- [x] **Step 2: 验证失败。** `go test ./app -run TestRunFile -count=1`；预期缺 RunFile/加载函数失败。
- [x] **Step 3: 实现。** 使用已有 yaml.v3 Decoder 解码 Node；校验顶层 mapping，递归检查 map key 为字符串、重复键，跟踪 alias 已访问节点避免循环校验；随后解码为 map[string]any，不经 float64 JSON 中转。第二次 Decode 必须严格 io.EOF，否则额外文档报错；不使用只读首文档的 Unmarshal。RunFile 在访问文件前拒绝 nil/已取消 context，对加载和解析错误标记阶段后交给 Run；不做插值、合并或后缀识别。
- [x] **Step 4: 验证通过。** `go test ./app -run 'TestRun(File|RootSelection)' -count=1`；预期 PASS。
- [x] **Step 5: 提交本项。** `git add app/file.go app/file_test.go`，`git commit -m "feat: load strict single-document app configuration"`。

### Task 4: 命令行、信号与退出码

**Files:** 新增 `app/main.go`、`app/signal_unix.go`、`app/signal_other.go`、`app/main_test.go`、`app/signal_unix_test.go`。

**Interfaces:**
- Consumes: 任务 2/3 的 RunFile、Options、onlyCancellation。
- Produces: `Main()`；内部 `runCLI(args []string, stdout, stderr io.Writer) int`；`notifyTermination(ctx context.Context) (context.Context, func(), func() bool)`，返回派生 context、释放并等待监听 goroutine 完成的函数、是否收到信号的查询函数。释放可重复调用。

- [x] **Step 1: 写参数测试。** `TestCLIArguments` 验证默认 config.yaml/main、显式路径/根、--help 为 0 且不读配置、未知参数/位置参数/缺值/显式空值为 2；加载和运行失败为 1，成功为 0。通过 flag.FlagSet 的 ContinueOnError 模式，固定输出归属：help 到 stdout，用法及运行错误到 stderr；错误仅输出一次，不回显配置或环境。错误参数优先于任何配置加载。
- [x] **Step 2: 写子进程 fixture。** 测试 binary 的 helper test 按环境选择根行为并调用 Main；仅显式标记的子进程进入 fixture，避免普通测试 os.Exit。准备阶段或 Run 输出 ready 标记，父进程读到后才发信号；父进程有超时、清理和回收保证。
- [x] **Step 3: 写信号测试。** `TestMainSignalExit` 分别验证 SIGINT/SIGTERM：纯取消为 0、根取消后返回 nil 为 0、独立业务错误为 1、Close 错误为 1、Close 返回 context.Canceled 仍为 1、Prepare 取消加回收错误为 1。`TestMainSecondSignalTerminates` 用不协作 Run 和不协作 Prepare 两种 fixture，第一次信号后观察 context 取消标记，再发第二次信号，断言子进程被信号终止。`TestSignalSubscriptionReleased` 验证正常完成和首次信号均释放监听且监听 goroutine 可 join；首次信号路径只有恢复默认处理完成后才取消派生 context，避免取消标记与第二次信号测试竞态。
- [x] **Step 4: 验证失败。** `go test ./app -run 'Test(CLI|Main|Signal)' -count=1`；预期缺 Main/CLI/信号实现而失败。
- [x] **Step 5: 实现 CLI。** Main 仅 `os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr))`，所有 defer 位于 runCLI 内，保证 os.Exit 前释放。flag.FlagSet 默认 config.yaml/main，校验空值和多余位置参数，help/用法错误路径不注册信号。调用 RunFile 后聚合结果；仅 signalReceived && onlyCancellation(err) 可把非 nil 错误归为 0，其他非 nil 都为 1。
- [x] **Step 6: 实现信号。** Unix build tag 文件监听 os.Interrupt/syscall.SIGTERM，其他平台仅监听 os.Interrupt；共用统一接口。首次收到信号先 signal.Stop 恢复默认处理，再记录 received 并取消；结束时 stop/cancel 并 join 监听 goroutine，不用关闭仍可能投递的信号 channel。使用同步原语保护 received，不假定事件循环调度顺序。非 Unix 不编译 Unix 信号测试。
- [x] **Step 7: 验证通过。** `go test ./app -count=1` 和 `go test -race ./app -count=1`；预期 PASS，无数据竞争。子进程只向自己派生的 PID 发信号，不向测试进程或进程组发信号。
- [x] **Step 8: 提交本项。** `git add app/main.go app/signal_unix.go app/signal_other.go app/main_test.go app/signal_unix_test.go`，`git commit -m "feat: add app CLI and graceful signal handling"`。

### Task 5: 可运行示例、文档与整体验收

**Files:** 新增 `examples/main/main.go`、`examples/main/plugins/plugins.go`、`examples/main/config.yaml`；修改 `README.md`、`doc.go`。

**Interfaces:**
- Consumes: `pluginkit.Runnable`、`app.Main`、`app.RunFile` 及已有 Register。
- Produces: 可用 `go run ./examples/main --config examples/main/config.yaml` 执行的一次性示例。

- [x] **Step 1: 添加示例。** main.go 仅导入 app、空白导入 examples/main/plugins，再调用 app.Main。插件包提供一个简单 root 和一个依赖，注册独立 kind；根实现 Run(ctx) 打印依赖提供的文本后返回，演示 Prepare/Close 顺序，不启动服务、不新增编排框架。config.yaml 使用普通 main 根及内联依赖。
- [x] **Step 2: 补文档。** README 新增 opt-in 通用入口、根选择规则、RunFile 嵌入方式、CLI 参数/退出码、Run 退出与资源所有权、编译时引入插件、无自动 Wire/热更新说明；保留现有 Build 和 Runtime 文档。doc.go 增加 Runnable 和 app 包导航。
- [x] **Step 3: 格式及静态检查。** 对本次 Go 文件执行 gofmt；`git diff --check`、`go vet ./...`，预期无诊断。明确检查未跟踪的新文件，不仅检查 tracked diff。
- [x] **Step 4: 全量验证。** `go test ./... -count=1`、`go test -race ./... -count=1`，预期所有既有和新增测试 PASS。若资源/平台限制阻止 race，记录具体限制，不宣称已通过。
- [x] **Step 5: 真实示例验证。** `go run ./examples/main --config examples/main/config.yaml` 为 0 且输出预期事件；`go run ./examples/main --help` 输出用法。实际进程退出码由任务 4 的测试 binary 子进程断言，不能用 go run 的包装退出码替代。
- [x] **Step 6: 提交本项。** `git add examples/main/main.go examples/main/plugins/plugins.go examples/main/config.yaml README.md doc.go`，`git commit -m "docs: demonstrate the generic main plugin entry"`。

## 自检与交付

计划已逐项对照确认稿：配置与可选根落在任务 2/3；统一接口和所有权在任务 1/2；CLI、信号和退出码在任务 4；使用边界和兼容说明在任务 5。未安排任何 Update、文件监听、内置服务组合或下游迁移。

执行结束应报告改动、验证命令与结果、提交状态及未验证的平台；未经进一步授权不推送、不发布版本。计划本身不代表这些实现或验证已经完成。


## 执行结果（2026-11-30）

五项任务已在 `codex/pluginkit-main-entry` 本地实施、分项提交；未推送、未合并、未发布。
`go test ./... -count=1`、`go test -race ./... -count=1`、`go vet ./...` 和示例执行均通过。信号行为实测平台为 macOS arm64；非 Unix 分支未做真实平台验证。

独立整分支审查发现三项 Important，均有失败回归测试并已修正：

- 晚到的取消不能追认此前失败：`TestRunLateCancellation` 分别覆盖根执行与 Prepare 回滚；`build.Error.ContextError()` 保存 Prepare 失败时的 context 状态，保持现有 Error struct 布局。
- 合法 JSON Unicode 代理对：`TestRunFileJSONUnicode`；有效 JSON 使用标准解码器，UseNumber 保留整数，token 解析保留递归重复键校验。
- YAML 错误泄露配置值：`TestRunFileSafeDiagnostics`、`TestCLIParseDiagnosticSafe`；公共解析摘要不含原值，Unwrap 保留底层错误。

审查提出的 typed nil 分类器崩溃按实际进程影响提升为 Important 并修复：`TestOnlyCancellationTypedNil` 及 SIGINT/SIGTERM 子进程测试已 RED→GREEN。修复后重新通过全量、race 和 vet；未再次委派审查。

三项原非阻塞小项已按用户后续要求全部完善：根 Run 的业务错误诊断附 ID/kind；支持 YAML 字符串别名键并按解析后的键检查重复；README 和设计说明补充非 Unix/既有订阅者的信号限定。后续信号默认行为会受操作系统、继承的忽略状态和其他订阅者影响；本实现仅释放自己的订阅。

执行决定：隔离工作树从管理目录移入 code 可写目录，避免反复提权（仅路径变化）；Go 命令临时启用 checksum 服务（需要访问该服务）；沿用顶层键名作为 ID（不新增顶层 id 别名）；Go 缓存放在临时目录（首次编译较慢）；取消来源用新增 ContextError 方法表达，避免改变现有 Error struct 布局（增加一层保留 Unwrap 的内部错误包装）；typed nil 崩溃按重要问题修复（额外回归覆盖）。


### PR 收尾补充

- `TestRunErrorIdentity` 已 RED→GREEN，覆盖 map 与 PluginUse 根配置及 errors.Is/As 链。
- `TestRunFileStringAliasKeys` 已 RED→GREEN；额外覆盖别名/字面量重复键、非字符串和集合目标拒绝，构建前失败。
- 远端 main 仍在 360eb3c；本 PR 同时包含已存在的 da26c3e 受管理运行图前置提交，入口本身不调用 Update、不启用热更新。
