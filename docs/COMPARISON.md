[← 使用手册](README.md) · [English](COMPARISON.en.md) · [性能测试](BENCHMARKS.md)

# Relayouter 与 Magpie

Relayouter 采用 Magpie 的网关内核。两款客户端都支持从托盘切换模型、在请求失败时自动转交和查看用量。

## 启动与常驻内存

在 Windows x64 同内核测试中，Relayouter 直接启动到托盘后，私有工作集和平均 CPU 占用均低于 Magpie 默认模式和轻量模式，网关也更早就绪。实际转发性能随并发数和响应类型而变化。[托盘与网关实测](BENCHMARKS.md#托盘空闲内存与网关启动)

Magpie 的 Windows 界面使用 WebView2，轻量模式会在窗口隐藏一段时间后释放 WebView2。Relayouter 使用 MyGo 原生界面，网关可在主窗口渲染前开始转发请求，网页插件按需加载 WebView2。

首次打开主窗口时，Relayouter 初始化 MyGo 默认的硬件加速渲染器。最小化或退回托盘 20 秒后，程序释放渲染资源，保留当前页面和筛选条件。此时界面状态、字体缓存和图形驱动仍会占用内存，实际用量通常高于直接启动到托盘时的测量值。

## 请求历史

在 10 万条网关记录的测试中，Relayouter 查询较早的请求、按供应商或模型筛选、重复访问同一页的耗时均更短。首次导入时，Magpie 按需加载，能更早返回首页。[首次导入、翻页与筛选耗时](BENCHMARKS.md#请求历史)

Relayouter 在独立进程中读取网关账本和已授权的本机会话，汇总用量并建立本地 SQLite 索引。翻页时从距离目标页较近的一端开始查找。筛选条件相同的页面共用汇总结果。

这项测试计量分页接口耗时。Magpie 的接口同时生成时间序列和排行，Relayouter 单独加载图表。窗口绘制和会话正文搜索另计。

两款客户端都能查看首字耗时和输出速度。Relayouter 可将两项阈值与模型、供应商和会话条件组合，按同一组条件查看趋势、跳到指定页或导出 CSV。[定位慢请求](ACTIVITY.md#定位慢请求)

## 产品遥测

Magpie 提供产品统计开关。Relayouter 发行版在构建时移除产品统计上报、安装标识、合作推广请求及内置 OpenTelemetry 导出器。构建流程检查最终可执行文件，打包测试还会验证启动、转发和退出期间的上报行为。

用量账本与索引保存在本机。模型调用、更新检查和第三方插件按各自的配置访问网络。[联网与隐私](REFERENCE.md#联网与隐私)

<!-- github-only -->
[发行版构建](../internal/enginebuild/main.go) · [打包测试](../internal/backend/packaged_test.go) · [查询实现](../internal/stats/index.go) · [复现实测](../tools/benchmark/)
<!-- /github-only -->
