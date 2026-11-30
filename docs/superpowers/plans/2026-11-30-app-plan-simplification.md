# App Adaptation and Dependency Plan Simplification

> **For agentic workers:** REQUIRED SUB-SKILL: Use executing-plans, inline implementation and one independent whole-branch review.

**Goal:** 简化 app 错误适配、Runtime 依赖比较和 managed plan 依赖绑定，保持行为不变。
**Architecture:** app 保留进程错误显示/退出策略；build 只处理图与生命周期。规范化依赖直接比较；managed 预检保存字段绑定，构造时消费；非受管 Build/BuildInto 保留原验证时机。配置复制不变。
**Tech Stack:** Go1.26.1，无新依赖。
**Spec:** 用户已确认上一轮分析并直接授权本次实施，以本计划 Global Constraints 为具体约束。

## Global Constraints
- 保持公开错误文字、errors.Is/As 可达性、退出码、取消冻结、构造与清理顺序；不深搜嵌套业务 UsageError。
- 不改 copyDefinitions、配置 hooks、Runtime 快照/发布/所有权、WithInstance；不携带未合 PR7/8 的实现。
- JSON 依赖比较仅用于规范化图；列表次序/重复、缺失/null/空保持原语义。
- 依赖结构自定义 UnmarshalJSON 仍在原构造时调用；不移动到预检，不改缺失可选字段值、slice nil/empty 和动态类型检查。
- 纯重构先补原行为特征测试并在旧实现通过，不人为制造 RED；新增私有比较函数先 RED。每任务提交，最终全量/race-count2、vet、跨平台编译、独立审查后新 PR。

## Review Focus
1. ParseError 显示安全且原 cause 可达，适配后不改变 ParseError 的历史 As 可见性。
2. 嵌套业务 UsageError/清理失败不能变成进程参数错误或优雅取消。
3. 依赖列表顺序/重复与 nil/空语义不得被集合比较吞掉。
4. 预检不执行依赖自定义解码，构造保持其调用次数/失败优先级和可选字段初值。
5. Build/BuildInto 保留动态注入路径；managed interface 返回的动态类型仍需检查。

## Task 1: app 适配与默认图
- [ ] 原实现补解析错误安全文字、原始 cause 与 As 行为特征测试，运行 app 测试。
- [ ] phaseError 去掉重复 diagnostic 存储，保留 ParseError 为内部显示载体、Unwrap 延续原 cause 链；不改操作边界解释。
- [ ] executeStartup 仅在未指定 bootstrap 时构造 standard.Graph；无新公共抽象。
- [ ] go test ./app/... -count=2；提交 refactor(app): simplify parse error adaptation。

## Task 2: 规范化依赖比较
- [ ] 新 sameDependencies 缺失时 RED；独立真值表覆盖 string、[]string/[]any、nil/空、顺序/重复/键差异；冻结旧 JSON 比较作规范化有效输入差分。
- [ ] 用私有结构比较替换 sameJSON，调用方只有规范化输入；保留列表表示等价、nil map vs empty map。
- [ ] go test ./build -count=2；提交 perf(build): compare normalized dependencies directly。

## Task 3: plan 依赖绑定
- [ ] 原实现补预检前不调用 deps 自定义解码、实际注入一次、可选初值/顺序/重复、动态类型失败与 borrowed 不解码回归。
- [ ] managed prepareRootPlan 保存依赖字段索引与 ids；construct 消费预编译绑定，仍先 decodeValue 创建 deps 初值；legacy injectDeps 保留旧验证时机，共用字段赋值操作。
- [ ] 根节点遍历已提取的 depIDs 留在 node，topoSort/Runtime dirty 传播复用；BuildInto 不提前解析导致错误优先级改变。
- [ ] 全量 test/race-count2、vet、Linux386/Windowsamd64 编译；提交 refactor(build): bind managed dependencies in the plan。

## Task 4: 完成审查与 PR
- [ ] 记录验证与边界，不编造无基准的性能百分比。
- [ ] 独立只读 whole-branch review，修复有效问题并复核；创建一个针对 main 的新 PR，不合并。
