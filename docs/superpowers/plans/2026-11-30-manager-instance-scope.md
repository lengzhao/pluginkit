# Manager WithInstance Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** 用通用单实例作用域替换内置 Manager 命令的临时服务图，同时保留现有生命周期和服务图兼容能力。

**Architecture:** 先从 WithRoot 提取私有作用域控制流程，再由 WithInstance 提供单实例 staging；Manager 仅更换类型明确的装配入口。两条入口共用所有权、清理和失败事实，内核不认识 HTTP、命令或文件。

**Tech Stack:** Go 1.26.1、现有标准库与 yaml.v3，无新依赖。

**Spec:** [已确认设计](../specs/2026-11-30-manager-instance-scope-design.md)，用户已选方案 B。用户已授权本会话顺序实施、独立审查与新 PR。后续可沿用本会话顺序实施、结束后独立审查的方式。

## Global Constraints

- ID 必填；Use 是可为空的诊断标签，不要求注册，不触发 Lookup。
- nil ctx 沿用 build 的 Background 约定；预取消不调用 create。
- create 返回 error 时不取得返回值所有权，即使同时返回非 nil 值也不 Close，和现有构造路径一致。
- use 必须等待其业务工作结束，实例不得逃逸。Prepare 启动的后台资源由该实例 Close 停止并等待。
- 不公开 Scope/Session/Start/Stop/Wait；不新增跨作用域所有权或别名检测。
- 保留 ServiceKind 常量、注册和原构造器适配，使用户显式写的服务图仍可运行。
- 不修改 HTTP Prepare/Run/Close、Runtime 发布/复用、别名检查、文档快照、CLI 默认值和退出规则。
- 与别名索引计划独立，可基于同一完整基线分别实施，不要求先合入索引。

## Review Focus

1. create 同时返回实例与错误：不得 Prepare/use/Close 该实例（任务2）。
2. Prepare 失败回滚时派生运行 context 尚未释放，use 完成后则先取消再 Close（任务1、2）。
3. 业务失败后 Close 才取消父 context：不能追认成纯取消；typed nil error 不误判（任务1、2）。
4. Manager 未指定配置不能因默认 main 误尝试解析空文档；显式空文件仍失败（任务3）。
5. 兼容服务图仍按原 byte/base64 契约运行，普通命令则不再经过 registry/图/配置序列化（任务3、4）。

---

## 文件布局与前置检查

| 文件 | 责任 |
| --- | --- |
| build/scope.go、scope_test.go | 两条一次性入口共用的私有作用域控制 |
| build/with_root.go、with_root_test.go | 保留图预检与 staging，接入公共控制流程 |
| build/with_instance.go、with_instance_test.go | InstanceInfo、WithInstance 与单实例 staging |
| app/plugins/manager/command.go、command_test.go | 强类型 serviceConfig 与 WithInstance 调用 |
| app/plugins/manager/service_test.go | 现有服务生命周期及兼容服务图验收，不重写生产服务 |
| build/with_instance_benchmark_test.go | 单节点图与单实例入口无 IO 微基准 |
| app/plugins/manager/service_benchmark_test.go | 真实纯构造耗时，和图装配基准分别报告 |
| build/doc.go、README.md | 新 API、所有权与兼容说明 |

- [x] 实施授权后核对工作区、PR #5/#6 和最新 main；选择包含当前已确认行为的隔离分支，未合并则明确依赖/目标分支，不自动合并。
- [x] 单独记录本计划 BASE，运行 `go test ./... -count=2`；保存基线 ScopedRootLifecycle 基准。保留另一个计划及用户改动，不捎带索引实现。

## Task 1: 提取共用作用域控制

**Interfaces:** 私有 `scopeStart[T]{root T; owned *recordOwner; useMeta failureMeta}`；`runRootScope[T](ctx context.Context, resolveMeta failureMeta, start func(context.Context) (scopeStart[T], *failureRecord), use func(context.Context,T) error) error`。

start 返回的 failure 已在发生点冻结；解析/预检失败可无 owner，staging 失败必须携带已取得的 owner。该 helper 不解析图、不调用 registry、不自动调用 Runnable.Run。参数合法性检查仍在公有入口调用 start 前完成。

- [x] 补 `TestWithRootScopeOrdering` 特征用例：Prepare 失败的 Close 观察 `runCtx.Err()==nil`，返回后派生 ctx 已取消；成功/use 失败/use panic 的 Close 观察 `context.Canceled`。原始主因和清理 cause 分别可 errors.Is，getter 身份不变。
- [x] 先在原实现运行 `go test ./build -run 'TestWithRoot|TestOperationError|TestCaptureFailure' -count=2`。这是纯提取，记录特征测试基线，不制造新的失败行为。
- [x] 在 scope.go 收敛 context 创建、预取消、初始化失败回滚、use 前取消检查、use 结果冻结、正常取消/Close 和 callback panic 清理；WithRoot 的 start 保留 parseGraph→copyDefinitions→prepareRootPlan→stageRoot 原顺序及元数据。
- [x] `go test ./build ./app -count=2` 和 `go test -race ./build` 通过；复核 Runtime 没有被改为使用一次性回调流程。
- [x] 提交 `refactor(build): share one-shot scope control`。

## Task 2: 增加 WithInstance

**Consumes:** Task1 的 scopeStart/runRootScope，现有 recordOwner、captureFailure、operationOutcome。

**Produces:** `InstanceInfo{ID string; Use string}`；`WithInstance[T](ctx context.Context, info InstanceInfo, create func()(T,error), use func(context.Context,T)error) error`。

- [x] 写 `TestWithInstanceLifecycle`、`TestWithInstanceArguments`、`TestWithInstanceFailures`，缺少 API 时先运行 `go test ./build -run TestWithInstance` 观察失败。
- [x] 断言：未注册 Use 也成功且 registry 不变；nil ctx 可用；空 ID/nil create/nil use 为 StageResolve 且工厂零调用；预取消工厂零调用；nil/typed nil 为 StageTypeCheck，不调用 Prepare/use。
- [x] 断言成功顺序为 create→Prepare→use→Close，Close 仅一次；`create: return node, boom` 时 Close/Prepare/use 均零次；构造失败为 StageConstruct，标签精确等于 info，不能被用户 cause 自带的 build.Error 元数据覆盖，原 cause 仍可 errors.Is/As。
- [x] 写 `TestInstanceAndRootScopeOutcomes` 对等表：构造/Prepare/use 失败、context.Canceled、DeadlineExceeded、混合错误、晚取消、typed nil cause、cleanup-only、use panic；检查 frozen CancellationOnly、StagePrepare ContextError、主因/清理 getter 身份。构造和清理错误不成为纯取消。
- [x] 实现参数检查与单实例 start：工厂成功后登记 managedRecord，nil 检查后可选 Prepare；失败用原失败角色及阶段冻结；所有路径交给 Task1 helper，不复制第二份控制器。不增加自动 Run 或 alias 索引。
- [x] `go test ./build ./app/... -count=2`、`go test -race ./build` 通过，新增公有 API 文档说明工厂失败资源责任与无跨作用域检测。
- [x] 提交 `feat(build): add managed single-instance scope`。

## Task 3: Manager 使用强类型单实例入口

**Consumes:** WithInstance、InstanceInfo；现有 serviceConfig/newService、commandutil、Source。

**Produces:** 内置命令以 `WithInstance[*service]` 执行，`InstanceInfo{ID:"manager", Use:ServiceKind}`；factory 为纯 newService(cfg)，use 回调只调用 root.Run(scope)。

- [x] 扩展 `TestManagerCommandInputs`、`TestManagerCommandServesWithoutRunningBusiness`、`TestManagerDocumentDiagnostics`：默认 :8080 的配置选择保持；空工作台不读 Source；显式空文档/坏 root 在监听前失败；UTF-16、数值、Origin、Source UsageError 包装、帮助零动作保持。
- [x] 加 `TestManagerServiceKindCompatibility`，以原 ServiceKind 图经 WithRoot 真正启动 HTTP 并取消回收，初始文档含 []byte 原文；断言原 kind 仍可 Lookup、重复注册仍拒绝、监听失败标签为 manager/ServiceKind，关闭/晚到错误继续保留。不重置或跳过真实全局注册冲突。
- [x] 先运行相关测试固定当前行为；将 map/临时图改为 `serviceConfig{Addr:c.addr}`。只有 ConfigSet 才设置 InitialYAML、RootID 和 Origin；无配置时 RootID 保持空，避免解析空文档。移除命令中的图/注册查找路径，不修改 register.go/service.go 的兼容契约。
- [x] `go test ./app/... ./manager -count=2` 与 Manager race 通过；真实命令图作用域结束后才回收启动图，SIGINT/SIGTERM/端口释放仍通过。
- [x] 提交 `refactor(app): run Manager in a single-instance scope`。

## Task 4: 基准、文档、独立验收

**Interfaces:** 仅使用前三项产物，不增加新协议或性能开关。

- [x] 写 `BenchmarkInstanceRootLifecycle`，相同无 IO 实例/配置对比 WithRoot 与 WithInstance，包含小配置和代表性 []byte 原文；结果外置保存，保留现有 ScopedRootLifecycle 的前后对照。
- [x] 写 `BenchmarkManagerServiceConstruction`，仅测真实 newService 的纯 Handler/文档构造，不调用 Prepare、不监听端口；与无 IO 作用域微基准分开报告，不称其为真实 Manager 完整启动延迟。
- [x] 使用相同 Go/机器，`go test ./build -run '^$' -bench 'BenchmarkInstanceRootLifecycle|BenchmarkScopedRootLifecycle' -benchmem -count=5`、Manager 构造基准 count=5；报告 ns/op、B/op、allocs/op 与波动，不预填收益数字。
- [x] 更新 build/doc.go 和 README：API、factory/borrowed 所有权、注册无关、use 不自动 Run、ServiceKind 兼容路径；确认没有“Manager 删除注册”或全局 alias 保证。
- [x] Go1.26.1 全量 `go test ./... -count=2`、`go test -race ./... -count=2`、`go vet ./...`、`git diff --check`；Linux/386 Manager 测试编译与全仓 build，Windows/amd64 build；示例与真实 HTTP/信号验证。交叉编译不宣称真机运行。
- [x] 独立审查整分支：重点核对公有 API 增量是否只提供通用生命周期，WithRoot 行为与 Runtime 未回退。有效问题补回归并修复；最终报告基准与风险，无性能证据不宣称加速。
- [x] 提交 `docs(build): document and benchmark single-instance scopes`。提交/推送/PR 须以后续授权为准；本次计划不触发实施或外部写入。

## 自检与交付

Task1 覆盖共用控制要求；Task2 覆盖公有入口及所有失败角色；Task3 覆盖 Manager/ServiceKind/空文档兼容；Task4 覆盖收益与回归。依次 1→4，每项是独立验证单元，最后单独 PR，不混入 alias 优化。
