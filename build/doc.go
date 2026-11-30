// Package build 按配置构造插件实例图，并提供可选的运行期更新管理。
//
// Build 按 root id 构造一个类型化根实例；BuildInto 按目标 struct 填充多个扩展点。
// Scaffold / ScaffoldYAML 从目标 struct 反向生成 BuildInto 配置，默认引用所有兼容插件。
// 包内会先编译装配计划，再按依赖顺序执行构造。
// Collect 和 CollectInstances 可从 Result 中按类型筛选已构造实例。
// WireContributions 和 WireSetter 可把贡献者实例后置装配到收集器，避免构建图循环依赖。
// 有贡献者但找不到可装配的收集器时返回 ErrNoContributionsCollector。
// WithRoot 管理一次构建、Prepare、作用域回调与逆序 Close，失败返回 OperationError。
// WithInstance 使用相同作用域控制管理一个工厂创建的独立实例，不查注册表、不解析图、也不自动 Run。
// 回调必须结束所有资源使用，不能让根或依赖逃逸；静态路径没有更新句柄和比较快照。
// Build 保持一次性装配语义。需要更新时使用 Open 创建 Runtime，
// 通过 Use 使用当前运行图，通过 Update / UpdateInstance 重建受影响对象和消费者，
// 再统一发布新图；Close 按逆依赖顺序释放资源。不进行插件原位替换。
package build
