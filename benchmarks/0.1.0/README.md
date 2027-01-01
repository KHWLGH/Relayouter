# Relayouter 0.1.0 · Windows x64

[性能实测](../../docs/PERFORMANCE.md) · [Benchmarks](../../docs/PERFORMANCE.en.md)

## 复测 · Run the tests

在干净的 Windows x64 检出目录中使用 PowerShell 7.4 或更高版本，准备好 Go、GitHub CLI 和 WebView2。测试窗会置顶，请保持桌面解锁、无遮挡。下列四项共用第一次构建的桌面程序，历史接口和离屏绘制测试由同一份源码单独编译。每项分别轮换三种配置的启动顺序，测三轮，结果写入 `dist/benchmark/`。

Use PowerShell 7.4 or later on a clean Windows x64 checkout with Go, GitHub CLI, and WebView2. Keep the desktop unlocked and test windows unobstructed. All four tests use one desktop executable. The UI and history tests build separately from the same checkout. Each test rotates three configurations across three rounds and writes to `dist/benchmark/`.

```powershell
./build.ps1 -Task Build -Arch amd64
$exe = (Resolve-Path ./dist/Relayouter.exe).Path
./tools/benchmark/run.ps1 -Executable $exe -ObserveContent -Mode Startup -Rows 10000
./tools/benchmark/run.ps1 -Executable $exe -ObserveContent -Mode Startup -Rows 100000
./tools/benchmark/run.ps1 -Executable $exe -ObserveContent -Mode EarlyTray -Rows 10000
./tools/benchmark/run.ps1 -Executable $exe -ObserveContent -Mode Standard -Rows 10000
```

[桌面方法](../../tools/benchmark/README.md) · [Desktop methodology](../../tools/benchmark/README.en.md) · [历史接口](../../tools/benchmark/history/README.md) · [History APIs](../../tools/benchmark/history/README.en.md)
