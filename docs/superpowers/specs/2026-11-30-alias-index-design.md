# 内核别名索引优化设计

状态：设计已获用户确认，当前仅整理实施计划。基于当前 099f1ea，只整理设计，不改代码或运行新实现基准。本项与 Manager 单实例作用域独立。

## 目标

stageRoot 当前对每个新候选扫描全部 live records 和此前 owned candidates；K 个新候选、L 个 live 实例时，身份检查最坏为 O(KL+K²)。用 staging 内的索引替换这些扫描，保持现有身份判等、错误优先级与资源所有权不变。

不做深层存储别名检测，不引入全局注册表、引用计数、锁、弱引用、unsafe、对象池或持久 Runtime 索引。Build/BuildInto 当前不使用受管 staging，不因此增加别名限制。

## 方案

| 方案 | 取舍 |
| --- | --- |
| A 保留扫描 | 小图零索引成本；大图检查次数增长快 |
| B 每次 staging 一个身份索引（推荐） | 预期 O(L+K) 身份检查与 O(L+K) 额外空间；简单、无需失效策略 |
| C Runtime 长驻索引/小图阈值混合 | 可能节省重建，但增加发布、退役和阈值策略；首版不采用 |

推荐 B。收益需要真实基准确认；若小图成本不可接受，返回设计评估，不先加入未经测量的阈值、缓存或池。

## 身份定义必须等价于 sameObject

私有 key 为 `(reflect.Type, uintptr)`。只有动态 Kind 为 Pointer 且 Elem.Size()!=0 的值产生 key。

| 输入 | 现有规则及索引行为 |
| --- | --- |
| nil interface | 无 key，不构成别名 |
| 非零大小 pointee 的指针 | 同动态类型、同地址才相同 |
| typed nil pointer | 产生该类型、地址 0 的 key；不可为“简化”改成忽略。正常 staging 随后会因 nil 值失败 |
| 不同动态指针类型、相同地址 | 不同 key；不新增底层内存检测 |
| 零大小 pointee 的指针 | 无 key，保留旧规则以免地址合并误报 |
| struct 值、map、slice、func、chan、unsafe.Pointer 等 | 无 key；不扩大到引用内容或 backing storage |

为 sameObject 保留成对真值表，并验证“两个值有相同有效 key”等价。新 helper 只做身份提取，不负责关闭、复制或存储业务对象。

## 一个 staging，一个索引

索引项包含 origin（live/candidate）及 *managedRecord；record 保留强引用，但只是借用引用，关闭责任仍只在 recordOwner。不能只依赖 uintptr 保活，也不能让索引取得第二份所有权。

1. 全部借用复用、没有新候选时不创建索引。
2. 首个成功构造、可生成有效 key 的新候选需要查询时，按需创建索引，种入全部 live records 的有效 key，包含此次将退役的实例，不能只保留 borrowed 子集。
3. borrowed 分支沿用现有跳过构造/Prepare/接管的路径，不作为 owned candidate 再登记。
4. 新候选构造失败先返回，保持原行为；成功值提取身份并查询索引。
5. 命中 live：仍报 `candidate ... aliases a live instance`；命中 candidate：仍报 `candidate ... aliases another candidate`，均保持当前 StageConstruct、ID/kind/cause。
6. 无命中才创建 managedRecord、交给 stage.owned，并登记 candidate 项。保留随后 nil/类型检查/Prepare 的顺序。
7. 失败只回滚 owned candidates，不 Close 命中的 live/借用对象，也不将重复返回值再登记为资源。
8. 索引在 staging 返回后释放，不参与发布 gate、ownershipTransfer、退役清理和 Runtime 持久状态。

live 先登记，candidate 只在无冲突时登记，因此一个表足以保留原先“先 live、再 candidate”的错误优先级。不为提早决定容量增加一次完整构造扫描；索引建立本身不调用用户代码。

若一次 staging 全为 borrowed，无索引分配；有新候选时，O(L+K) 描述仅针对身份检查，图预检、构造、Prepare 等整体耗时不在该复杂度结论内。

## 所有权与取消不变

索引是查询工具，recordOwner 是唯一资源所有者；不把两个模型合成“对象注册中心”。取消检查、构造/Prepare 时的失败冻结、关闭顺序、重复 Close 保护及 ContextError/OperationError 传播都不变。

WithRoot 首次装配与 Runtime.Open/Update 中共用 stageRoot，可自然受益；不修改 Runtime 复用判断。索引不替代配置比较快照、不为跨图/跨 Runtime 对象复用提供新保证。

## 正确性验收

- 身份真值表：同/异类型指针、typed nil、零大小、不同地址同内容、标量、非可比较 map/slice、共享 backing storage。
- 两个候选返回同一个对象：只登记并 Close 一次；第二个错误/节点身份与基线相同。
- 新候选返回 active 或即将退役的 live 对象：拒绝，失败回滚不关闭 live；后续合法更新仍可成功。
- borrowed 复用不被误判；全借用路径不产生索引；混合复用/新建顺序保持。
- 取消/Prepare 失败、nil/typed nil、原始 cause、ownershipTransfer 与 publication 既有回归保持。
- 保留一个测试侧扫描参考算法，与索引做表驱动及随机差分；不在生产保留两套可切换实现。

## 基准与采用门槛

在同一 Go 工具链/机器上对照扫描与索引，覆盖：

- 1/4/8 节点小图；64/256/1024 节点独立指针图。
- 首次 WithRoot/Open、全 borrowed 更新、只有不可索引值的候选、少量候选加大量 live、全量重建、早/晚冲突。
- 单独身份检查基准与完整装配基准，避免构造/IO 淹没索引成本。

记录 ns/op、B/op、allocs/op、多次运行的离散程度；确认全 borrowed 不增加索引分配，验证大图增长趋势改善。小图额外分配/延迟要单列，数值拿到后再确认是否采用；不预先编造“提升倍数”。基准变化不应换取错误语义、GC 保活或关闭次数的变化。

实现时仍以独立小 PR 交付：先锁定身份和所有权等价性，再提供前后基准。没有证据时保留扫描比引入复杂的自适应策略更合适。
