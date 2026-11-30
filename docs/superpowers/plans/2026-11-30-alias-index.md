# Staging Alias Index Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 用 staging 内按需建立的身份索引替换别名线性扫描，保持判等、错误和资源所有权等价，并以基准决定采用。

**Architecture:** 索引 key 为动态 reflect.Type 与地址，entry 借用 managedRecord 强引用并标记 live/candidate；recordOwner 仍是唯一关闭责任方。只替换 stageRoot 的查询，不改 Runtime 发布/复用与对象判等范围。

**Tech Stack:** Go 1.26.1、标准库 reflect/testing，无新依赖。

**Spec:** [已确认设计](../specs/2026-11-30-alias-index-design.md)。本次仅整理计划，未授权实施；与 WithInstance 计划独立。

## Global Constraints

- 不做深层存储别名检测，不引入全局注册表、引用计数、锁、弱引用、unsafe、对象池或持久 Runtime 索引。
- 私有 key 为 `(reflect.Type, uintptr)`。只有动态 Kind 为 Pointer 且 Elem.Size()!=0 的值产生 key。
- typed nil pointer 产生类型与地址 0 的 key；零大小 pointee 不产生 key。
- live 包含此次将退役的实例，不能只保留 borrowed 子集。
- 构造失败先返回；别名命中先于资源登记，登记后才 nil/类型检查/Prepare。
- Build/BuildInto 不增加别名限制；不修改 WithInstance 或 Manager 服务图。
- 首版不加入阈值/缓存/池。收益不足则回到设计评估，不暗改采用策略。

## Review Focus

1. typed nil 与 nil interface、零大小指针不能被统一为一种“空对象”（任务1）。
2. 相同地址不同动态类型，或 map/slice 共享存储，不能扩大为别名（任务1）。
3. 返回将退役 live 对象仍要拒绝，失败不关闭 live、不重复接管（任务2、3）。
4. 索引持有强引用但不获得关闭权；全 borrowed/全不可索引候选无索引表分配（任务2、3）。
5. 小图时间与分配成本单列；不能用身份微基准替代完整装配证据（任务4）。

---

## 文件布局与前置检查

| 文件 | 责任 |
| --- | --- |
| build/identity.go、identity_test.go | objectIdentity 与严格等价的 objectKey |
| build/alias_index.go、alias_index_test.go | staging 局部索引、lazy 初始化与差分验证 |
| build/managed.go | 替换两段扫描，保持登记/失败顺序 |
| build/managed_test.go、runtime_test.go、with_root_test.go | 所有权、live 退役、取消及 nil 回归 |
| build/alias_index_benchmark_test.go | 候选版本的身份检查微基准（扫描参考与新索引） |
| build/alias_managed_benchmark_test.go | 仅依赖既有公有 API、可复制到 BASE 的完整图/更新基准 |
| docs/benchmarks/alias-index.md | 实测环境/前后结果/采用结论（实施时创建） |

- [ ] 实施授权后核对最新基线和未合并 PR，单独隔离分支；不自动合并 WithInstance 或其他 PR，不捎带其公有 API。
- [ ] 记录 BASE，固定 Go1.26.1，运行整仓基线；先添加兼容原扫描的完整路径基准，在 BASE 代码上记录数据，不能把不同 fixture/工具链结果当作对照。

## Task 1: 锁定对象身份语义

**Produces:** 私有 `type objectIdentity struct { typ reflect.Type; addr uintptr }`；`objectKey(value any) (objectIdentity,bool)`，bool 表示身份有效。

- [ ] 写 `TestObjectKeyMatchesOriginalIdentity`，新增 helper 缺失时 `go test ./build -run TestObjectKey` 先失败。每对数据的预期来自字面真值和冻结的旧谓词，不从新 helper 计算。
- [ ] 覆盖：nil interface 无 key；同类型同指针 true；不同地址同内容 false；命名指针转换共享地址但动态类型不同 false；同类型 typed nil 非零大小指针有 key 且两者相同；不同 typed nil 类型不同；零大小指针无 key；标量、map/slice/func/chan/unsafe.Pointer 均无 key。测试不需引入 unsafe 构造地址。
- [ ] 在 identity_test.go 保留仅测试侧 `originalSameObject(a,b any) bool`，逐字固定当前 Type/Kind/Elem.Size/Pointer 条件；后续生产 sameObject 不改写成新 key 谓词后再用作测试 oracle，避免差分自证。
- [ ] 实现 objectKey，仅提取身份；`go test ./build -run TestObjectKey -count=2` 通过。此时不替换 staging 扫描、不移动所有权。
- [ ] 提交 `refactor(build): define equivalent object identity keys`。

## Task 2: 实现局部索引并做差分

**Consumes:** objectIdentity/objectKey、managedRecord。

**Produces:** 私有 `aliasSource`（none/live/candidate）；`aliasEntry{record *managedRecord; source aliasSource}`；`aliasIndex map[objectIdentity]aliasEntry`；`(*aliasIndex).lookup(value any, live []*managedRecord) aliasSource`；`(*aliasIndex).addCandidate(r *managedRecord)`。

- [ ] 写 `TestAliasIndexMatchesScan`、`TestAliasIndexLazy`，新实现缺失先运行失败。测试侧 `scanAlias(live,candidates,value) aliasSource` 按原先 live→candidate 顺序使用 originalSameObject，绝不调用新 objectKey。
- [ ] 表驱动及固定随机种子差分：混合动态类型、重复对象、typed nil、零大小、不可比较 map/slice、不同来源前缀；先构造 live，再依次 lookup，未冲突才模拟登记候选。断言分类逐项相等。
- [ ] 实现 lazy：lookup 无有效 key 立即返回 none 且保持 nil 表；首个有效 key 查询时种入全部 live 的有效 key；无冲突的有效候选登记借用 record。map entry 保留 record 引用，不只存 uintptr；方法不调用 Prepare/Close/take，也不维护 Runtime 持久状态。
- [ ] 加 `FuzzAliasIndexMatchesScan` 的种子和固定池选择，执行普通种子及 `go test ./build -run '^$' -fuzz=FuzzAliasIndexMatchesScan -fuzztime=10s`；GC 压力下运行差分，但不把终结器触发时间作为通过条件，不添加生产观测字段。
- [ ] `go test ./build -run 'TestAliasIndex|TestObjectKey' -count=2`、对应 race 通过；此时 staging 仍用扫描，便于独立验证索引。
- [ ] 提交 `feat(build): add staging-local alias lookup`。

## Task 3: 接入 staging，保持所有权

**Consumes:** Task2 的索引；stageRoot 保留唯一 owned recordOwner。

- [ ] 先为原扫描补 `TestCandidateAliasOwnership`、`TestRuntimeRejectsRetiringAlias` 特征回归：两构造器同对象仅 Close 一次；返回 live/retiring 对象拒绝但不 Close 它；候选失败只关已取得的独立候选；随后合法更新仍成功。精确检查 StageConstruct、失败节点/kind、两类原始错误文字和关闭次序。
- [ ] 加全 borrowed 混合复用、新建节点构造失败、nil/typed nil、Prepare 失败/取消的矩阵。全 borrowed 不重新构造/Prepare；nil 错误仍为原 TypeCheck，别名错误不先登记重复对象。先在扫描实现运行，记录行为基线。
- [ ] 在 stageRoot 声明零值 aliasIndex；保留 borrowed continue 与构造错误分支。新值 lookup 根据 source 返回原错误；无冲突后维持 owner.add，再 addCandidate，然后原 nil/类型/Prepare 顺序。索引初始化/使用均在 staging 内，不接入 gate/partitionOwnership。
- [ ] 删除不再有生产调用的 sameObject（测试参考实现独立保留）；不改 executePlan 的静态 Build/BuildInto 行为。检查 map entry 不 take/Close，live 包含完整当前图而非 borrowed map。
- [ ] `go test ./build ./app/... -count=2`、`go test -race ./build` 通过；对比全 borrowed 更新前后分配，不能把整个 Runtime 的既有分配误称为零。
- [ ] 提交 `perf(build): replace managed alias scans with an index`。

## Task 4: 基准、采用判断与独立审查

**Interfaces:** 生产仅一个索引实现；旧扫描只存在测试/BASE 对照，不增加性能开关。

- [ ] `BenchmarkAliasLookup` 对比冻结参考扫描和索引：全新、全无效 key、少量候选/大量 live、早/晚冲突。两侧使用相同数据，索引初始化算入一次 staging 成本，不只测预热命中。
- [ ] 在 alias_managed_benchmark_test.go（外部 build_test 包、自包含 fixture）中，`BenchmarkAliasManagedLifecycle` 覆盖 1/4/8/64/256/1024 节点 WithRoot/Open；`BenchmarkAliasRuntimeUpdate` 覆盖全 borrowed、少量变化、大量重建。实例无外部 IO、别名样本有真实共享，测试注册按轮次独立。
- [ ] BASE 和候选使用相同 fixture/机器/Go：`go test ./build -run '^$' -bench '^BenchmarkAlias(ManagedLifecycle|RuntimeUpdate)$' -benchmem -count=5`。若 BASE 无 benchmark 文件，仅复制自包含、只使用既有 API 的 alias_managed_benchmark_test.go 作为未提交测试载荷到独立临时 checkout；不复制依赖新私有索引的微基准，否则 BASE 无法编译。微基准扫描/索引对照在候选版本单独运行。不要在当前工作区切换 HEAD或修改两侧生产算法来制造对照。
- [ ] 写 docs/benchmarks/alias-index.md，列 ns/op、B/op、allocs/op、波动、大小图与全 borrowed 数据。复杂度结论仅针对身份查询。大图应显示增长改善，全 borrowed 不新增索引分配；小图代价单列。若收益证据不足或小图代价不可接受，停在性能结论阶段反馈，保留可核查代码/结果，不偷偷加阈值或声称已达采用门槛。
- [ ] Go1.26.1 全量 test/race `-count=2`、vet、diff --check；Linux/386 和 Windows/amd64 全仓 build，必要目标包测试编译；不把交叉编译当作运行验收。
- [ ] 独立审查身份等价、强引用/借用、回滚不关闭 live、错误顺序和基准公平性。有效问题补回归并修复；单独报告采用结论及尚无证据的部分。
- [ ] 提交 `test(build): document alias index equivalence and benchmarks`。后续提交/推送/PR 依实施授权执行，本次仅交计划。

## 自检与交付

Task1 固定 key 语义；Task2 证明索引和原扫描等价；Task3 证明 staging 所有权/错误路径；Task4 判断性能并审查。顺序 1→4，独立于 Manager/WithInstance，最终独立 PR。不存在必须先引入公有单实例入口的依赖。
