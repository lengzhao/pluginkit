# WithInstance 本地基准

Go 1.26.1，macOS arm64 / Apple M4；benchtime=100ms，count=5，顺序运行，以下为中位数（括号为 ns/op 最小–最大）。BASE f15a26a 与候选使用同一既有 ScopedRootLifecycle fixture；微基准不含 IO。

| fixture | ns/op (range) | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| BASE BenchmarkScopedRootLifecycle/flat/scoped | 3586 (3378–12677) | 6635 | 78 |
| BASE BenchmarkScopedRootLifecycle/flat/runtime | 3750 (3516–3869) | 7147 | 82 |
| BASE BenchmarkScopedRootLifecycle/nested/scoped | 10690 (10476–10709) | 15649 | 214 |
| BASE BenchmarkScopedRootLifecycle/nested/runtime | 10949 (10920–10982) | 16418 | 222 |
| BASE BenchmarkScopedRootLifecycle/private-nan/scoped | 2298 (2281–2383) | 4970 | 54 |
| BASE BenchmarkScopedRootLifecycle/private-nan/runtime | 2721 (2715–2924) | 6627 | 69 |
| current BenchmarkInstanceRootLifecycle/bytes-0/root | 3805 (3724–3915) | 5842 | 77 |
| current BenchmarkInstanceRootLifecycle/bytes-0/instance | 334 (315–346) | 496 | 10 |
| current BenchmarkInstanceRootLifecycle/bytes-65536/root | 712368 (704927–750155) | 916754 | 96 |
| current BenchmarkInstanceRootLifecycle/bytes-65536/instance | 308 (307–315) | 496 | 10 |
| current BenchmarkScopedRootLifecycle/flat/scoped | 3494 (3363–3523) | 6635 | 78 |
| current BenchmarkScopedRootLifecycle/flat/runtime | 3538 (3513–3599) | 7147 | 82 |
| current BenchmarkScopedRootLifecycle/nested/scoped | 10627 (10555–11251) | 15649 | 214 |
| current BenchmarkScopedRootLifecycle/nested/runtime | 11424 (11340–11558) | 16418 | 222 |
| current BenchmarkScopedRootLifecycle/private-nan/scoped | 2295 (2270–2304) | 4970 | 54 |
| current BenchmarkScopedRootLifecycle/private-nan/runtime | 2722 (2689–2738) | 6627 | 69 |
| construct-only BenchmarkManagerServiceConstruction/empty | 4890 (4683–4998) | 5875 | 88 |
| construct-only BenchmarkManagerServiceConstruction/document | 10175 (10134–10273) | 17339 | 189 |

WithInstance 对照使用同一新实例构造器与回调，65536 字节代表配置传递负载；不包含真实 HTTP 启动。Manager 构造基准只创建 Handler/初始文档，不监听、不调用 Prepare。配置原文在调用前已由调用方拥有，WithInstance 不提供通用配置快照。

这些数字仅说明本地 fixture 的机制成本，不能外推 Manager 用户可感知启动时间；100ms 窗口的时间波动要结合范围解释。内核共享控制的既有路径分配变化见 BASE/current 行，不隐藏额外成本。
