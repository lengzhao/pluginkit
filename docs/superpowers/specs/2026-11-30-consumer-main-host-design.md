# 真正 app.Main 消费方接入：共同宿主前置设计

状态：用户已批准设计并授权顺序实施及独立 PR；合并/发布授权仍单独处理。AgentKit/AgentDock 各自设计依赖此文。
基线：PluginKit v0.2.0/c32444e，AgentKit 本地 HEAD a5ca23a，AgentDock 439bfdc。实施前重新核对漂移。

## 已确认事实与限制

v0.2.0 的 app.Main() 没有选项：固定 standard.Graph、顶层 --help、--bootstrap 前缀、启动即订阅信号、0/1/2 退出及统一格式。launch.Execute 固定 bootstrap 根。app.Run 支持 Runnable main 根，但没有 Invocation 参数。
因此只升级 v0.2.0 无法同时实现真正通用进程入口与原 CLI/help/任意退出码/信号语义。不得通过修改 os.Args、临时生成 bootstrap 文件、全局请求变量或在 context 携带业务/IO 绕过此限制。

## 方案与建议

1. 已否决 A：只用 WithInstance 包装旧 CLI，不是本次 B 的交付。
2. 建议扩展 app.Main 的显式宿主配置，并增加 app/launch 的 main 调用桥。所有扩展都在 app 层；build、registry 和核心生命周期不改。
3. 另一个兼容选择是保持 Main() 函数类型并新增 MainWith(profile)，但不满足字面调用 app.Main(profile)。本稿选择下面的可选 profile 形式，明确列出函数值兼容成本，需随本设计审批；不静默发布。

拟议 API（设计接口，尚无实现）：

    type HostProfile struct {
        Bootstrap map[string]any
        FrameworkPrefix bool
        FrameworkSignals bool
        Finish func(err error, stderr io.Writer) int
    }
    func Main(profiles ...HostProfile) // 零个或一个；多于一个在任何资源初始化前报用法错误

无参数仍执行 v0.2.0 原路径，包括帮助、信号和错误格式；一个 profile 必须提供非 nil Bootstrap 和 Finish。Main 不执行业务注册，应用显式注册自身 kinds，标准 kinds 仍由 app 原有 Register 路径提供。默认 profile 的 bool 均按旧行为开启；自定义 profile 的 false 明确关闭，不另设隐式默认。
FrameworkPrefix=false：原样传 Args 给 launcher，不截取 --help/-h/--bootstrap。FrameworkSignals=false：宿主不订阅信号，由被选中的应用 main 启动插件沿用项目原信号策略；内部 Runner/业务图不新增信号订阅。
Finish 是进程宿主的终态策略，在 bootstrap 作用域及清理完成后调用恰好一次；输出最终诊断并返回原退出码，Main 是唯一 os.Exit 调用方。Finish 不重试、不持有业务资源、不读命令配置。

兼容成本：既有 app.Main() 直接调用保持行为和源码兼容；赋值给 func() 的函数值不再类型兼容，应改用 func(){app.Main()}。这不是完全无破坏的 API 变更，要求独立 PluginKit PR、独立审查和新的正式版本（建议 v0.3.0，版本最终由发布流程确认）。两应用不得引用尚未实现/未发布的 API，也不得把此能力描述为 v0.2.0 已有。
若不接受函数类型改变，则共同前置整体改用新增 MainWith(profile)，两份应用计划相应修改调用一行；不得自行声称二者相同。

## 真实 main 图调用与 IO

拟新增 app/launch 的显式可选契约与 helper：

    type InvocationReceiver interface { SetInvocation(Invocation) }
    func RunMain(ctx context.Context, graph map[string]any, rootID string, call Invocation) error

RunMain 以 build.WithRoot[pluginkit.Runnable] 装配真实图，回调中若 root 实现这个具名契约，先传入规范化 Invocation，再执行 root.Run(scope)。空 rootID 表示 main；复制 Args、规范化 nil IO 的规则与 launch.Execute 一致。返回本层完整 OperationError，不负责退出分类、信号、打印、读文件或注册。
Invocation 的 In/Out/Err 是借用端口，不得 Close；不经 JSON、不放 context、不存全局。root constructor/Prepare 不依赖 Invocation，它只在 Run 阶段需要端口。root 是每次新建实例，SetInvocation 恰好在 Run 前一次，不支持并发复用；main 实现 Run 返回/异常退出时释放其保存的借用引用，不关闭流。
普通不实现 InvocationReceiver 的 Runnable 照常运行。直接 app.Run 不会绑定 Invocation；两应用 main 插件在未绑定 Invocation 时返回明确配置错误，禁止悄悄使用 os.Stdin/Stdout 或全局宿主状态。两应用的 CLI 一律走 RunMain，不走这个误用路径。单独编写嵌入式宿主也应调用 RunMain。
helper 不改变 WithRoot 的初始化/清理、取消冻结或 panic 语义；不新增 setter 扫描、自动给其他实例注入 IO 或隐式接口断言。

## 共同行为边界

入口为 app.Main(profile) -> bootstrap Launcher -> 原命令适配 -> RunMain(真实 main 图) -> Runnable.Run -> 项目配置管线 -> build.Build(Runner + 同一 Result) -> Runner.Run/Stop。
bootstrap 和 main 两个作用域真实存在；主插件不替代 Runner，也不再自动 Prepare/Close 内部 Runner 图。主插件没有调用 Runner.Stop 的 Close，关闭仍在 Run 的原控制流中处理，避免 PluginKit 5 秒 cleanup context 截短原 3/20 秒预算。
信号订阅必须放在应用 main.Run 的原运行步骤起点（先于原 config.Load/LoadDocument），而不是先把前台信号取消的 context 传进 RunMain。原因是 WithRoot 会在入口和回调后观察其 scope context，直接复用信号 context 会提前跳过原配置错误，或重写原 Stop 前/后的取消判定。应用 main 用 NotifyContext(scopeCtx,...) 建立局部子 context，仅该子 context 被进程信号取消；配置/Runner 使用它，父 main scope 不被反向取消。Stop 及旧判断结束后，main 返回已冻结的业务错误或 nil，框架不会把局部信号重判为新失败。
现有默认 CLI 里宿主 parent 原本是 Background，按此方式保持；新 RunMain 嵌入式调用若 parent 在执行前已取消，仍遵守 WithRoot 的入口取消契约，不承诺执行业务配置加载。原 cli.Execute 库入口的默认 context 与行为不变。
CLI 适配层只拆解其直接调用 RunMain 产生的已知 main 边界，bootstrap Finish 只拆解自己的直接 bootstrap 边界；核对 StageUse、ID/kind 及本项目显式终态类型，不用深层 errors.As 搜 UsageError 来改变业务分类。主因/外层清理失败分别保留，未知框架或清理失败不得吞掉。
自定义 bootstrap 的资源若有真实 Close 失败，属于新引入的框架失败，必须退出非零；原内置 bootstrap 只有惰性命令/文件源。
不得保留任何 os.Exit/log.Fatal/flag.ExitOnError 在 launcher、命令或 main Run 内；迁移成返回带本地 exit code/阶段/原 cause 的终态，宿主最后统一执行。停止错误仍按各项目旧策略 warning-only。

## 新配置入口

原业务 -config/--config 的语义不动。新增 --app-config（AgentKit 顶层，AgentDock run 子命令）选择严格单对象 main 清单；未指定时用与旧默认行为等价的内置 main 图，绝不自动发现 main.yaml 或替换现有用户配置文件。
main 清单只含应用启动元数据和可组合依赖；原 AgentKit runner.default / AgentDock config.yaml 不改名、不塞进 main 清单。相对路径仍相对进程 cwd，不根据清单位置偷偷改基准；无新环境插值机制。
主节点固定名 main。默认内置 kind 分别为 agentkit/app/main、agentdock/app/main；默认图只有 main 节点。CLI 兼容参数仅映射到本项目内置 kind；自定义其他 Runnable kind 没有内置参数 schema，若同时传显式业务覆盖参数则报明确用法错误，不能猜测注入字段；不传这些覆盖则原图执行。额外依赖始终通过 PluginKit 图注入。
CLI 显式参数 > main 清单值 > 旧 env/default。必须使用 flag.Visit / Cobra Changed 区分显式值（包括空串和 false），不让 CLI 默认值覆盖清单。所有合法性检查沿用原语义。

## 共同前置验证与停止条件

独立 PluginKit 分支先补默认 Main 零选项回归、profile CLI 透传/非默认退出码/单次最终报告、作用域清理后再 Finish、root 真 Run/Invocation 借用/无全局状态、并发隔离及错误边界测试，再实现；跑全仓 test/race、vet、跨平台编译并独立审查。未被批准的公共 API 不得落地。
共同宿主特性发布后，两个消费方可分别实施；临时 replace 只用于隔离验证，不提交未发布 SHA 或 replace。不要求 AgentDock 升级 AgentKit，其当前 v0.4.45 Runner 契约足够。
设计阶段未改实现。用户后续已批准顺序实施及三个 PR；本共同前置仍不改变用户配置、凭据、服务或运行进程，发布另行取得明确授权。
