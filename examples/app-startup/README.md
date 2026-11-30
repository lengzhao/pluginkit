# 可组合的 app 启动层

从仓库根目录执行：

```bash
# 没有 bootstrap 文件时仍使用默认 run 组合。
go run ./examples/app-startup --config examples/app-startup/config.yaml

# 显式文件替换整个启动图；详细帮助只读取命令元数据。
go run ./examples/app-startup --bootstrap examples/app-startup/bootstrap.yaml help
go run ./examples/app-startup --bootstrap examples/app-startup/bootstrap.yaml help manager

go run ./examples/app-startup --bootstrap examples/app-startup/bootstrap.yaml run --config examples/app-startup/config.yaml

# :8080 编辑器；Ctrl-C 取消并回收服务。
go run ./examples/app-startup --bootstrap examples/app-startup/bootstrap.yaml manager --config examples/app-startup/config.yaml
# 不带 --config 则打开空工作台。
```

所有相对路径基于进程工作目录；bootstrap 文件目录不会改变业务配置路径。
`--bootstrap` 必须放在命令或其他选项之前。没有自动发现、合并或递归 bootstrap。
默认业务 root 是 `main`，使用 `--root ID` 显式选择；不猜唯一根。

main 通过空白 import 显式注册 Manager；还须在 commands 中配置它才能使用。
不需要 Manager 的 binary 可去掉这个 import，继续使用默认 app.Main。
自定义命令/配置源仍是编译时注册的普通 Go 插件；只有被选中的命令 Execute 才执行动作，New/Prepare 必须保持声明阶段无业务 IO。

Manager 只读入初始配置并提供编辑、静态诊断与导出；不自动写回文件、不运行业务、不热更新。
未知 kind 可以进入工作台修复，结构错误或显式文件读取失败会终止启动。
原 manager.New/Run 及 Go 回调接口保留；回调不会通过 YAML 配置为脚本。

初始文档加载失败会显示配置源提供的可显示来源，并区分 YAML 解析、所选根缺失与文档结构错误；公开诊断不包含文档值。
