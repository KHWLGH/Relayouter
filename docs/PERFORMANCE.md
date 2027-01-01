[← 使用手册](README.md) · [English](PERFORMANCE.en.md)

# Relayouter 与 Magpie 性能实测

在同一台 Windows 电脑上比较 Relayouter 0.1.0 和 Magpie v0.1.8124 的默认、轻量两种模式。每次启动使用独立目录和相同的模拟请求，保留 GPU 渲染，轮换启动顺序。

- **打开用量页**　从启动到首次匹配当天用量数字，再记录数字回到最终位置的时间。建库进度行可能让数字下移。
- **从托盘开窗**　从点击到画面主要特征出现，另记窗口首次响应系统消息的时间。
- **内存**　跟踪整个进程树，分别测量托盘驻留、开窗、隐藏和恢复。
- **查历史**　核对分页结果和按模型生成的趋势图，区分首次导入、重启和重复筛选。

<!-- github-only -->
[测试条件与复测命令](../benchmarks/0.1.0/README.md) · [桌面测试](../tools/benchmark/README.md) · [历史接口](../tools/benchmark/history/README.md)
<!-- /github-only -->
