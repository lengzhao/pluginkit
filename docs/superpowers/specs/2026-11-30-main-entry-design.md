# 可选 main 根插件与通用应用入口

日期：2026-11-30。状态：用户已于 2026-11-30 确认；已本地实现，执行及审查结果见同日期 main-entry 实施计划。

## 目标与边界

应用通过配置选择入口插件，把业务执行、CLI 分发及服务组合实现为插件，Go main 只引入插件包并调用通用启动器。采用用户选定的第二种方案：普通 main 根实例 + 统一执行接口 + 通用启动器。

本次不提供热更新、文件监听、运行图替换、自动重启、动态加载 Go 插件，也不迁移 AgentKit 等下游应用。现有 Build、BuildInto、Open、Runtime 和配置语义保持兼容。启动器只运行一次选定入口。

## 现状与方案比较

当前 build.Build[T](ctx, graph, rootID) 已支持顶层实例、内联依赖、共享引用及根可达图；根名称由调用方指定。示例自行读 YAML、构造根并执行业务。根包已有 Preparer 和 Closer，build.Open 实现依赖优先构造/准备、失败回收及逆序关闭；Build 本身不管理生命周期。

考虑的方案：

1. 只默认 rootID=main：最小改动，但执行与退出仍需宿主实现。
2. main 约定 + Runnable + 启动器：复用现有图，统一加载、执行、取消和清理；用户已选定。
3. 完整运行框架：统一重启、热更新等能力，职责过大，本次不采用。

以下 API 名称、CLI 规则及清理默认值为设计建议，随本稿一起确认。

## 配置

沿用现有图格式，main 是普通实例 ID，不是元数据字段或特殊插件类型：

```yaml
main:
  use: application
  deps:
    server:
      use: http-server
      config:
        addr: ':8080'
    worker:
      use: queue-worker
```

application 自行定义 Deps，并负责如何执行 server、worker。顶层复用实例继续通过 deps 的字符串 ID 引用，不增加 main: app 这样的顶层别名语法。

- 对库用户，main 可选：现有业务根和自定义入口无需更改。
- 通用启动器默认选择实例 ID main；RootID 或 --root 可以显式选择其他 ID。
- 不自动猜测唯一实例，不回退到 agent/app/workflow，也不把 main 设为所有 Build 的默认值。
- 沿用当前图规则：顶层键名就是实例 ID，顶层对象内的 id 不改变它；内联依赖仍沿用既有显式 id 规则。入口选择按解析后的实例 ID，不增加别名。
- 缺少根、根类型错误或根为 nil 都报错。只构造根可达实例，未引用的顶层实例不会因定义存在而启动；图解析仍遵守原有全图格式检查。
- 不增加 plugins 包装层或 app 元数据；启动参数不混入插件配置。

## 接口与包职责

根包新增执行契约，继续只定义插件协议：

```go
type Runnable interface {
    Run(context.Context) error
}
```

新增 app 包，负责应用启动策略，不反向让根包、config 或 build 依赖 app：

```go
type Options struct {
    RootID string // 空值默认 main
}

func Run(ctx context.Context, graph map[string]any, opts Options) error
func RunFile(ctx context.Context, path string, opts Options) error
func Main() // 读取 os.Args，设置信号，输出错误并设置进程退出码
```

Run 是嵌入式入口：不读文件、不解析进程参数、不注册信号、不打印、不调用 os.Exit。RunFile 增加文件加载，其余行为与 Run 相同。nil context 返回明确参数错误，避免静默丢失取消能力。

Main 是便捷进程边界。使用示例：

```go
import (
    "github.com/lengzhao/pluginkit/app"
    _ "example.com/myapp/plugins"
)

func main() { app.Main() }
```

插件在编译时 import 并通过 init 注册；通用启动器无法运行未编译进二进制的 kind。需要自定义参数或日志的宿主使用 Run/RunFile，不要求增加通用回调体系。

## 文件与命令行

Main 支持以下固定形式：

```text
myapp [--config path] [--root id]
myapp --help
```

- 默认配置文件 config.yaml，默认根 main；显式空参数值、未知参数和位置参数均为用法错误。
- 首版支持单文档 YAML；JSON 作为 YAML 子集读取。不按后缀分叉。拒绝空文档、非对象顶层、重复键和额外文档。
- 不支持环境变量插值、目录自动发现、远程加载、配置合并或业务参数透传。
- 业务 CLI 由入口插件实现，本版如需宿主参数解析，宿主使用 RunFile；不让 Main 与业务插件争抢 os.Args。
- --help 输出用法后正常退出，不读文件、不构造插件。
- 用法错误退出码 2；加载/构建/准备/执行/清理失败退出码 1；成功或正常信号退出码 0。
- 错误携带阶段、实例 ID/kind（如适用），保留 errors.Is/As；启动器不主动打印原始配置、环境或凭据。Main 只输出一次最终错误，不由下层重复打印。

## 生命周期

标准流程：加载与解析 → 图校验 → 按依赖顺序 New/Prepare → 根 Run(ctx) → 逆构造顺序 Close → 返回聚合结果。

1. 对可达配置完成现有受管理构建的静态检查和配置 decode/default/validate，再构造；接口返回类型仍需动态检查。
2. 每个实例成功 New 后纳入清理所有权；若实现 Preparer，立即 Prepare(ctx)。消费者构造时，依赖已完成准备。
3. 全图准备成功且 context 未取消后，仅调用选中根的 Run(ctx)，恰好一次。依赖实现 Runnable 不会自动执行。
4. Run 同步阻塞至业务完成或协作退出。返回 nil 即应用正常结束，启动器不额外等待信号。
5. Run 返回后取消其派生运行 context，再执行清理。开始前已取消则不构造、不调用 Run；构造过程中取消则回收已接管实例。
6. 对已接管且实现 Closer 的实例逆序 Close，包含 Prepare 失败实例；共享依赖仅关闭一次。清理失败仍继续清理后续实例。
7. 每个 Close 获得独立、未被运行 context 取消的五秒 context，与现有 Runtime 一致。五秒是协作期限，不是强制终止；总时长可能超过五秒。

Run 必须在返回前结束其执行期间启动的业务 goroutine，并停止使用依赖；不能要求随后 Close 才解除 Run 的阻塞。Prepare 启动的后台任务可由该实例 Close 停止。Close 必须在返回前停止自身后台任务对依赖的使用；消费者先关闭，随后才关闭依赖。

New 返回 error 时须自行清理其失败资源；框架仅接管成功返回的实例。Prepare 必须容忍后续回滚 Close。实例仅关闭自己拥有的资源，不关闭借用依赖；不同实例不得共享同一资源的关闭所有权。不承诺外部业务副作用回滚。

不新增 Start/Stop、全图自动 Run、隐式并发或自动重试。若需要多个服务并发，由 application 插件负责：启动各服务、取消兄弟任务、等待全部退出、聚合错误。此组合插件不列入首版内置插件范围。

## 信号、取消与错误

- Main 监听 SIGINT/SIGTERM，第一次信号取消启动/运行 context，并立即释放本启动器的信号订阅；等待 Run 协作返回后清理。Unix 监听 SIGINT/SIGTERM，其他平台仅监听 os.Interrupt。后续信号遵循操作系统及进程既有处置；在通常默认处置下可在 Run、Prepare 尚未返回或清理期间强制终止进程，此时不保证完成清理。启动器不重置继承的忽略状态或其他订阅者。信号注册也必须在 Main 正常返回前释放。
- 不在 Run 仍使用依赖时并发 Close。无协作的 Run/Prepare/Close 无法保证优雅退出；不以后台 goroutine 超时返回掩盖资源仍在使用的事实。
- Run/RunFile 保留调用方取消错误。如果运行 context 已取消，而根返回 nil，则返回 context 错误；根返回其他业务错误则保留它。仅因取消产生的错误可由 Main 视为正常信号退出；任何独立业务错误或清理错误均失败。
- 错误聚合保留运行与清理错误，不能仅用 errors.Is(err, context.Canceled) 就忽略含其他错误的聚合。实现时需保留阶段信息，区分纯取消与混合失败。
- panic 不转换成普通错误；根 Run panic 时通过 defer 尝试清理后继续传播。New/Prepare/Close 的 panic 沿用现有生命周期契约，不承诺完整回收；插件正常失败必须返回 error。

## 与 build 的衔接

推荐内部复用 build.Open[pluginkit.Runnable] → Runtime.Use 包裹完整根 Run → Runtime.Close。启动器不暴露 Runtime，不调用 Update，不启动配置监听；一次性生命周期可复用现有受管理实现，无需新造一套图所有权机制。

根 Run 必须在 Use 内完成，Use 返回后才 Close，避免等待仍在使用图的自身调用而死锁。采用 defer 保证根 Run panic 的清理路径。build.Open 已负责打开失败时的清理，app 不重复清理。运行结束取消派生 context 的时点及取消错误归一化由 app 负责。

不自动调用 Collect/WireSetter：其泛型贡献接口由业务定义，通用启动器无法推断。需要后置装配的入口插件应显式依赖贡献者和收集器，在入口自己的 Prepare 中完成装配；此时依赖 Prepare 不能依赖尚未发生的装配，依赖实际使用延后至 Run。复杂场景继续使用自定义宿主，首版不新增 AfterBuild 协议。

## 兼容性与验收

所有现有 API 及无 main 配置继续有效；仅 opt-in 的 app 启动器要求 Runnable 根。现有 Run()、Run(input) 等业务方法不自动适配，插件可提供显式适配类型。

后续实现应验证：默认/显式根选择；内联和共享依赖；只执行根一次；文件格式与参数错误；依赖先 Prepare、消费者先 Close；构造/准备/执行失败与取消清理；Prepare 失败实例被清理；共享依赖只清理一次；独立清理 context；运行与清理混合错误；信号取消和正常退出码；根 Run panic 后清理；原有 Build/Open 测试不退化。信号和退出码通过子进程验证，协作顺序通过可观测事件验证。

实现者可自行决定内部错误类型、文件拆分、测试辅助结构和日志措辞，但不得改变本稿的根选择、生命周期顺序、资源所有权和退出码规则。
