# Manager 单节点服务图简化设计

状态：设计已获用户确认，当前仅整理实施计划。基于当前 099f1ea（PR #6 的工作树），只整理设计，不修改产品代码、不提交或操作 PR。本文与别名索引设计独立；两者不要求同时实施。

## 目标与边界

Manager 命令现在把已知服务的 addr、原文、root、origin 放入 map，再通过注册表、图解析、配置 JSON 快照与解码，构造一个 HTTP 服务。这里实际需要的是“一次新实例的受管作用域”，不需要再表达依赖图。

目标是移除内置 Manager 命令的这张临时图，保留构造/Prepare/Run/Close、阶段与节点诊断、冻结的取消归因、清理错误、资源所有权及其测试保证。最小内核仍不认识 Manager、HTTP、文件、命令、信号或退出码。

不把资源生命周期改成 app 自己的 try/finally；不新增 Runtime、更新、后台监督器、全局所有权表、依赖注入工厂或可插拔生命周期策略。

## 方案

| 方案 | 结果 | 取舍 |
| --- | --- | --- |
| A 保留单节点图 | 继续 WithRoot，只封装图构建 | 公有内核 API 不变；仍有编码/解码、注册查找及图适配 |
| B 通用单实例作用域（用户已确认） | build 增加 WithInstance，Manager 直接提供纯构造函数 | 移除临时图；新增一个可复用的生命周期入口，必须和 WithRoot 共用机制 |
| C Manager 手写 Prepare/Run/Close | app 直接操作服务 | 初看代码短，但复制取消/清理/错误逻辑，不采用 |

推荐 B 的前提是实现真正共用现有所有权与操作结果机制；如果只能复制另一份生命周期控制器，退回 A。B 是公有 API 增量，需要独立审查，不因一个 HTTP 服务把 HTTP 策略移入内核。

## 拟议公有入口

```go
type InstanceInfo struct {
    ID  string
    Use string
}

func WithInstance[T any](
    ctx context.Context,
    info InstanceInfo,
    create func() (T, error),
    use func(context.Context, T) error,
) error
```

- ID 必填；Use 是可为空的诊断标签，不要求注册，不触发 Lookup。
- create 与已注册 New 一样不接收 context，负责纯构造；需要可取消启动动作放在 Prepare。nil create/use 和空 ID 在构造前以 StageResolve OperationError 拒绝。
- nil ctx 沿用 build 的 Background 约定；预取消不调用 create。
- 泛型保证根的声明类型；返回 nil/typed nil（含 unsafe.Pointer）仍在运行时以 StageTypeCheck 拒绝，不接管空值。
- create 成功后才取得唯一实例所有权，可选调用 Preparer；use 完成后回收可选 Closer。函数本身不自动调用 Runnable.Run。
- create 返回 error 时不取得返回值所有权，即使同时返回非 nil 值也不 Close，和现有构造路径一致。工厂负责其失败时尚未交出的资源。
- create 必须交出新建、独立拥有的实例，不交出借用实例。没有跨作用域的全局别名检测；该限制与独立 WithRoot 图相同。
- use 必须等待其业务工作结束，实例不得逃逸。Prepare 启动的后台资源由该实例 Close 停止并等待。

## 生命周期必须共用，而非仅同名

WithRoot 保留图解析、配置快照、全图预检、依赖排序与多实例 staging；WithInstance 只构造一个实例，不走 registry/配置编解码/依赖计划。

两条入口共用 recordOwner、closeRuntimeValue、captureFailure、operationOutcome/OperationError，并把作用域 context、初始化失败回收、use 结果冻结、正常退出回收收敛到同一私有控制流程。具体私有函数签名由实施计划确定，不公开 Scope/Session/Start/Stop/Wait；Runtime 的发布/复用流程不被强塞进该 use 回调流程。

| 结果 | 规定 |
| --- | --- |
| 构造失败 | StageConstruct，保留 ID/Use/原始 cause；ordinary failure 不因晚取消变纯取消 |
| nil 实例 | StageTypeCheck；在登记有效 owned 实例前拒绝空值；旧图路径的登记顺序不改 |
| Prepare 失败 | 冻结返回时的 context 与阶段；先回滚 Close，再释放派生 context |
| use 结束 | nil 结果也检查当时 scope ctx；StageUse 归因沿用当前规则 |
| 正常退出 | 先取消运行 scope，再 Close；每个 owned 实例使用内核独立五秒清理 context |
| 清理失败 | 独立保留，不能被主失败或 Canceled 覆盖 |
| use panic | 尝试取消/清理，再传播原 panic，与 WithRoot 一致 |

不扩展 create/Prepare/Close panic 的保证，也不声称期限能终止不合作的插件。所有失败返回本次 *OperationError，errors.Is/As 和主因/清理的诊断身份保持。

## Manager 接入

命令流程改成：解析参数 → 仅显式配置时 Source.Load → 填充 serviceConfig → WithInstance 创建服务 → 回调 Run。

serviceConfig 使用强类型值，Data 保持 []byte，Origin 原样按“可显示来源”契约传递。原文在 Source 返回的 owned 快照中；纯构造解析后 Handler 继续深复制初始 Document，不新增跨作用域借用。

WithInstance 的 info 固定 ID="manager"、Use=现有 ServiceKind，保留当前错误标签。构造函数仍是 newService，默认地址、root、空工作台、严格导入、安全诊断及回调不变。HTTP Prepare/Run/Close 不在此次重写，仍使用所有者给定清理 context。

bootstrap 图依旧只装配惰性命令与配置源。help 不创建服务或读取业务文件；源读取失败仍是加载错误，不变成 CLI UsageError。服务作用域结束后，外层启动图才回收。

## ServiceKind 兼容

移除命令内部临时图，不等于删除已有服务插件：保留 ServiceKind 常量、注册和原构造器适配，使用户显式写的服务图仍可运行。其 byte/base64 配置与现有图契约不变。此次不删 catalog 项、不改变重复注册冲突或空白 import 副作用。

因此内置命令不再依赖该 kind 的查找/图装配，但兼容入口仍可走 WithRoot。是否将来撤销这项兼容能力是另一个 API 决策，本稿不作决定。

## 验收与收益判断

- WithRoot/WithInstance 对等生命周期矩阵：预取消、构造错误（含值+错误）、nil/typed nil、Prepare/Use 失败、deadline、晚取消、清理失败、use panic。
- 原 Manager 命令、空工作台、显式坏配置/root、UTF-16/大整数、Origin、安全错误链、帮助无 IO、真实监听错误/信号/端口释放回归。
- 保留服务图 kind 的编译和真实运行兼容用例；不注册新 kind 也能直接使用 WithInstance。
- 工厂失败不关闭借用/未交付资源，成功实例仅关闭一次；不扩大 alias 保证。
- 对比单节点图与 WithInstance 的 ns/op、B/op、allocs/op；Manager 业务耗时分开测，不将去掉编码/计划步骤直接外推为用户可感知加速。
- 检查 API/私有控制流是否收敛，不能用增加一套框架换取删掉一个 map。没有实测数据前不承诺性能收益。
