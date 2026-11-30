# 启动层边界收敛设计

用户已批准先前分析中的四项，并授权本会话顺序实施、独立审查、验证后新 PR；不再扩展设计范围。基线为 PR #5 的 8d4e09a；开始时该 PR OPEN，新 PR 暂以其分支为目标，若先合并则核对基线后调整到 main。

1. 清理预算由 build 的资源所有者提供。Manager Close 使用传入的独立清理 context，不创建第二个五秒计时器；保留强制关闭、等待 worker、晚到错误与幂等性。正常受管路径的五秒清理预算不变。
2. 进程入口只保留 executeStartup→launchExitCode→最终输出这一条路径。预取消/晚取消测试迁移到该路径；删除仅旧测试使用的 runCommand。删除 phaseError 的未使用 id/use 字段与旧 phase 操作提取分支，保留实际对外 Error/Unwrap/CancellationOnly 行为及现有输出文字。
3. 在 app/plugins/internal/commandutil 使用普通工具函数复用 FlagSet 设置、帮助、安全参数错误与 Source 加载包装。run 仍默认 config.yaml/main，manager 无配置仍为空工作台、显式空值失败；保留 flag 终止符、值与位置参数语义，不引入新命令协议。
4. Manager 的 YAML→原始节点→实例映射由一个私有导入函数负责；旧 FromYAML 自动推根、宽松字段和原始错误格式保留，新 FromYAMLWithRoot 明确选根、严格结构和 ImportError 分类保留。统一遍历，不切换解码器，不改变校验顺序、数值类型、UTF-16、单/多文档接受范围或编辑快照。

对比：保持完全重复虽改动最少，但继续维护双路径；引入通用启动框架或更宽的内核 API 会放大范围。因此采用四项局部收敛。具体私有辅助函数由实施计划固定，公有 API 不增删。

不改根包/build 的生产代码；不改单节点 Manager 服务图、全局 kind 注册规则、别名检查、WithRoot/OperationError、配置比较快照、热更新、鉴权或旧 manager.Run。共享步骤不通过 import app 形成包环，编辑数据仍由 Manager 自己校验和复制。

验收：Go1.26.1 全量及 race -count=2、vet、Linux/386 Manager 测试编译与生产包构建、Windows/amd64 构建；真实信号与 HTTP 回归；最终独立审查整分支增量。交叉编译不等于目标平台运行。
