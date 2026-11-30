# 生命周期核心与错误结果模型简化设计

日期：2026-11-30。状态：用户已确认方案 B、WithRoot 与 OperationError；已本地实施并验证，详见实施计划执行结果。
分析基准：PR #3 已合并；当前实现为该 PR head `73d5c9e`。

## 1. 目标与不变量

应用一次运行只需要：解析配置 → 预检查 → 构造/Prepare → 根调用 → 逆序 Close。
资源始终有明确所有者，失败原因在发生时记录，退出策略消费记录好的结果。

本设计同时解决两个相连问题：静态入口依赖完整可更新 Runtime；CLI 从最终聚合错误反推运行事实。
不重做插件注册、配置语言、实例图、快照比较、服务编排或热更新协议。

保持以下行为：

- New/Prepare 依赖优先；所有可达配置在首个 New 之前完成静态检查及配置校验。
- Prepare 失败的实例也回收；New 返回 error 的资源由该 New 自行清理。
- Close 消费者优先、共享实例只关闭一次、失败后继续关闭其他实例。
- 每个 Close 独立的五秒 background context，协作式截止；不改变现有清理策略。
- Run 必须结束业务 goroutine 并停止使用依赖后返回；不能并发关闭尚在使用的依赖。
- 构造函数不能返回由其他实例/运行图拥有的资源；保留现有明显对象别名拒绝行为，不新增引用计数或通用资源别名检测。
- 原有 Build/BuildInto 不自动调用 Prepare/Close，不改变其一次性装配行为。
- Open/Use/Update/UpdateInstance/Close、RootInfo、UpdateReport、build.Error 及 ContextError 继续兼容。
- app.Run/RunFile 的 nil context 校验、main 选择、文件加载、诊断脱敏、信号与退出码不变。
- 根调用 panic 时尝试清理并继续传播；New/Prepare/Close panic 不新增 recover 或完整回收承诺。

## 2. 方案比较与推荐

| 方案 | 内容 | 取舍 |
| --- | --- | --- |
| A：仅整理 Runtime | 私有函数拆分，app 继续 Open/Use/Close | API 零增加，但静态入口仍经过完整 Runtime，取消归因仍跨层 |
| B：共享核心 + 作用域入口（推荐） | 一份构造/所有权/回收逻辑；静态调用和可更新 Runtime 分别包装 | 新增一个有限作用域入口和一种可检查的操作错误，换取职责清晰 |
| C：独立静态框架 | 为 app 单独实现构建、Prepare、回滚、Close | 表面上最轻，但维护两份生命周期语义，容易再次分叉 |

用户已选择 B，并确认 WithRoot 与 OperationError 按本稿实施；A/C 仅保留作方案比较，不再重新开启选择。
不通过全局回调注册或跨包反射访问私有状态连接 app/build；也不搬迁整个 build 包来制造一个新的通用框架。

## 3. 分层与依赖

```text
app.Main / RunFile               文件、CLI、信号、退出码、展示
             |
          app.Run
             |
    build.WithRoot[T]            一次性作用域调用
             |
       共享生命周期核心 <------ build.Runtime[T]
    预检查、构造/Prepare、        更新比较、发布锁、Use 排空、
    新建实例所有权、回收          快照、实例复用、UpdateReport
```

共享核心留在 build 包的私有实现中。app 通过明确的作用域 API 使用它，不直接操作 owner、plan、snapshot。
原有 Build/BuildInto 可复用底层构造函数，但不被迁移到受管理资源协议。

### 已确认的唯一新增运行入口

```go
func WithRoot[T any](
    ctx context.Context,
    graph map[string]any,
    rootID string,
    use func(context.Context, T) error,
) error
```

- 它管理一个完整的新图，调用回调恰好一次，回调完成后统一清理；不提供长期根指针或更新句柄。
- 向回调提供作用域 context；完整图准备后，正常返回、使用前取消、失败和根回调 panic 的清理路径都先取消该 context，再 Close。
- 初始化失败沿用现有 Open 的时序：先回滚已拥有的记录，再释放包装层的派生 context；不为统一形式提前取消 Prepare 中启动的工作。所有失败仍按发生时的快照归因，不能被后续主动取消覆盖。
- nil 回调在构造之前报参数错误。ctx 规范化沿用 build 约定；app 继续先拒绝 nil context。
- rootID 不自动默认 main；main 默认值仍由 app 负责。
- 回调内使用根及依赖，业务 goroutine 必须随回调一起结束。无更新操作，不需要 Use 的发布锁。
- 根 ID/kind 直接来自编译计划，回调失败以新增 StageUse（值为 use）的 build.Error 携带它们；app 的展示层将该阶段映射为 run。原有 Runtime.Use 的返回行为不变，app 不重新解析图。

不新增 Session/Start/Stop/Wait 类型，不给用户增加一种必须自行配对 Close 的对象。

## 4. 生命周期核心与所有权

核心只提供三项内部能力：准备一次构建、执行所需的新建节点、关闭指定拥有的记录。
不负责判定哪些实例应更新，也不管理运行期间的锁。

context 生命周期由包装层负责：WithRoot 派生自己的作用域 context；Runtime 继续使用调用方传入的准备 context。核心不能在候选 staging 成功或所有权转移后自动 cancel，否则会误停 Prepare 启动的活动后台工作。静态初始化失败与完整图执行结束的取消/清理顺序按上节分别保持旧行为。

### 暂存所有权

- 新 scope 记录本次成功构造且已通过现有对象别名准入的新实例，顺序就是实际构造顺序。
- 来自旧图的复用实例只是借用引用，不进入该 scope 的 owned 列表。
- 类型检查/Prepare 失败时，新实例已经属于 scope，必须在回滚中关闭；明显的其他图对象别名不接管、不关闭。
- scope 对拥有的记录只清理一次，并缓存清理结果。它本身不加第二套锁，由静态调用或 Runtime 操作锁串行使用。
- 暂存构造参数在 staging 结束释放，包括复用而未构造的节点；不让持久计划保留构造期间分配的工作缓冲区。

### 静态调用

所有实例均为新建，scope 从构造开始一直拥有它们，根回调返回后逆序关闭。
不建立变更报告、复用索引、发布锁或更新比较快照；不持久化 definitions。
保持原来的输入校验与脱离调用方数据的能力；本轮不顺手删除 definitions 的 JSON 规范化往返，不改变不可达定义的有效性规则。

静态配置预处理结果直接供构造使用，不需要比较快照或特殊配置的快照复制回退。
钩子仍遵守已有的纯净、确定约定；默认值和构造参数的数据语义不变。

### Runtime 更新

Runtime 继续独立计算变化和复用集合，再借用核心构造候选图：

1. 候选准备期间，旧图照常接受 Use。
2. 准备/发布前失败，只关闭 candidate-owned 实例；旧图不变。
3. 取得发布写锁、等 Use 完成、检查取消后进行所有权转移。
4. 新建记录从候选 scope 转给新活动图；复用记录从旧图转给新图；退役记录留给旧图的清理范围。
5. 转移是锁内不会失败的内存操作；同一记录不能同时由两个 owner 负责 Close。
6. 发布成功后释放 gate，逆序回收退役记录；回收失败也保留已发布的新图。

不引入引用计数。应把“新建、借用、退役”三个互斥集合及转移规则显式写在内部数据结构和测试中。
Runtime.Close 仍先等待 Use 排空，再关闭当前拥有的全部记录；重复 Close 返回首次结果。

## 5. 错误结果：事实、聚合和策略分离

### 内部事实记录

所有受管理操作采用同一份私有记录；下面是概念结构，不是新增公开配置或要求照抄的类型名：

```text
failure:
  阶段、实例 ID/kind（若适用）
  原始 cause
  失败发生时的 context.Err()
  分类：业务/框架失败，或协作取消

operation outcome:
  primary failure（可无）
  cleanup failures（按实际清理顺序，可有多个）
```

Update 的 changes/committed 继续由 Runtime 管理，不塞进通用 outcome。
成功没有错误结果；失败只有一个主因和可能多个清理错误。不要再同时维护多份独立的 joined error 和清理列表作为事实来源。

### 取消归因规则

在失败发生的边界判断一次，而不是在所有 Close 完成后判断：

| 来源 | 归因 |
| --- | --- |
| 框架自己的 context 检查返回 context.Canceled | 协作取消 |
| Prepare 或根回调报纯取消，且当时 context 已是 Canceled | 协作取消 |
| Prepare 或根回调主动报 Canceled，当时 context 仍有效 | 失败；后续信号不能改判 |
| 解码、校验、New 返回错误 | 失败，保持现有阶段规则 |
| 根回调返回 nil，但返回时 context 已取消 | 记录该 context 错误；主动取消作用域必须发生在快照之后 |
| 任何 Close 错误，包括 context.Canceled | 清理失败，不能算正常取消 |
| DeadlineExceeded | 保留超时错误，不把它当成正常信号退出 |
| 业务 errors.Join 同时包含取消和其他失败 | 失败 |

业务自己返回的聚合错误仍须逐分支检查；只把这个检查限定为“当前插件/回调返回的 cause”，不再让它理解 app.phaseError、build.Error、所有清理阶段和最终框架错误树。
检查保留 typed nil 防护。不要用单次 errors.Is(err, Canceled) 忽略同一个 join 中的其他错误。

内部 cause 也可能是子操作的结构化错误，不能把“底层有 Canceled”抹平成正常取消：

- OperationError 使用已记录的 CancellationOnly；它被外层 join 包裹时，其他分支仍须逐个检查。
- app 私有展示包装提供同名的只读方法，只转发它直接包装的本次 OperationError；加载/解析/参数失败一律 false。build 只依赖这个窄的结构化方法契约，不反向 import app。
- 旧 build.Error 通过 build 内部的兼容适配读取阶段和 ContextError；Close/Construct/Validate 等失败不能因 cause 是 Canceled 就变成正常取消。这部分兼容知识留在 build 内部，不能虚称所有阶段检查都可删除。
- 即使子操作报告纯取消，外层 Prepare/回调发生失败时自己的 context 仍有效，也按外层失败处理。


### 新作用域入口的可检查错误

WithRoot 的非 nil 错误使用新增 `*build.OperationError`，内部字段私有，提供：

```go
func (e *OperationError) PrimaryError() error
func (e *OperationError) CleanupErrors() []InstanceError
func (e *OperationError) CancellationOnly() bool
func (e *OperationError) Unwrap() []error
```

- PrimaryError 保留阶段、实例身份、原始 cause 和已有 errors.Is/As 链。
- CleanupErrors 返回独立列表副本；每个条目的 Err 是带 StageClose/ID/kind 的 build.Error，Unwrap 保留原始清理 cause，不修改 InstanceError 现有字段布局。旧 UpdateReport 的 CleanupErrors 仍按其现有约定保存原始 cause，由同一内部记录适配。
- CancellationOnly 只在存在协作取消主因且无任何清理失败时为 true；不是对当前 context 或最终错误文本再计算。
- Unwrap 包含主错误与所有带阶段/身份的清理错误，每个逻辑失败出现一次。
- Error() 只负责展示；结果构造完成后不再读取 ctx、Runtime 或信号状态。

这避免给 app 增加另一套 RunResult/Execute API。公开 app.Run/RunFile 仍返回 error；可通过 errors.As 获取本次作用域的 OperationError。

### 兼容适配

- 旧 Open/Update/Close 使用同一内部 outcome，但按原有返回类型适配，不强制所有旧错误都包上一层 OperationError。
- UpdateReport 的 Committed、Changes、Failure 与 CleanupErrors 的阶段、顺序和含义不变；原始 cause 与用于展示的阶段包装由同一记录派生。
- build.Error 的公开字段布局不变；ContextError 继续保持既有 Prepare 失败快照语义，不要求调用方迁移。新作用域回调的取消状态由 OperationError 的记录提供，不扩大 ContextError 的既有职责。
- app 的阶段/解析展示包装保留；取消判定不再依赖其私有 contextErr 字段。解析诊断机制不属于本轮改造。
- RunFile 在读取文件前发现已取消时，也必须产生本次外层作用域的取消结果且不读文件，不能留下只携带裸 Canceled 的旁路，使 CLI 丢失正常退出判定。
- app.Main 只检查本次外层 OperationError 的 CancellationOnly，并确认收到本启动器的信号，再决定是否将取消映射为 0；不能拾取业务错误树中的某个内层 OperationError 代替外层结果。
- 参数错误为 2，加载/执行/清理失败为 1，成功或正常信号取消为 0。嵌入式 Run 不把取消变成 nil。
- 精确错误字符串不作为稳定 API，但保留阶段、ID/kind、安全解析摘要及单次最终输出，errors.Is/As 和直接 sentinel 返回的旧 API 分支应保持原约定。

## 6. 预期简化与成本

可以移除 app 对最终 framework error tree 的阶段猜测、根调用是否进入的 called 补偿状态，以及静态入口完整 Runtime 的包装。
scope 的回调是否进入、context 检查与归因统一由作用域 runner 负责；状态仍需要记录，不能仅换位置后声称已删除复杂度。

动态更新自身的比较、快照、借用关系、Use 排空和发布锁是需求固有成本，予以保留。
本设计新增一个作用域函数和一种操作错误，该取舍已随方案 B 获用户确认。

不承诺当前阶段有具体速度提升。验收应观察静态路径不再创建 Runtime/更新快照，并以基准测试证明成本变化。

## 7. 验收与实施边界

后续实施可分两层，但每一步都必须保持可运行：先抽出拥有记录与回收核心、让 Runtime 适配；再增加 WithRoot/OperationError 并迁移 app。不在本轮设计阶段执行。

至少保留并验证：

- 两种调用路径相同的 New/Prepare/Close 顺序、共享依赖只关闭一次、Prepare 失败回收。
- New 失败、类型检查失败、初始化取消、根 panic、重复 Close、清理失败继续清理。
- 候选失败不关闭复用实例；发布前取消不换图；发布后清理失败仍 Committed=true。
- 锁内所有权转移无重复 owner、旧 Use 排空后才关闭、退役集合只关一次。
- 纯取消、主动取消错误、晚到信号、取消加业务错误、取消加清理错误、超时、typed nil。
- 单独的原始业务聚合错误、嵌套 OperationError，不能被 CLI 当成外层正常取消。
- Build/BuildInto 行为、RootInfo、UpdateReport、build.Error.ContextError、诊断脱敏和 errors.Is/As 回归。
- 静态特殊配置无需比较快照；动态配置保留 PR #3 的命名指针、NaN、私有引用、循环及复制预算语义。

设计已确认，后续实现已获授权并完成。推送与新 PR 依用户后续授权执行，不自动合并或部署。

## 8. 设计审阅

独立 builder check 已对照现有 build/runtime.go、build/errors.go 和 app 实现检查，未发现阻止制定实施计划的实质缺口。context 与所有权转移的边界已进一步明确：转移不取消 Runtime 的准备 context，初始化回滚保持现有取消时序。方案 B 及新增 API 已获用户确认。

