# Startup Simplification Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** 按用户授权的四项顺序收敛启动层适配，保持现有对外行为。

**Architecture:** build 继续拥有清理预算与失败事实；app 保留唯一执行/输出路径；命令只共享普通私有函数；Manager 共享内部导入实现而保留两种入口策略。

**Tech Stack:** Go 1.26.1、现有标准库与 yaml.v3，无新依赖。

**Spec:** [已授权短设计](../specs/2026-11-30-startup-simplification-design.md)。用户已明确要求直接实施，无需再次询问计划或执行方式。

## Global Constraints

- 不改根包/build 的生产代码、单节点 Manager 服务图、别名索引、注册规则、WithRoot/OperationError、快照契约。
- 保留 CLI 参数、默认值、帮助无动作、退出码、安全输出与原始错误链；不新增公有 API。
- 旧 FromYAML 与显式根导入各自的接受范围、失败优先级和错误类别/格式保持。
- 新 PR 仅包含 8d4e09a 之后的四项优化；PR #5 未合并则叠加其分支，不代用户合并。

## Review Focus

1. Manager Shutdown 接收所有者的同一 context，包括取消、期限和 values；晚到 Serve 错误仍使取消失败（任务1）。
2. 预读取消不读文件，业务/Prepare 错误不因 Close 时晚取消而改判（任务2）。
3. --config --help、--、显式空值、帮助写失败和取消/参数错误顺序保持（任务3）。
4. 严格导入的缺 root 优先于其余节点结构问题；旧导入宽松行为不被收紧（任务4）。
5. Manager 原始数值/UTF-16、结构错误来源、Unwrap 和重复运行不回退（任务4及最终验证）。

## Files

- app/plugins/manager/service.go、service_test.go：清理 context。
- app/main.go、main_test.go、bootstrap_test.go、errors.go、run_test.go：唯一启动路径与兼容展示。
- app/plugins/internal/commandutil/{command.go,command_test.go}：内部参数/读取工具。
- app/plugins/{run/run.go,manager/command.go} 及测试：使用公共步骤。
- manager/{import.go,document.go,initial_document.go}、导入测试：共享 YAML 导入实现；快照逻辑不改。

## Task 1: 清理 context 单一所有者

**Interfaces:** 保持 `(*service).Close(ctx context.Context) error`，使用传入 ctx 调 Shutdown。

- [x] 写 `TestCloseUsesOwnerContext`：真实 listener + 现有 httpService 替身，取消的 owner ctx 原样传入 Shutdown（包含 value/deadline），保留 DeadlineExceeded/取消/强制 Close 错误，等待 worker，重复 Close 不重复关闭。
- [x] 运行 `go test ./app/plugins/manager -run TestCloseUsesOwnerContext`，观察旧实现丢失上下文导致失败。
- [x] 移除 Manager Close 自建 timeout，保留其余状态和清理顺序；不动 build。
- [x] `go test ./app/plugins/manager -count=2`、race 组件测试通过，提交 `refactor(app): honor owner cleanup context`。

## Task 2: 唯一启动执行与输出路径

**Interfaces:** 私有 `finishStartup(err error, received func() bool, stderr io.Writer) int` 负责现有退出分类与最终输出；runHost 调用它，实际执行仍是 executeStartup。

- [x] 写 `TestFinishStartup`：真实启动图产生 success/usage/business/cancel/cleanup 操作，断言原退出码、优雅取消静默、最终错误只输出一次；新 helper 缺失时先失败。
- [x] 实现 finishStartup，runHost 使用它；子进程 helper 的预取消/晚取消分支以标准图、Invocation 和 executeStartup/finishStartup 执行，不再调用 RunFile 旧宿主。
- [x] 删除 runCommand、phaseError.id/use、旧 open/run/close 操作提取分支；将测试构造的展示包装改为实际 operation phase，不改变真实输出文字和公有错误链。
- [x] `go test ./app -count=2` 及真实 SIGINT/SIGTERM/二次信号用例通过，提交 `refactor(app): remove legacy CLI execution path`。

## Task 3: 复用命令公共步骤

**Interfaces:** 内部 commandutil 包产出 `Options{Name, Help, DefaultConfig string; ConfigOptional bool}`、`Selection{Path, RootID string; ConfigSet bool}`；`Parse(ctx context.Context, call launch.Invocation, opts Options) (Selection, bool, error)`，bool 表示已处理帮助；`Load(ctx context.Context, source launch.Source, path string) (configio.Document,error)` 仅保留现有 %w 加载包装。

- [x] 写表驱动 `TestParse`/`TestLoad`：run/manager 默认值、无配置/显式空值、帮助不动作、帮助写失败、--config --help 为值、-- 位置参数、错误时无参数值泄漏、先参数/帮助后取消、Load 保留来源与 errors.Is/As 但不直接返回 UsageError；新包缺失先失败。
- [x] 实现普通工具函数（FlagSet ContinueOnError/io.Discard）；Parse 完成有效参数校验后检查 ctx。Load 不增加新的解码或构造策略。
- [x] run/manager 调用工具，分别保留始终读取/仅显式读取，原 Help 文本、默认 root、业务/服务 WithRoot 不变。
- [x] `go test ./app/... -count=2` 通过，提交 `refactor(app): share command parsing and source loading`。

## Task 4: Manager 内部导入收敛

**Interfaces:** 私有 `importYAMLDocument(data []byte, rootID string, explicit bool) (Document,error)`；旧/新公开函数为语义明确的薄入口，显式模式仍依次检查 root参数→解码→root存在→节点结构/解析。

- [x] 添加导入特征用例：旧入口忽略非对象 config/deps、新入口拒绝；旧空文件/多根错误不变；新缺 root 优先；Unicode/UTF16/大整数保持；原始解析错误仍可解包。纯重构先在旧实现运行这些特征测试，确认原行为，不制造无意义的新失败。
- [x] 共享 yaml.Unmarshal 和节点遍历；explicit 模式控制严格检查、根选择与 ImportError 包装，旧模式保留原错误前缀和推根。快照/格式/API 不变。
- [x] `go test ./manager ./app/plugins/manager -count=2` 通过，提交 `refactor(manager): consolidate document import paths`。

## Final verification and review

- [x] Go1.26.1 `go test ./... -count=2`、`go test -race ./... -count=2`、`go vet ./...`、`git diff --check`。
- [x] Linux/386 `go test -c ./manager` 与 `go build ./...`；Windows/amd64 `go build ./...`；示例 run/help 通过。记录仅编译的限制。
- [x] 完整 diff 确认根包/build 生产代码未改，Manager 单节点图/别名检查未改。
- [x] 一个未参与实现的审查者检查整分支；有效重要问题回归 RED→GREEN 后修复并重跑验证。按实际影响处理问题，不以设计未枚举为由忽略。
- [x] 用户已授权新 PR：提交、推送，按实际父 PR 状态选 base，正文注明兼容、审查和真实验证结果；创建后读回核对。不合并/发布。
