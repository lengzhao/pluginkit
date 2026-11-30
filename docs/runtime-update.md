# 运行期重建

PluginKit 提供一次性构建与可选的运行图管理。`Build`、`BuildInto` 行为不变。
需要更新时，使用 `build.Open[T]` 创建 `*build.Runtime[T]`：

```go
runtime, err := build.Open[App](ctx, graph, "app")
if err != nil { return err }
defer runtime.Close()

err = runtime.Use(ctx, func(app App) error {
    return app.Handle(ctx, request)
})
report, err := runtime.Update(ctx, newGraph)
report, err = runtime.UpdateInstance(ctx, "filter", definition)
```

插件构造函数、业务方法和配置格式无需添加代理或替换协议。宿主需要在业务入口接入 Use。
不导出当前根指针，不提供 Result() 获取长存活的对象引用。受影响的对象会重新构造，身份
和内存状态可以改变；外部已保存的旧指针不会自动更新。类型 T 是每版根对象都需满足的契约，
跨 kind 改变具体根类型时应选共同业务接口作为 T。

## 构建和计划

Open 保存脱离调用方内存的完整规范化配置，只构建 root 可达的实例，与 Build 的范围一致。
所有定义需可 JSON 序列化，快照通过 UseNumber 保留大整数精度。不可达定义不构造、不准备；
整体 Update 可增删或修改它们，指定 UpdateInstance 的目标必须已在活动图中。

更新先完成图解析、依赖排序、静态类型检查，以及可达节点的 config decode/default/validate，
再执行构造函数。构造返回接口时无法静态确定所有动态类型，实际注入和根断言仍可能失败。
配置比较采用独立的类型化默认值快照及 reflect.DeepEqual，不重新 JSON 序列化：保留 nil 与
空集合、指针零值和字段语义，同时允许省略默认值与显式相同默认值等价。常见配置的 decode/default/validate 每次计划只执行一次，比较快照与构造参数独立；含不可安全复制的私有引用、opaque/NaN 值或超出快照复制预算的配置保留原先独立准备构造参数的路径。
配置钩子必须纯净、
确定，不依赖时间或外部状态。函数等不可比较配置会保守地导致重建。

变化种类包括 kind、有效配置、依赖绑定、新增节点或可达性变化。依赖优先遍历新图：
节点自身变化或任一依赖需要重建，它就重建。这样变化会传播到所有消费者直至 root，
消费者的构造期索引和缓存随其构造函数自然刷新。未变化且依赖不变的节点复用原对象，
不重复 Prepare 或 Close。删除或不再可达的旧节点在新图发布后清理。

依赖关系必须完整表达在 deps 中。全局查找、事后 Collect/Wire、缓存其他实例、构造期
修改依赖等隐藏关系无法被自动分析；不要据此假设该类对象可以安全复用。需要动态后置
装配的应用应先显式建模相关依赖/生命周期，本功能不自动重放 WireContributions。

Update 接收完整目标图，允许增删实例、修改绑定或集合成员；root ID 保持不变，不能删除 root。
UpdateInstance 接收单个完整插件定义，省略 deps 时保留旧绑定，显式空 deps 则删除绑定。
配置字段不做 patch 合并，省略字段使用插件默认值。定义中的内联子节点会合并进目标图，
可影响已有同 ID 节点；报告会列出这些节点和消费者。未再使用的内联定义可能作为不可达
定义保留，需清除定义时通过完整 Update 给出期望图。指定更新不能新增未知顶层 ID。

## 发布与失败

Update/UpdateInstance/Close 通过操作锁串行执行，不会相互覆盖。Use 可以并发执行。

1. 候选构造及 Prepare 期间，旧图继续接受 Use。
2. 完整候选准备成功后取得业务写锁，暂停新 Use，等待当前回调全部退出。
3. 取得锁后再检查 context 取消；未取消才一次性发布完整候选图和配置。
4. 释放业务锁，新调用使用新图；逆依赖顺序清理旧图中未被复用的对象。
5. 操作锁持续到清理结束，后续更新和关闭会等待；新业务调用不受旧图清理阻塞。

不会发布部分构造的图。校验、构造、准备或提交前取消时，保留旧图，仅逆序清理本次新建对象，
绝不清理复用对象。构造函数失败须自己清理失败资源，不能返回半成品让库接管。
独立新对象是构造函数的约定；显然的非零大小相同指针会被拒绝，框架不能检测所有资源别名。
构造函数返回共享单例、不同对象共享待关闭资源等做法不适用于受管理重建。

UpdateReport.Committed 表明是否已经发布新图。Changes 按新图依赖优先顺序列出计划，
再列出旧图移除项；每项只包含 ID 和 Action（unchanged、rebuilt、added、removed）。
动作在失败时也保持原计划，仅 Committed=true 时表示生效，不再混入执行状态。
Failure 单独记录候选构造、准备或阶段取消出错的实例 ID 与错误；校验和发布阶段的全图
错误直接通过返回值报告，Failure 可为 nil。未提交时已构造的候选均会尝试清理，不代表部分发布。
无有效变化返回 Committed=false 和 nil error，并保存新配置定义。
清理错误通过 CleanupErrors 指明实例 ID，并与主错误聚合。Failure 与 CleanupErrors
统一使用 InstanceError 记录。提交后清理失败返回 Committed=true 和非 nil error，Failure 为 nil，
新图仍然生效；重试同一配置不会重新执行已提交的重建或重复清理。

## 生命周期和资源边界

根包只提供可选生命周期：

```go
type Preparer interface { Prepare(context.Context) error }
type Closer interface { Close(context.Context) error }
```

不实现它们的普通插件也可以重建。含资源或后台任务的插件必须提供正确清理，或由宿主适配。
Prepare 在依赖已经准备好后调用，清理按相反顺序。Prepare 部分失败后仍可调用 Close。
Runtime.Close() 不接收 context；每次插件 Close(ctx) 获得独立五秒清理 context。
取消是协作式的，锁等待与清理不承诺强制截止。清理失败后仍尝试清理其他对象；因此
Close 返回前必须停止自身对依赖的使用，不能把后台工作留给已关闭的依赖。

Use 回调必须覆盖这次操作的全部资源使用。根对象、依赖、返回流、异步任务不能逃逸；
流必须在回调内消费并关闭，子 goroutine 必须在回调返回前退出。Use/生命周期回调/构造函数
不得同步重入同一 Runtime 的方法，也不能递归 Use：写锁等待时递归读锁会死锁。
Use 回调报错或 panic 时通过 defer 释放锁；构造和生命周期 panic 不被框架 recover。

新图准备时不能不可逆地修改共享依赖或外部状态。一次性发布只保证运行图入口一致性，
不保证数据库写入等外部副作用回滚。独占端口/文件、无法重复构造的对象、长运行 Run 循环、
内存队列与会话迁移都不是自动解决的；它们可能需要专门交接或宿主重启，候选构造失败时旧图保留。

Close 等待当前 Use 结束，标记关闭后拒绝 Use 和更新，并逆序清理当前图。重复 Close 返回首次
清理错误，不重复关闭对象。无论更新失败与否，都不能在外部关闭由 Runtime 管理的实例。

运行示例：`go run ./examples/rebuild`。


`Runtime.RootInfo()` 返回当前根实例的 `(id, kind)`，不暴露根对象；更新后返回新 kind，关闭后保留 id、kind 为空。与其他 Runtime 方法一样，不应在 Use 回调内同步调用。


## 静态入口与共享核心

单次调用可用 `build.WithRoot(ctx, graph, rootID, func(scope context.Context, root T) error)`，它不创建 Runtime、更新快照或发布锁。app.Run 已使用该作用域入口。静态图与 Runtime 共用预检查、构造/Prepare、拥有记录和逆序回收，但 Runtime 单独负责变化比较、借用/退役集合及发布。

候选 owner 只拥有新建记录；复用实例仅借用。发布前失败只回收新对象。Use 排空且检查取消后，在发布锁内把新建/复用记录转给新图，旧图只留下退役记录待回收；不引入引用计数。转移不会自动取消调用方传入 Prepare 的 context。

WithRoot 返回的 OperationError 将主失败和清理失败分开，取消状态在源头冻结。其 CleanupErrors 的 Err 带 StageClose/ID/kind 包装，原 cause 可解包；原有 UpdateReport.CleanupErrors 继续保留原始清理 cause，字段含义、顺序、Committed/Failure 以及旧 API 的直接 sentinel 分支不变。
