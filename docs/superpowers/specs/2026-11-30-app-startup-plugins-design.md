# app 启动层插件化设计

日期：2026-11-30。状态：设计已确认，后续用户已授权按实施计划实现；不改变本稿范围。
基准：当前工作树 aa0e1e2 / PR #4；设计编写时该 PR 为 OPEN，提交本次实现前已确认合并至 main（98bf375）；合并不代表已发布。

## 1. 目标与范围

让 CLI、配置读取和 Manager 成为可组合插件，应用仍用简单 main 引入能力；根包和 build 不理解文件路径、命令或 HTTP。
保留当前 app.Main() 的默认用法，继续执行 config.yaml 的 main。定制启动组合使用独立 bootstrap，而不是给业务配置增加一组特殊保留字段。

首版包含：默认 CLI/run 组合、显式 bootstrap 文件、文件配置源、命令路由，以及可选 Manager 命令适配。validate/template 等可继续封装成命令，但不属于首版必交付；远程源、环境合并、自动保存、配置监听、热更新、动态 Go 插件安装及通用服务监督器均不纳入。

最小内核仍只负责注册/描述、类型检查、依赖装配、作用域与所有权、取消事实和回收。不是每个辅助函数都必须成为插件：固定解码器、帮助文本生成、文件读写辅助函数和资源安全规则应保持普通库代码。

## 2. 已有实现与约束

- app.Main 当前硬编码 flag、config.yaml/main、信号和退出码；RunFile 将文件读取、严格 YAML/JSON 解码与 Run 串联。
- app.Run 已在 PR #4 改用 WithRoot；不应再为启动插件引入另一套执行/清理框架。
- manager.New 已返回纯 http.Handler，可复用；manager.Run 自行监听信号并在后台监听失败时 os.Exit，新插件不能调用它。
- Manager 当前操作 Document/PluginNode，FromYAML 自动推断 root；业务 run 显式选 root，两者不能直接等同。
- Manager 默认诊断/ValidatePlan 不调用 New；可选 ValidateBuild 会试装配。编辑成功不等于文件已保存，更不等于应用已重新装配。
- 插件仍须编译时引入注册。同一全局 registry 提供类型，两张图的实例与所有权相互独立；不新增第二套注册中心。

## 3. 方案比较

| 方案 | 内容 | 取舍 |
| --- | --- | --- |
| A：仅编译时组合 | Go 固定声明启动插件图 | 最少新入口规则；切换组合必须重新编译 |
| B：默认组合 + 可选独立 bootstrap（推荐） | 内置标准图保证开箱即用；显式文件替换启动图 | 一个固定的早期文件入口，换取配置驱动组合 |
| C：业务文件同时定义自身加载方式 | 同一文件混合 bootstrap 元数据与应用图 | 读取方式仍需预先确定，易循环，也污染原图格式 |

推荐 B。本稿按它展开，该方案已经用户确认；具体接口/包名见实施计划。默认不查找 bootstrap.yaml，不读取隐藏环境变量，不自动回退到其他启动文件。

## 4. 两阶段启动与最小 bootstrap

```text
进程宿主 app.Main
  解析最小启动前缀 → 默认图或固定读取 --bootstrap 文件
  → WithRoot[Launcher](启动图, root="bootstrap")
      CLI Launcher 选择命令
        run     → Source.Load → 解码业务图 → WithRoot[Runnable](root=main/显式值)
        manager → 可选 Source.Load → 编辑文档 → WithRoot[Runnable](Manager 服务图)
        help    → 命令元数据
```

第一阶段仅有不可再下放的约定：

- 处理开头的 --bootstrap FILE / --bootstrap=FILE 和基础 --help/-h。
- 为文件入口固定使用本地读取及已有严格单文档 YAML/JSON 解码；这一步不能再依赖尚未装配的 Source 插件。
- 启动根固定为 bootstrap，使用普通 use/config/deps；不猜唯一根，不新增专用 bootstrap 语言或业务配置保留字段。
- 没有 --bootstrap 时使用内置 Go 图。bootstrap 文件替换整个启动图，不与默认图隐式合并，也不递归加载另一个 bootstrap。
- 基础帮助不读文件、不构造图；详细命令帮助由 Launcher 生成。
- 宿主拥有 stdin/stdout/stderr、进程信号与 os.Exit；所有框架插件只返回错误，不退出进程、不另注册信号。
- 相对路径沿用进程工作目录，不 os.Chdir、不隐式改成 bootstrap 文件目录。首版不增加路径搜索/baseDir 策略。

前缀规则明确避免抢占业务参数：只从 argv 开头消费 bootstrap 选项；遇第一个非 bootstrap 选项/命令即停止，剩余参数原样交给 Launcher。遇 -- 不剥离它，而是交给后续解析器保持终止选项的语义。
例如 --config --bootstrap 中后一个 token 是业务配置路径，不被宿主当作启动选项；--bootstrap 必须出现在命令/其他参数之前。重复、缺值、空值属于用法错误。

宿主在固定读取前检查取消；已取消时通过 launch.Execute 的提前取消路径得到本次外层操作结果，不读文件。固定读取本身采用普通本地读取，随后进入作用域前再次检查取消；读取/解码失败仍为失败，不能被晚到信号追认。

## 5. 启动层接口（提案）

中立包 app/launch 定义协议和图执行，不 import app、标准预设或 Manager：

```go
type Invocation struct {
    Args []string
    In io.Reader
    Out io.Writer
    Err io.Writer
}

type Launcher interface {
    Execute(context.Context, Invocation) error
}

type Command interface {
    Name() string
    Help() string
    Execute(context.Context, Invocation) error
}

type Source interface {
    Load(context.Context, string) (configio.Document, error)
}

func Execute(ctx context.Context, bootstrap map[string]any, call Invocation) error
```

Execute 固定选择 bootstrap 根，调用 WithRoot[Launcher]，是嵌入式函数：不读取 os.Args、不创建信号订阅、不打印最终错误、不退出。nil ctx 与 app.Run 一致拒绝。Args 进入时复制；In/Out/Err 是宿主借用资源，插件不能 Close。嵌入式调用允许 nil In 表示空输入、nil Out/Err 表示 io.Discard，宿主 Main 则显式传进程流。

configio 是独立的普通工具包，不 import launch/app/build/registry，提供 Document（Data []byte、Origin string）、固定本地读取和严格解码函数。原 app 文件解码逻辑可迁入复用，保留整数、Unicode、重复键、单文档、别名键、安全诊断与错误链。Source 返回调用方拥有的稳定数据快照；Origin 是可显示标识，不应包含凭据。

Source 只负责取得原文，不选择 root、不构造图、不决定命令、不写回、不自动合并。run 的解码器在取得原文后工作；Manager 的编辑文档转换仍由 manager 包负责，不让 Source 认识 Document/PluginNode。

不新增可插拔 Decoder 协议。将来确有其他数据格式或组合源需求再单独设计，不能让固定 bootstrap 读取依赖这些扩展。

## 6. 默认图与注册边界

示意的普通启动图：

```yaml
bootstrap:
  use: pluginkit/app/cli
  config:
    defaultCommand: run
  deps:
    commands:
      - use: pluginkit/command/run
        deps:
          source: files
      # Manager 显式启用时再加入：
      # - use: pluginkit/command/manager
      #   config:
      #     addr: ':8080'
      #   deps:
      #     source: files
files:
  use: pluginkit/source/file
```

- app/presets/standard 返回默认图，显式、幂等登记 CLI/file/run 的内置 kind；不 import Manager。
- app.Main 才启用标准预设。仅 import app 或调用 Run/RunFile，不向 registry 登记这些新 kind，避免影响原嵌入式 catalog。
- 框架启动 kind 使用 pluginkit/ 命名空间，冲突遵循现有注册的编程错误约定；不静默覆盖或因同名存在就跳过校验。
- 可选 app/plugins/manager 由二进制显式引入注册。注册不等于启用；是否提供 manager 命令仍由启动图 commands 列表决定。
- 不扫描全部 registry 自动收集命令，不用后置 Wire 猜依赖，不增加隐式插件发现。

包依赖保持单向：

```text
app                    → launch + configio + presets/standard + build
presets/standard       → plugins/cli + plugins/file + plugins/run
plugins/cli,file,run    → launch/configio/build（按需要）
plugins/manager        → launch + manager + build/configio（按需要）
launch                 → configio + build
manager                → 现有 pluginkit/config/build，不 import app/launch
```

关键约束：run 插件直接调用 build.WithRoot，不调用 app.Run，否则 app→standard→run→app 形成环。标准插件包不通过 init 自动登记；标准预设在 Main 中显式启用，库路径无新注册副作用。可选插件可沿用用户显式空白 import 登记的习惯。

## 7. 命令路由与延迟动作

CLI 插件只在其显式 deps.commands 中路由。Name 必须非空、不能以 - 开头、不能占用 help，且唯一；defaultCommand 必须存在，配置错误在装配时失败。

- 默认 run 保留旧形式：myapp [--config path] [--root id]，默认 config.yaml/main。
- 新增显式形式：myapp run ...、myapp manager ...。
- help 是路由器的元数据行为，不强行做成依赖整个命令表的 help 插件，避免环：myapp help、myapp help manager、各命令 --help。
- 基础 myapp --help 只输出宿主/默认用法；自定义 bootstrap 的完整帮助用 myapp --bootstrap startup.yaml help。
- 每个命令解析自己的 FlagSet。首版 run 不透传业务参数；未知命令/参数、缺值和不允许的位置参数为用法错误。

所有启动图里的框架 Launcher/Command/Source 实例在 New/Prepare 阶段仅组装和校验描述，不读业务文件、不绑定端口、不启动目标业务。选中命令 Execute 后才执行动作。
Manager HTTP 服务及目标应用图不直接放进 CLI.commands 可达依赖中；由选中的命令建立独立的子作用域。这样构造完整启动图不会启动所有命令的服务，help 也不会碰业务 Source 或 Manager 端口。
用户自定义启动插件必须遵守同样的声明阶段约定，内核不新增副作用拦截器来猜测 New/Prepare 是否做了 IO。

命令流程：run 解析参数 → 读取一次 Source → 严格解码 → WithRoot[Runnable] → 回收后返回。
配置源不持有被应用借用的活动 reader；两张图不跨图引用实例、不重复接管资源。先完成子作用域（含清理），再结束 bootstrap 作用域。

## 8. Manager 边界与生命周期

### 编辑不等于执行

Manager 命令负责提供文档和服务配置；manager 包继续负责文档模型、UI、catalog、编辑 API 与诊断。
默认不构造业务插件、不调用业务 Run、不更新 Runtime。编辑/导入仅影响工作台草稿，不自动保存源文件，不改正在运行的启动图或应用图。现有导出/下载可继续使用；Source 不因此获得写权限。

首版 manager 无 --config 时启动空工作台；显式 --config 读取失败则报错，不隐式回退为空。--root 默认 main，选中的根必须存在，不套用 FromYAML 的自动推断规则。Manager 仍是通用图编辑器，不承诺所有可编辑根都实现 Runnable；run 的接口要求独立校验。

### 复用纯 Handler，不调用 manager.Run

新增 manager 命令选中后，才创建 Manager 服务子图。服务插件的 New 构造 handler/选项，不操作进程；Prepare 可绑定并启动其拥有的 HTTP 后台服务；Run 等待 context 取消或监听错误；Close 执行 Shutdown、等待服务退出并报告失败，必要的兜底停止仍由该实例负责。
这将 HTTP worker 明确归于 Prepare/Close 的后台资源，不依赖稍后的 Close 才让 Run 解除等待。监听失败直接返回调用链，不在 goroutine 中 os.Exit。所有清理失败通过 OperationError 保留，不能被 Canceled 掩盖。

旧 manager.New/Run 的签名和嵌入方式保留。新服务只复用纯 New 或其纯适配，不复用 Run 的信号/退出逻辑。

### 文档桥接与兼容

建议以两个小的纯适配解决 root 与初始文档问题，不扩大内核：

```go
func manager.FromYAMLWithRoot(data []byte, rootID string) (Document, error)
func manager.NewWithDocument(opts Options, doc Document) (http.Handler, error)
```

新导入函数复用现有 YAML→PluginNode 逻辑，但 root 由调用者明确给定；旧 FromYAML 继续自动推断。NewWithDocument 不改 Options 的字段布局，拒绝同时提供 InitialYAML 的歧义输入，复制初始文档而不调用业务构造函数。缺 root/非法文档结构在监听前失败；未知 kind/配置语义问题可作为编辑诊断呈现，不禁止用户进入工作台修复。

Manager 的输入/编辑格式仍以其已有 YAML/Document 契约为准；不能因为 Source 可读取字节就声称支持任意格式。启动/运行使用严格 YAML/JSON 解码；Manager 的完整 JSON 兼容性、UI 大整数和格式往返不在本轮承诺中。新桥接不得增加 float64 或 YAML 二次往返造成的额外丢失，不应把现有原文先塞进有损的通用 map 转换；相关边界须在实现中验收。

现有 ValidateBuild/OnChange/OnBuild 的 Go 回调保留，不尝试把函数塞入可 JSON 序列化的插件 config。首版插件默认仅提供现有静态诊断；试装配作为后续显式 TrialBuilder 能力，若启用必须用 WithRoot[any] 构造/Prepare/回收，不调用业务 Run，并明示 Prepare 可能有外部效果。
默认不新增写回 Store、保存接口、事件总线或脚本钩子；后续确需持久化应另设显式 Writer/Store，与只读 Source 分开。

## 9. 进程、错误和帮助的统一策略

- 只有 app.Main 订阅/释放进程信号与 os.Exit。launch.Execute、命令和 Manager 服务都只使用传入 context。
- 两层作用域都沿用 WithRoot/OperationError，嵌套失败逐层记录；内层纯取消只有在外层当时也已取消时才可能成为外层正常取消。
- 新增 launch.UsageError（字段/工厂可在计划中定），仅命令路由/参数解析主动产生；不打印原始 argv 或配置值。参数名/固定原因足够定位。
- 宿主自身的 bootstrap 前缀解析错误在创建作用域前直接返回 2。进入作用域后，只在自己最外层 bootstrap OperationError 的 StageUse 主因直接为 UsageError，且没有清理失败时返回 2；不遍历业务错误树寻找某个内层 UsageError。bootstrap 构造失败，即使 cause 的类型名相同，仍为 1。
- 清理失败优先为 1；纯协作取消且实际收到本启动器信号才为 0；其他失败为 1，成功为 0。固定 bootstrap 文件读取/解码失败返回 1，也不被晚到信号改判；不为此人为创建 OperationError。
- 最终错误只由宿主输出一次，保留内外阶段、实例身份、来源、安全解析摘要和 errors.Is/As。数据源或业务插件不得自行打印一份最终错误。
- app.Run/RunFile 保持直接运行业务图的嵌入式能力，不强制经过 CLI/注册标准命令，也不因启动图插件化而改变 nil ctx/main 默认值。

## 10. 首版验收与取舍

必须证明：

1. 原 app.Main/RunFile/Run 用法、配置有效性和退出规则不回退；仅 import app 不新增 registry 项。
2. 默认图无需 bootstrap 文件；显式文件不猜根、不合并、不递归，prefix/delimiter 和 --config --bootstrap 的路径语义正确。
3. 基础帮助不读文件/不构造图；详细帮助不调用 Source.Load、不构造目标业务、不绑定 Manager 端口。
4. 自定义命令/源是普通编译注册插件；缺 kind、接口不匹配、重复命令/保留 help/defaultCommand 缺失清晰失败。
5. run 只读一次 Source，完整保留整数/Unicode/严格解析；目标图和启动图独立回收。
6. manager 不带配置可用；显式坏路径失败；显式 root、多顶层候选、可编辑未知 kind、初始文档复制和数值不额外损失正确。
7. Manager 监听错误正常返回，信号只注册一次，取消后能回收服务；业务 New/Run 计数在纯编辑/help 中均为零。
8. UsageError/业务失败/初始化失败/晚到信号/嵌套操作/清理失败不混淆；两层退出与 typed nil 回归保持。
9. 不引入 app↔run 插件或 manager↔launch 的包环；Manager UI 仅显式引入时进入二进制；启动插件构造遵守声明阶段约定。

本稿选择“少量明确协议 + 普通库辅助函数”，不追求所有函数都可替换。固定 bootstrap 读取是必要入口，生命周期安全是统一机制；可变的来源与用户动作才做插件。

设计已确认并形成配套实施计划；用户后续已授权顺序实施及验证后创建新 PR，不操作 PR #4 的合并。
