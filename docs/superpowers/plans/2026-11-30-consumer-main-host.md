# Consumer Main Host Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: executing-plans inline, one independent whole-branch review.

**Goal:** 实现已批准的 app.Main HostProfile 和真实 main 图 Invocation 桥，作为两应用共同前置。
**Architecture:** 只改 app 层；零参数旧路径保持；显式 profile 配置 bootstrap/prefix/signal/Finish；RunMain 复用 WithRoot。
**Tech Stack:** Go1.26.1，无新依赖。
**Spec:** [共同设计](../specs/2026-11-30-consumer-main-host-design.md)，用户已批准。

## Global Constraints
- 不改 build/registry/生命周期核心，不传 IO 到 JSON/context/global，不代替应用保留的 Runner owner。
- Main 可选参数的 func() 函数值兼容成本明确记录；不给未发布 API 标 v0.2.0。
- 不从创建 PR 授权推导合并/发布权限；消费者只提交正式版本。

## Review Focus
1. 零参数入口原帮助、信号、错误和退出完全保留。
2. invalid profile 在 bootstrap 构造前失败；Finish 恰好一次且在 cleanup 之后。
3. 借用 IO/Args 复制、无全局请求状态、RunMain 真构造/Run/关闭及并发隔离。
4. 子 context 取消不被反向传播，父取消仍由 WithRoot 冻结。
5. 开关启用/关闭与 prefix 文件覆盖不得互相吞参或丢失 cleanup。

## Task 1: Tests and API
- [ ] HostProfile/RunMain 缺失时观察 RED，覆盖旧 CLI 参数透传、自定义 code/诊断、cleanup 次序、非法 profile、main Scope/IO/并发/取消。
- [ ] 最小实现 HostProfile、Main variadic、RunMain 和 InvocationReceiver，复用 normalizeInvocation；不修改旧 default host 内部策略。
- [ ] 目标测试 GREEN；记录工具链/环境问题而非把环境失败当 RED。

## Task 2: Compatibility and validation
- [ ] 文档明确 profile opt-in、借用端口、Prepare 前不可依赖 IO、函数值迁移。
- [ ] 全仓 test/race-count2、vet、Linux386/Windowsamd64 build；独立审查前提交可复核 diff。

## Task 3: Review and PR
- [ ] 新上下文独立审查完整分支，按实际影响分级并修复有效问题，RED->GREEN 和最终绿验证。
- [ ] 新 PR 目标 main，读回 head/base/body；然后就正式版本前置取得具体发布授权，继续消费方可逆工作。
