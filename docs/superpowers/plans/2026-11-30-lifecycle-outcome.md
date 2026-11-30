# Lifecycle Core and Operation Outcome Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement sequentially in this chat, following the user's existing execution preference; perform one independent whole-branch review at the end. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** 共享受管理图的构造、所有权和回收逻辑，用记录好的失败结果支撑静态入口及 CLI，保持现有生命周期和兼容语义。

**Architecture:** 私有生命周期核心留在 build 包，Runtime 负责比较、锁和发布。新增 WithRoot 静态作用域入口与 OperationError，app 改用作用域入口，旧 API 通过适配器消费同一事实记录。

**Tech Stack:** Go 1.26.1、标准库 context/errors/reflect/sync/testing，现有 yaml.v3；不新增依赖。

**Spec:** `docs/superpowers/specs/2026-11-30-lifecycle-outcome-design.md`，方案 B、WithRoot 和 OperationError 已获用户确认。

## Global Constraints

- “New/Prepare 依赖优先；所有可达配置在首个 New 之前完成静态检查及配置校验。”
- “Prepare 失败的实例也回收；New 返回 error 的资源由该 New 自行清理。”
- “Close 消费者优先、共享实例只关闭一次、失败后继续关闭其他实例。”
- “每个 Close 独立的五秒 background context，协作式截止；不改变现有清理策略。”
- “原有 Build/BuildInto 不自动调用 Prepare/Close，不改变其一次性装配行为。”
- “Open/Use/Update/UpdateInstance/Close、RootInfo、UpdateReport、build.Error 及 ContextError 继续兼容。”
- 初始化失败先回滚再释放静态派生 context；完整图准备后的退出先取消作用域 context 再 Close。Runtime staging/转移不得自动取消调用方的准备 context。
- 保留 PR #3 的快照、命名指针、NaN、私有引用、循环/复制预算和构造实参释放语义；静态路径不用比较快照。
- 不引入 Session/Start/Stop/Wait、引用计数、全局桥接注册、新配置语法、监听/自动重启或新热更新协议。
- 不修改解析器、信号订阅或 CLI 参数。保留安全诊断、错误链与退出码 0/1/2。
- 用户后续已授权顺序实现、独立审查、验证、推送和新 PR。执行基准为 main ba69acd，使用独立分支 codex/pluginkit-scoped-lifecycle。

## Review Focus

1. 初始化回滚与正常退出的 context 取消时序不同；候选发布成功不能停止 Prepare 启动的活动工作（任务 2–4）。
2. 复用对象只借用、不回滚；发布转移与旧 Use 排空不能产生重复 owner 或重复 Close（任务 2–3）。
3. 子操作、legacy build.Error、typed nil 及混合 join 不能被降格为正常取消；晚到信号不能追认此前失败（任务 1、4–5）。
4. RunFile 读文件前取消、纯清理失败、旧 API 直接 sentinel 与 ContextError 的兼容不能在适配中遗漏（任务 1、3–5）。
5. 静态特殊配置不需要快照，但仍要保持整图预检查、输入隔离和不可达定义有效性规则；性能不能仅由代码行数推断（任务 3–4、6）。

## 文件与依赖

- 新增 `build/outcome.go`、`build/operation_error.go` 与对应测试：失败事实、分类、公开操作错误、legacy 适配。
- 新增 `build/owner.go`、`build/owner_test.go`：拥有记录、逆序回收和转移。
- 新增 `build/managed.go`、`build/runtime_plan.go`、`build/managed_test.go`；修改 `build/runtime.go`：共享预检查/构造与 Runtime 策略分离。
- 新增 `build/with_root.go`、`build/with_root_test.go`：静态作用域入口。
- 修改 `build/errors.go`，保留公开字段布局和 Prepare ContextError 语义；新增 StageUse = "use"。
- 修改 `app/run.go`、`app/errors.go`、`app/main.go`、`app/file.go` 及对应测试：迁移与展示适配。
- 修改 `README.md`、`build/doc.go`、`app/doc.go`、`docs/runtime-update.md`；新增 `build/with_root_benchmark_test.go`：契约和性能验证。

按任务 1 → 2 → 3 → 4 → 5 → 6 执行。每项先测试后实现；特征测试若在旧实现已通过，记录为行为基线，不伪造失败。新增能力的测试必须观察 RED→GREEN。每项按明确文件列表提交，独立审查覆盖最终整分支。

## 内部接口约定

以下内部名称用于固定任务衔接，不作为新的公开 API。具体字段排布可由执行者按现有习惯实现，必须以原始 cause、阶段/身份和失败时的 context 快照为唯一事实来源。

- `failureRecord`：阶段/字段/ID/kind、原始 cause、失败时 context.Err、来源角色与冻结的取消分类。已存在的 build.Error 不丢失；原始 cause 和阶段包装只由同一记录派生。
- `operationOutcome`：`primary *failureRecord`、`cleanup []failureRecord`。提供 `legacyError() error` 与 `operationError() error` 两种边界适配；成功返回 nil。
- `failureRole` 区分框架 context 检查、Prepare、根回调、普通失败和清理；构造/校验失败不能因为包裹 Canceled 就变为协作取消。
- `captureFailure(meta failureMeta, cause error, contextErr error, role failureRole) failureRecord` 在源头归因。`failureMeta` 保留阶段/身份及旧 API 是否原样返回 cause 的信息，确保已有直接 sentinel 不被无条件包装。
- `recordOwner` 拥有有序 `[]*managedRecord`；`add(*managedRecord)` 接管新实例，`close() []failureRecord` 逆序关闭一次并缓存结果，`take() []*managedRecord` 转移全部记录并清空自身所有权。
- `partitionOwnership(old, candidate *recordOwner, nextOrder []*managedRecord) (active, retired *recordOwner)` 在发布锁内执行，按记录身份分区，不按业务值相等判断。它不运行插件、不失败、不取消 context。
- `prepareRootPlan[T](rootID string, defs map[string]config.PluginUse) (*plan, error)` 复用现有逐节点检查顺序，准备构造参数；不创建比较快照。
- `prepareManagedPlan[T]` 继续原签名，在共同预检查后添加 Runtime 比较快照；不可复制配置保留旧的构造期独立准备回退。
- `stagedGraph[T]` 保留根、实例索引及仅拥有本次新建记录的 owner；`stageRoot[T](ctx context.Context, p *plan, borrowed map[string]*managedRecord, live []*managedRecord) (*stagedGraph[T], *failureRecord)` 即使失败也返回可回收的非 nil staging。核心不自动回滚、不管理 context 生命周期、不计算更新变化。

---

### Task 1: 失败事实与 OperationError

**Files:** 新增 `build/outcome.go`、`build/operation_error.go`、`build/outcome_test.go`、`build/operation_error_test.go`；修改 `build/errors.go`。

**Interfaces:**
- Consumes: 现有 Stage、Error、InstanceError、Prepare ContextError，以及上节的内部记录约定。
- Produces: `StageUse Stage = "use"`、`OperationError`，及 `PrimaryError() error`、`CleanupErrors() []InstanceError`、`CancellationOnly() bool`、`Unwrap() []error`、`Error() string`；内部 captureFailure/operationOutcome。

- [x] **Step 1: 编写失败测试。** `TestOperationErrorViews` 构造一个业务哨兵主因与两个清理哨兵，断言 errors.Is 全部可达，主因和清理按来源顺序呈现；CleanupErrors 的 Err 是带 StageClose/ID/kind 的 build.Error；修改返回列表条目不改内部记录。`TestOperationErrorNilReceiver` 断言所有方法安全、CancellationOnly=false。`TestOperationErrorUnwrapNoDuplicate` 断言每个逻辑失败只出现一次，不同时挂一个 joined error 和原列表。
- [x] **Step 2: 编写取消分类测试。** `TestCaptureFailureCancellation` 覆盖 ctx 有效时主动 Canceled、ctx 已取消时纯 Canceled、包装/纯 join、混合业务 join、DeadlineExceeded、所有 Close 错误、普通构造/校验错误。`TestNestedCancellationReporter` 覆盖嵌套 OperationError、外层 join 其他失败、返回 false 的展示 reporter、legacy StageClose/Construct/Validate 和合法 Prepare 快照、typed nil。外层 context 未取消时，即使内层纯取消也必须失败。
- [x] **Step 3: 验证 RED。** `go test ./build -run 'Test(OperationError|CaptureFailure|NestedCancellationReporter)' -count=1`；预期新类型/方法缺失或断言失败。
- [x] **Step 4: 实现记录及视图。** 分类只发生在 captureFailure；对 cause 的每个 join 分支检查，遇已有 `CancellationOnly() bool` 使用其冻结结果，legacy build.Error 的阶段兼容留在 build 内部。先做本次来源角色与 context 快照门控，不能信任内层 reporter 代替外层事实。OperationError 字段私有、nil receiver 安全；展示/Unwrap 不读取当前 ctx。legacyError 保留原样返回和现有阶段包装；不修改旧 Error 的字段布局或 ContextError 职责。
- [x] **Step 5: 验证 GREEN。** 运行上述定向测试和 `go test ./build -count=1`；预期 PASS。
- [x] **Step 6: 提交。** 提交本项 5 个明确文件，消息 `feat(build): record operation failures and expose operation errors`。

### Task 2: 资源所有者与逆序回收

**Files:** 新增 `build/owner.go`、`build/owner_test.go`；修改 `build/runtime.go` 的关闭辅助函数。

**Interfaces:**
- Consumes: Task 1 的 failureRecord/operationOutcome；现有 managedRecord、Closer 和 isNil。
- Produces: recordOwner 的 add/close/take、partitionOwnership；旧 `closeRecords` 暂作为兼容适配入口，清理错误统一由记录派生。

- [x] **Step 1: 写 owner 测试。** `TestOwnerCloseOnceReverseOrder` 使用两个有事件记录的真实 Closer，顺序必须 consumer→dependency；第一个报错也继续，重复 close 不再次调用并返回首次事实。`TestOwnerCleanupContext` 断言每个 Closer 获得独立、未取消、约五秒 deadline 的 background context。`TestOwnerTakeDisarmsClose` 转移后源 owner 不关闭记录，接收方只关闭一次。
- [x] **Step 2: 写转移测试。** `TestOwnershipPartition` 构造 old={reused,retired}、candidate={new}、nextOrder={reused,new}；转移不运行 Close；源 owner 不再拥有记录；retired 只关闭 retired，active 按新依赖顺序逆序关闭 new/reused，各一次。内部测试明确拒绝/暴露重复 nextOrder、来源不明或丢失 candidate 记录的程序不变量破坏，不把它们变成可恢复的发布失败。
- [x] **Step 3: 验证 RED。** `go test ./build -run 'TestOwner|TestOwnershipPartition' -count=1`；预期新核心缺失。
- [x] **Step 4: 实现 owner。** 无第二套锁、无引用计数、无 goroutine。记录身份分区；分配/准备工作放在发布前，锁内只做不会调用插件的所有权转移。清理按源 owner 的顺序，记录 StageClose/ID/kind 和原始 cause。兼容 closeRecords 返回的 InstanceError.Err 仍是原始清理 cause，返回 error 仍有阶段注解。
- [x] **Step 5: 验证 GREEN。** 运行定向测试及 `go test ./build -count=1`；保留既有 cleanup/repeated Close 测试，预期 PASS。
- [x] **Step 6: 提交。** 仅提交本项文件，消息 `refactor(build): centralize owned resource cleanup`。

### Task 3: 共同构建核心与 Runtime 所有权适配

**Files:** 新增 `build/managed.go`、`build/runtime_plan.go`、`build/managed_test.go`；修改 `build/runtime.go`、`build/runtime_test.go`、`build/snapshot_test.go`；必要时修改 `build/graph.go` 保留暂存数据职责。

**Interfaces:**
- Consumes: Tasks 1/2 的记录和 owner；现有 construct、compileRootPlan、prepareConfig、snapshotConfig、sameObject。
- Produces: prepareRootPlan、stageRoot、stagedGraph；现有 prepareManagedPlan 签名不变；managedGraph 增加活动 owner；Runtime 公共方法不变。

- [x] **Step 1: 固定兼容基线。** 运行现有 `TestRebuild*`、`TestManaged*`、`TestRuntimeRootInfo`、`TestSnapshot*`，记录原有失败顺序/报告/错误链。新增 `TestManagedSharedStageBorrowing`：构造/Prepare/类型失败只回收新对象，复用实例仍可 Use。新增 `TestRuntimePublicationKeepsPreparationContext`：Prepare 保存准备 context，成功 Open/Update 后 context 不会因 staging/转移自动取消。
- [x] **Step 2: 固定转移与错误语义。** 新增 `TestRuntimeOwnershipAcrossPublication` 验证 gate 排空前不 Close、转移后旧 owner 不再关复用对象、旧清理不阻塞新 Use、最终 Close 各一次。新增 `TestRuntimeLegacyOutcomeCompatibility` 覆盖准备失败的 ID/kind/ContextError、CleanupErrors 原始 cause、报告 Failure 是否存在、旧直接 ErrClosed/Canceled 返回分支。沿用既有发布前取消和发布后清理失败仍 Committed=true 的测试。
- [x] **Step 3: 引入共同预检查。** 实现 prepareRootPlan，保持现有每节点 config→deps 检查顺序和首错阶段；现有 parseGraph/copyDefinitions 输入规范化不删。prepareManagedPlan 调共同预检查后才添加快照；保留不可复制值的旧回退，不能把静态优化套到 Runtime 比较规则。
- [x] **Step 4: 引入 stageRoot。** 新节点依赖优先构造，先按现有规则拒绝 live/candidate 别名再接管；接管后才动态类型检查/Prepare。借用记录只进入实例索引。失败时冻结记录并交回 owner，由调用方决定回滚时序；所有出口清空 p.steps 的 preparedConfig，包括借用节点和 panic 路径，延续 PR #3 行为。
- [x] **Step 5: 适配 Runtime。** 将变更计算留在 runtime_plan.go，使用显式 borrowed/created/retired 集合。Open 失败关闭 staging 新对象；Update 发布前失败保持旧图；gate 内检查取消后转移，发布后只关 retired；无变化更新只保存 definitions，不转移旧 owner。用同一 outcome 生成 legacy error/UpdateReport，不永久保存一份独立 joined error。保留所有锁的持有范围及 RootInfo 语义，不改变 Runtime.Use 的原样回调错误返回。
- [x] **Step 6: 验证。** 新共同核心接口测试先 RED 后 GREEN；纯特征测试允许改前通过并作为基线。`go test ./build -count=1` 和 `go test -race ./build -count=1` 均须 PASS；尤其保留 prepared 参数释放、命名指针、NaN、私有引用和循环预算测试。
- [x] **Step 7: 提交。** 仅提交本项文件，消息 `refactor(build): share managed staging and preserve runtime ownership`。

### Task 4: WithRoot 静态作用域入口

**Files:** 新增 `build/with_root.go`、`build/with_root_test.go`。

**Interfaces:**
- Consumes: prepareRootPlan、stageRoot、recordOwner、operationOutcome/OperationError；不依赖 Runtime 的构造/更新/发布。
- Produces: `WithRoot[T any](ctx context.Context, graph map[string]any, rootID string, use func(context.Context, T) error) error`；所有非 nil 返回均为本次外层 OperationError。

- [x] **Step 1: 写基本契约测试。** `TestWithRootLifecycle` 断言整图检查在首个 New 前、依赖 New/Prepare 在根前、回调一次、逆序清理、共享一次、StageUse 的根 ID/kind 和 errors.Is/As。`TestWithRootArguments` 覆盖 nil 回调/空 rootID（先检查参数、构造零次）、nil ctx 沿用 build 的 Background 约定、不默认 main、预先取消不构造。原本无效的不可达定义和不可序列化定义仍失败，调用方配置保持隔离。
- [x] **Step 2: 写时序测试。** `TestWithRootContextOrder` 分别断言初始化失败回滚时准备 context 尚未被包装层取消、Close 完成后才取消；完整图使用结束时先取消运行 context 再 Close；清理 context 始终独立。`TestWithRootCancellationBeforeCallback` 在最后一个 Prepare 取消 parent，回调零次、清理一次、外层纯取消成立。
- [x] **Step 3: 写失败矩阵。** `TestWithRootOutcomeMatrix` 覆盖构造/准备/动态类型失败、回调失败、仅清理失败、取消与 nil 返回、主动 Canceled、DeadlineExceeded、取消+业务、取消+清理、typed nil。`TestWithRootLateCancellation` 在 Close 中才取消 parent，既有主动 Canceled 不改判。`TestWithRootPanicCleanup` 在测试边界 recover，原回调 panic 传播且先清理，不新承诺 Close panic 后继续回收。
- [x] **Step 4: 验证 RED。** `go test ./build -run TestWithRoot -count=1`；预期缺少新入口。
- [x] **Step 5: 实现入口。** 参数检查后归一化 ctx，派生 scope ctx；使用现有完整定义规范化和共同预检查，静态不做快照、不创建 UpdateReport/Runtime/复用策略。初始化失败先 Close 新 owner 后 cancel；完整图后安装 cancel→close 的 defer，检查 ctx 后调用回调。先快照回调返回时 context，再主动 cancel；返回 nil 且已取消时补入该错误。失败最终统一返回 operationError 视图，成功 nil，panic 不转 error。
- [x] **Step 6: 验证 GREEN 并提交。** `go test ./build -count=1`、`go test -race ./build -count=1` 均 PASS 后，提交本项文件，消息 `feat(build): add scoped root execution`。

### Task 5: app 与 CLI 迁移

**Files:** 修改 `app/run.go`、`app/errors.go`、`app/main.go`、`app/file.go`；修改 `app/run_test.go`、`app/main_test.go`、`app/signal_unix_test.go`、`app/file_test.go`。

**Interfaces:**
- Consumes: WithRoot、OperationError 的既定方法、StageUse。
- Produces: app.Run/RunFile/Main 原签名；私有展示包装实现 `CancellationOnly() bool`，只转发直接包装的本次 OperationError；参数/加载/解析错误为 false。新增私有 `outerOperation(err error) *build.OperationError`，仅检查直接返回值或本层展示包装，不能使用遍历任意业务树的 errors.As。

- [x] **Step 1: 写集成回归。** `TestRunExposesOuterOperation` 断言 errors.As 可取外层 OperationError，StageUse 展示为 run，ID/kind 及原 cause 保留。`TestRunNestedOperationFailure` 让根返回“内层纯取消 + 业务失败”以及内层清理失败，父 context 已取消时仍不得外层纯取消；父有效时内层纯取消也应失败。`TestRunFilePreCanceledOperation` 断言预先取消产生本次外层操作错误、不读不存在文件、DeadlineExceeded 保留且不是正常信号取消。
- [x] **Step 2: 覆盖 CLI 窗口。** 扩展真实 helper 子进程，按已有 ready/管道或 channel 屏障驱动，覆盖读文件前已取消、准备取消、回调取消/nil、晚到信号、混合业务/清理失败、typed nil 和嵌套操作；分别验证 0/1/2。只对自己派生 PID 发信号，不改变订阅实现，不用 sleep 猜时序。可提取接收 ctx/received 的私有 CLI 执行边界，保留一个实际信号子进程覆盖，测试不能另写一套退出码算法。
- [x] **Step 3: 验证 RED。** `go test ./app -run 'TestRunExposesOuterOperation|TestRunNestedOperationFailure|TestRunFilePreCanceledOperation' -count=1`；预期旧 Run 尚未提供外层结构化结果。
- [x] **Step 4: 迁移 Run/RunFile。** Run 保留 nil ctx、默认 main，调用 WithRoot 的回调 root.Run(scopeCtx)。删除 Open/Use/Close 编排、called、contextErr 归因字段和 app 对整棵框架错误树的分类；展示包装只格式化已记录事实。RunFile 的 nil ctx 校验仍在 IO 前；若 ctx 已取消，调用 `Run(ctx, nil, opts)` 走作用域的提前取消分支，不读文件、不构造、不调用根；其他文件路径保持原状。
- [x] **Step 5: 迁移退出策略。** CLI 使用 outerOperation(err) 的冻结 CancellationOnly 和本启动器 received 状态决定正常取消，不扫描业务内部 OperationError。展示包装的同名只读方法只转发直接外层结果，使 build 处理子调用时无需 import app。旧 helper-only 分类测试替换为真实操作路径测试，不删除其业务覆盖；加载/解析/参数错误继续各自失败，最终只打印一次。
- [x] **Step 6: 验证 GREEN 并提交。** `go test ./app ./build -count=1` 与 `go test -race ./app ./build -count=1` 均 PASS；保留既有信号二次终止、诊断脱敏、输入 ID 和晚到取消测试。提交本项文件，消息 `refactor(app): consume scoped operation outcomes`。

### Task 6: 文档、性能与整分支验收

**Files:** 修改 `README.md`、`build/doc.go`、`app/doc.go`、`docs/runtime-update.md`；新增 `build/with_root_benchmark_test.go`；更新本计划执行记录。

**Interfaces:**
- Consumes: 已完成的 WithRoot/OperationError 与现有公开 API。
- Produces: 使用说明、可重复的静态/Runtime 对比基准和最终验证证据。

- [x] **Step 1: 补文档。** 说明回调借用范围、两种初始化/使用结束取消时序、OperationError 视图、原始错误链、ContextError 兼容、清理期限和 Runtime 角色。明确 WithRoot 不暴露更新句柄，普通 Build 不自动管理生命周期，信号和解析规则不变。
- [x] **Step 2: 性能验证。** `BenchmarkScopedRootLifecycle` 在相同图/回调上分别运行 WithRoot 与 Open→Use→Close；包括 flat、嵌套依赖、私有引用/NaN 等静态无需快照的配置。运行 `go test ./build -run '^$' -bench 'BenchmarkScopedRootLifecycle|BenchmarkManagedConfigPreparation' -benchmem -count=3`。记录原始 ns/B/allocs 和 fixture，不承诺固定百分比；检查静态代码路径不创建 Runtime、变更报告或比较快照，动态基准明显退化则调查后再验收。
- [x] **Step 3: 完整验证。** gofmt 本次 Go 文件；`git diff --check`、`go test ./... -count=1`、`go test -race ./... -count=1`、`go vet ./...` 均 PASS。执行 main 示例及 --help；保留 TestManagedPlanReleasesConstructorArguments、快照分配预算和已有 manager/config 测试。仅交叉编译不能称为非 Unix 真机验证。
- [x] **Step 4: 独立整分支审查。** 由新上下文审阅全部改动与本计划 Review Focus；作者修复重要问题时逐项 RED→GREEN 后重跑完整验证，记录未修项，不以测试绿替代设计不变量检查。
- [x] **Step 5: 提交与报告。** 精确提交文档/基准/执行记录，消息 `docs: describe scoped lifecycle and outcome contracts`。报告已实现、验证、提交状态及真实平台限制；用户后续已授权新 PR，验证后推送独立分支并创建 PR；不自动合并或发布。

## 计划自检

六项覆盖设计全部章节：所有权转移在 2/3；静态与动态的 context 时序在 3/4；错误事实和旧 API 适配在 1/3；外层结果、预读取消和退出码在 5；兼容基准、性能及独立审查在 6。内部接口由先前任务产出，公开签名与已确认设计一致。

仍由实现者决定的只有内部字段排布、测试 fixture 组织、错误展示措辞及纯移动的文件边界；不得改变错误来源分类、所有权集合、取消顺序、直接 sentinel 或公开 API 的契约。

本计划已执行；下面记录实施、审查及验证结果。


## 执行结果（2026-11-30）

六项已按顺序实施。首次新 API 测试均观察 RED→GREEN；纯兼容特征测试及原 Runtime 并发测试保留。作者额外发现并修复 UpdateReport.Failure.Err 不在返回错误链中的身份回归，采用源头派生的缓存视图，不增加第二份独立错误事实。

独立整分支审查针对 ba69acd..363bd2c，Critical 0、Important 4、Minor 2。六项均完成回归修复：

- 第三方 typed-nil reporter/单值及多值 Unwrap：调用任何协议前先用 isNil 拒绝，不 panic、不把 nil reporter 的 true 当正常取消。
- typed-nil os.PathError 的回调/Prepare 失败格式化：展示安全，保留原始 cause。
- app 显示明确 stage，保留构造、解码、准备等阶段信息。
- 共享预检查的未注解错误保留具体节点/kind；Runtime 适配仍返回原始 legacy 错误。
- PrimaryError 的诊断视图缓存一次，errors.Is(op, op.PrimaryError()) 成立。
- 发布前在 operation 锁保护下预计算集合/容器；partitionOwnership 返回暂未转移的计划，gate 内 commit 只解除源 owner、激活目标并发布，零分配测试通过。

后两项按 API 可用性和发布延迟影响提升为本次必须修复项。修复均 RED→GREEN 后重跑完整检查；未再次委派审查。没有遗留小项。审查明确未覆盖的两项按已确认设计保留：构造/Prepare/Close panic 后不增加完整回收保证；不新增任意外部资源别名检测，由构造器遵守独立资源契约。

最终验收固定 GOTOOLCHAIN=go1.26.1（机器默认 Go 为 1.27.3），GOCACHE 使用临时目录、GOSUMDB 为命令级覆盖，不改持久配置：

- go test ./... -count=1：PASS。
- go test -race ./... -count=1：PASS。
- go vet ./...、git diff --check：PASS。
- main 示例与 --help：PASS。
- 新增测试覆盖所有权暂存不转移、commit 零分配、第三方 typed nil、稳定诊断身份、预检查失败节点、CLI 具体阶段。

固定工具链、Apple M4/macOS arm64、count=3 的本地微基准：

| fixture | WithRoot allocs/op | Open→Use→Close allocs/op | WithRoot / Runtime B/op（约） |
| --- | --- | --- | --- |
| flat | 78 | 82 | 6635 / 7147 |
| nested | 214 | 222 | 15649 / 16418 |
| private-nan | 54 | 69 | 4970 / 6627 |

同一工具链对照基线 ba69acd 的既有 BenchmarkManagedConfigPreparation：flat 80→81、nested 169→170 allocs/op，均约增加 72 B/op 的 owner 成本，未观察到明显时间退化。数字仅代表这些 fixture，不外推整体性能。非 Unix 未做真机验证。
