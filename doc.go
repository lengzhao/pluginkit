// Package pluginkit 提供插件类型登记、描述及可选的实例生命周期协议。
//
// init() 里应只调用 Register，不读取配置、不构造实例。
// 按 kind 查看配置字段和依赖扩展点见 Describe；PluginDescription.Template 可导出可填写配置骨架。
// 配置识别见 [github.com/lengzhao/pluginkit/config]，
// 实例化和可选的运行图管理见 [github.com/lengzhao/pluginkit/build]。
// Preparer / Closer 可用于受管理运行图的准备和资源清理。
// Runnable 定义可选的应用执行协议；通用入口见 [github.com/lengzhao/pluginkit/app]。
package pluginkit
