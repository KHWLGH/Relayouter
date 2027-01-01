#requires -Version 7.0
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$InputFile,
    [switch]$Publish
)

Set-StrictMode -Version 3.0
$ErrorActionPreference = 'Stop'
$root = [IO.Path]::GetFullPath("$PSScriptRoot/../..")
$culture = [Globalization.CultureInfo]::InvariantCulture
$utf8 = [Text.Encoding]::UTF8
$apps = 'relayouter', 'magpie', 'light'
$names = @{ relayouter = 'Relayouter'; magpie = 'Magpie (default)'; light = 'Magpie (light)' }
$chineseNames = @{ relayouter = 'Relayouter'; magpie = 'Magpie 默认'; light = 'Magpie 轻量' }

function Format-Number([double]$Value, $Format = 'N1') {
    $Value.ToString($Format, $culture)
}

function Get-Median([double[]]$Values) {
    [Array]::Sort($Values)
    $middle = [Math]::Floor($Values.Length / 2)
    ($Values[$middle] + $Values[$Values.Length - 1 - $middle]) / 2
}

function Read-Phase($Samples, $LogicalCPUs) {
    $count = $Samples.GetArrayLength()
    if ($count -lt 5) { throw 'Each phase needs at least five samples' }
    $first = $Samples[0].GetRawText() | ConvertFrom-Json
    $tail = for ($i = $count - 5; $i -lt $count; $i++) {
        $Samples[$i].GetRawText() | ConvertFrom-Json -AsHashtable
    }
    $last = $tail[-1]
    $elapsed = $last.Seconds - $first.Seconds
    $cpuTime = ($last.CPU100ns - $first.CPU100ns) / [TimeSpan]::TicksPerSecond
    if ($elapsed -le 0 -or $cpuTime -lt 0 -or ($tail | Where-Object { $_.PrivateWS -le 0 })) {
        throw 'Invalid timestamps, CPU counters or private working sets'
    }
    $phase = @{
        Duration  = $count - 1
        PrivateWS = (Get-Median $tail.PrivateWS) / 1MB
        CPU       = 100 * $cpuTime / $elapsed / $LogicalCPUs
    }
    # For long tray runs, compare against a baseline after both renderers
    # have had time to release their resources.
    if ($phase.Duration -ge 3600) {
        $baseline = foreach ($i in 71..75) { $Samples[$i].GetProperty('PrivateWS').GetInt64() }
        $phase.Baseline = (Get-Median $baseline) / 1MB
    }
    foreach ($counter in 'GPUDedicatedBytes', 'GPUSharedBytes') {
        $values = @(foreach ($point in $tail) {
            if ($null -ne $point[$counter]) { $point[$counter] }
        })
        if ($values.Count -eq $tail.Count) { $phase[$counter] = (Get-Median $values) / 1MB }
    }
    if ($Publish) {
        # Ensure a truncated run or a stalled sampler cannot pass as a complete phase.
        for ($i = 0; $i -lt $count; $i++) {
            $point = $Samples[$i]
            if ([Math]::Abs($point.GetProperty('Seconds').GetDouble() - $i) -gt 0.9 -or
                $point.GetProperty('PrivateWS').GetInt64() -le 0 -or $point.GetProperty('Processes').GetInt32() -lt 1) {
                throw "Invalid desktop sample at second $i"
            }
        }
    }
    return $phase
}

function Read-Trial($Trial, $LogicalCPUs) {
    $run = [ordered]@{
        App     = $Trial.GetProperty('App').GetString()
        Round   = $Trial.GetProperty('Round').GetInt32()
        ReadyMS = $Trial.GetProperty('ReadyMS').GetDouble()
        Tray    = Read-Phase $Trial.GetProperty('Samples') $LogicalCPUs
        Gateway = $Trial.GetProperty('Gateway').GetRawText() | ConvertFrom-Json -NoEnumerate
    }
    $window = [Text.Json.JsonElement]::new()
    if ($Trial.TryGetProperty('Window', [ref]$window)) {
        foreach ($phase in 'Open', 'Hidden', 'Restored') {
            $run[$phase] = Read-Phase $window.GetProperty($phase) $LogicalCPUs
        }
        $run.OpenMS = $window.GetProperty('OpenMS').GetDouble()
        $run.RestoreMS = $window.GetProperty('RestoreMS').GetDouble()
        if ($run.OpenMS -le 0 -or $run.RestoreMS -le 0) { throw 'Invalid window timings' }
    }
    [pscustomobject]$run
}

function Read-Benchmark([byte[]]$Bytes) {
    # Soak may have hundreds of thousands of samples per trial. Materialize only the endpoints.
    $offset = if ($Bytes.Length -ge 3 -and $utf8.GetString($Bytes, 0, 3) -ceq [string][char]0xFEFF) { 3 } else { 0 }
    $json = [ReadOnlyMemory[byte]]::new($Bytes, $offset, $Bytes.Length - $offset)
    $document = [Text.Json.JsonDocument]::Parse($json)
    try {
        $result = @{}
        foreach ($field in $document.RootElement.EnumerateObject()) {
            if ($field.Name -ne 'Runs') {
                $result[$field.Name] = $field.Value.GetRawText() | ConvertFrom-Json
            }
        }
        if ($result.LogicalCPUs -lt 1 -or $result.Rounds -lt 1) { throw 'Invalid CPU or round count' }
        $result.Runs = @(foreach ($trial in $document.RootElement.GetProperty('Runs').EnumerateArray()) {
            Read-Trial $trial $result.LogicalCPUs
        })
        if ($result.Runs.Count -ne $apps.Count * $result.Rounds) { throw 'Unexpected trial count' }
        $result.HasWindow = $null -ne $result.Runs[0].PSObject.Properties['Open']
        foreach ($run in $result.Runs) {
            if ($run.Tray.Duration -ne $result.Seconds -or $run.ReadyMS -le 0 -or
                $result.HasWindow -ne ($null -ne $run.PSObject.Properties['Open'])) {
                throw "Inconsistent desktop data for $($run.App) round $($run.Round)"
            }
            if ($result.HasWindow) {
                foreach ($phase in 'Open', 'Hidden', 'Restored') {
                    if ($run.$phase.Duration -ne $result.Runs[0].$phase.Duration) {
                        throw "Unequal $phase durations"
                    }
                }
            }
        }
        return $result
    } finally {
        $document.Dispose()
    }
}

function Assert-Publishable($Data) {
    if ($Data.Mode -ne 'Standard' -or $Data.Rounds -lt 3 -or $Data.Seconds -lt 75) {
        throw 'Publishing requires Standard mode with at least three rounds of 75 seconds per app'
    }
    if (!$Data.HasWindow -or $Data.Runs[0].Open.Duration -lt 10 -or $Data.Runs[0].Hidden.Duration -lt 70 -or
        $Data.Runs[0].Restored.Duration -lt 5) {
        throw 'Publishing requires the full window cycle, including 70 seconds back in the tray'
    }
    foreach ($run in $Data.Runs) {
        foreach ($stream in $false, $true) {
            $batches = @($run.Gateway | Where-Object Stream -eq $stream | Sort-Object Concurrency)
            if (($batches.Concurrency -join ',') -ne '1,8,32') {
                throw "Incomplete gateway loads for $($run.App) round $($run.Round)"
            }
            foreach ($batch in $batches) {
                if ($batch.LatencyUS.Count -ne 128 -or $batch.FirstByteUS.Count -ne 128 -or $batch.PerSecond -le 0) {
                    throw "Incomplete gateway requests for $($run.App) round $($run.Round)"
                }
                for ($i = 0; $i -lt $batch.LatencyUS.Count; $i++) {
                    if ($batch.FirstByteUS[$i] -le 0 -or $batch.FirstByteUS[$i] -gt $batch.LatencyUS[$i]) {
                        throw "Invalid gateway timing for $($run.App) round $($run.Round)"
                    }
                }
            }
        }
    }
    if ($Data.AppVersion -notmatch '^v?[0-9](?:[0-9a-z.+-]*[0-9a-z])?\z') {
        throw 'Invalid AppVersion for the benchmark archive'
    }
    $version = & "$root/tools/windows/version.ps1"
    $kernel = go -C $root list -mod=readonly -m -f '{{.Version}}' github.com/yetone/magpie
    if ($LASTEXITCODE -or $Data.AppVersion -cne $version -or $Data.Kernel -cne $kernel) {
        throw 'Report must match the version and Magpie dependency in this checkout'
    }
}

function Format-Latency($Batches, $Field) {
    [double[]]$values = @(foreach ($batch in $Batches) {
        if ($null -ne $batch.$Field) { $batch.$Field }
    })
    if (!$values.Length) { return '—' }
    [Array]::Sort($values)
    $times = foreach ($fraction in 0.50, 0.95) {
        $rank = [Math]::Ceiling($fraction * $values.Length)
        Format-Number ($values[$rank - 1] / 1000) 'N2'
    }
    $times -join ' / '
}

function Get-GatewayRows($Runs) {
    foreach ($app in $apps) {
        $tests = $Runs | Where-Object App -eq $app | ForEach-Object { $_.Gateway }
        foreach ($group in ($tests | Group-Object Stream, Concurrency)) {
            $batches = $group.Group
            [pscustomobject]@{
                App         = $app
                Order       = $apps.IndexOf($app)
                Stream      = $batches[0].Stream
                Concurrency = $batches[0].Concurrency
                Rate        = Format-Number (Get-Median $batches.PerSecond)
                Latency     = Format-Latency $batches 'LatencyUS'
                FirstByte   = Format-Latency $batches 'FirstByteUS'
            }
        }
    }
}

function Read-History([byte[]]$Bytes, $Desktop) {
    $report = $utf8.GetString($Bytes) | ConvertFrom-Json -AsHashtable
    if ($report.schema -ne 1 -or $report.time_unit -cne 'ns' -or $report.magpie_version -cne $Desktop.Kernel -or
        $report.runtime.arch -cne $Desktop.Arch -or $report.runtime.os -ne 'windows' -or $report.period -ne 'all') {
        throw 'Incompatible history benchmark, check the Magpie version, architecture and schema'
    }
    $config = $report.options
    if ($Publish -and ($config.rows -ne 100000 -or $config.rounds -lt 3 -or $config.warmup -lt 1 -or $config.repeat -lt 10 -or
        $report.runtime['vcs.revision'] -cne $Desktop.Relayouter.Commit -or $report.runtime['vcs.modified'] -eq 'true')) {
        throw 'Publish the Standard history run built from the same clean revision as Relayouter'
    }
    $scenarios = 'first', 'deep', 'provider', 'provider_model', 'failed', 'provider_model_deep'
    if (($report.validated_pages.name -join ',') -cne ($scenarios -join ',') -or $report.page_size -lt 1) {
        throw 'Expected all six validated request pages'
    }
    foreach ($key in 'relayouter', 'magpie') {
        $engine = $report.engines[$key]
        Assert-HistorySamples $engine.fresh_to_first_page $config.rounds
        foreach ($scenario in $scenarios) {
            $page = $engine.pages[$scenario]
            Assert-HistorySamples $page.first_visit $config.rounds
            Assert-HistorySamples $page.warm ($config.rounds * $config.repeat)
        }
    }
    return $report
}

function Assert-HistorySamples($Samples, $Count) {
    $ordered = @($Samples.raw | Sort-Object)
    if ($Samples.n -ne $Count -or $ordered.Count -ne $Count -or $ordered[0] -le 0 -or
        $Samples.p50 -ne $ordered[[Math]::Ceiling($Count * .50) - 1] -or
        $Samples.p95 -ne $ordered[[Math]::Ceiling($Count * .95) - 1]) {
        throw 'Missing or inconsistent request history timings'
    }
}

function Format-Milliseconds($Nanoseconds) {
    Format-Number ($Nanoseconds / 1e6) 'N2'
}

function Read-UI([byte[]]$Bytes, $Desktop) {
    $ui = $utf8.GetString($Bytes) | ConvertFrom-Json -AsHashtable
    if ($ui.schema -ne 1 -or $ui.os -cne 'windows' -or $ui.arch -cne $Desktop.Arch -or
        $ui.relayouter_version -cne $Desktop.AppVersion -or $ui.magpie_version -cne $Desktop.Kernel -or
        $ui.rows -ne 100000 -or $ui.failed_rows -ne 10000 -or $ui.warmup -lt 1 -or $ui.iterations -lt 10 -or
        $ui.page_size -lt 1 -or $ui.deep_page -ne (1 + [Math]::Floor(80000 / $ui.page_size)) -or
        $ui.scroll_steps_per_iteration -ne 20 -or $ui.width -lt 1 -or $ui.height -lt 1) {
        throw 'Mismatched request list UI benchmark. Check the builds, fixture and number of passes.'
    }
    foreach ($action in 'open_requests', 'next_page', 'jump_deep', 'filter_failed', 'scroll_step') {
        $times = $ui.samples_ms[$action]
        $count = if ($action -eq 'scroll_step') { $ui.iterations * $ui.scroll_steps_per_iteration } else { $ui.iterations }
        if ($times.Count -ne $count -or @($times | Where-Object { ![double]::IsFinite($_) -or $_ -le 0 }).Count) {
            throw "Invalid UI samples for $action"
        }
    }
    return $ui
}

function Get-UIReport([bool]$English) {
    $count = Format-Number $ui.rows 'N0'
    $page = $ui.deep_page
    $dimensions = "$($ui.width) × $($ui.height)"
    if ($English) {
        $actions = 'Open Requests from Overview', 'Go to the second page', "Jump to page $page", 'Show failed requests'
        '## Request list performance'
        ''
        "The Relayouter test used $count indexed synthetic requests and a $dimensions offscreen canvas. MyGo rendered the list in software. The test repeated each action in the table $($ui.iterations) times."
        ''
        '| Action | Median | Range |'
    } else {
        $actions = '从概览切换到「请求」', '翻到第 2 页', "跳到第 $page 页", '只看失败的请求'
        '## 请求列表性能'
        ''
        "Relayouter 使用 $count 条已建立索引的模拟请求。MyGo 在 $dimensions 画布上以软件方式离屏绘制列表，表中每项操作测试 $($ui.iterations) 次。"
        ''
        '| 操作 | 耗时中位数 | 耗时范围 |'
    }
    '|---|---:|---:|'
    $i = 0
    foreach ($key in 'open_requests', 'next_page', 'jump_deep', 'filter_failed') {
        $times = $ui.samples_ms[$key]
        $median = Format-Number (Get-Median $times)
        $range = $times | Measure-Object -Minimum -Maximum
        "| $($actions[$i]) | $median ms | $(Format-Number $range.Minimum)–$(Format-Number $range.Maximum) ms |"
        $i++
    }
    $scroll = $ui.samples_ms.scroll_step
    $scrollMs = Format-Number (Get-Median $scroll)
    $ordered = @($scroll | Sort-Object)
    $p95 = Format-Number $ordered[[Math]::Ceiling(0.95 * $ordered.Count) - 1]
    ''
    if ($English) {
        "Scrolling the filtered list by one row took **$scrollMs ms** at the median and **$p95 ms** at the 95th percentile ($($scroll.Count) samples)."
        ''
        'Timing runs from the click or scroll event to the completed offscreen frame. The first page reuses data from Overview. Paging and filtering include SQLite queries. The measurement excludes Windows desktop composition and monitor refresh.'
    } else {
        "在筛选后的列表中逐行滚动，共采集 $($scroll.Count) 个样本。单行滚动耗时中位数为 **$scrollMs ms**，第 95 百分位为 **$p95 ms**。"
        ''
        '计时从点击或滚动开始，到目标记录绘制完成为止。首页复用概览数据，翻页和筛选计入 SQLite 查询耗时。Windows 桌面合成和显示器刷新在计时范围之外。'
    }
}

function Get-Report([bool]$English) {
    $labels = if ($English) { $names } else { $chineseNames }
    $first = $data.Runs[0]
    if ($English) {
        '# Windows desktop performance'
        ''
        '[简体中文](BENCHMARKS.md)'
    } else {
        '# Windows 桌面性能'
        ''
        '[English](BENCHMARKS.en.md)'
    }
    ''
    "Relayouter $($data.AppVersion) · Magpie $($data.Kernel) · Windows $architecture · $($data.Mode)"
    ''
    if ($data.HasWindow) {
        $openSeconds = $first.Open.Duration
        $hiddenSeconds = $first.Hidden.Duration
        $restoredSeconds = $first.Restored.Duration
        if ($English) {
            '## Memory usage'
            ''
            'Private working set of the full process tree, including WebView2 and the indexer. Each run uses the median of the last five samples per phase. [Memory chart](benchmark-memory.png)'
            ''
            "| Configuration | Initial tray ($($data.Seconds) s) | Open ($openSeconds s) | Back in tray ($hiddenSeconds s) | Reopened ($restoredSeconds s) |"
        } else {
            '## 内存占用'
            ''
            '统计整个进程树的私有工作集，包括 WebView2 和索引进程。各阶段取最后 5 次采样的中位数。[内存对比图](benchmark-memory.png)'
            ''
            "| 配置 | 初始驻留（$($data.Seconds) 秒） | 打开主窗口（$openSeconds 秒） | 返回托盘（$hiddenSeconds 秒） | 再次打开（$restoredSeconds 秒） |"
        }
        '|---|---:|---:|---:|---:|'
        foreach ($app in $apps) {
            $row = $desktop[$app]
            "| $($labels[$app]) | $($row.Tray.Memory) MiB | $($row.Open.Memory) MiB | $($row.Hidden.Memory) MiB | $($row.RestoredMiB) MiB |"
        }
        ''
        if ($English) {
            if ($data.Mode -eq 'Quick') {
                'The Quick run ends before either application releases rendering resources. Use Standard to measure memory after cleanup.'
            } else {
                'Relayouter initializes its renderer on first open and releases rendering resources after 20 seconds in the tray. Magpie light mode releases WebView2 after 30–60 seconds.'
            }
            ''
            '## Window response time'
            ''
            'Both applications were configured to open the main window on a left click of the tray icon. Timing starts when the test sends the tray event and ends when the window is visible and responds to Windows messages. Charts and request data may still be loading.'
            ''
            '| Configuration | First open | Reopen |'
        } else {
            if ($data.Mode -eq 'Quick') {
                'Quick 采样结束时，两款程序均未到释放渲染资源的时间。回收后的内存占用需使用 Standard 模式测量。'
            } else {
                'Relayouter 首次打开主窗口时初始化渲染器，返回托盘 20 秒后释放渲染资源。Magpie 轻量模式在返回托盘 30 至 60 秒后释放 WebView2。'
            }
            ''
            '## 窗口响应时间'
            ''
            '测试时，两款程序均设为左键点击托盘图标打开主窗口。计时从发送托盘事件开始，到窗口可见且能响应 Windows 消息为止。此时图表和请求数据可能仍在加载。'
            ''
            '| 配置 | 首次打开 | 再次打开 |'
        }
        '|---|---:|---:|'
        foreach ($app in $apps) {
            $row = $desktop[$app]
            "| $($labels[$app]) | $($row.OpenMS) ms | $($row.RestoreMS) ms |"
        }
        if ($ui) {
            ''
            Get-UIReport $English
        }
        ''
        if ($English) {
            '## CPU and graphics memory'
            ''
            '| Configuration | Initial tray CPU | Open CPU | Back in tray CPU | Dedicated GPU memory | Shared GPU memory |'
        } else {
            '## CPU 和显存占用'
            ''
            '| 配置 | 初始托盘 CPU | 主窗口 CPU | 返回托盘 CPU | 专用显存 | 共享显存 |'
        }
        '|---|---:|---:|---:|---:|---:|'
        foreach ($app in $apps) {
            $row = $desktop[$app]
            "| $($labels[$app]) | $($row.Tray.CPU)% | $($row.Open.CPU)% | $($row.Hidden.CPU)% | $($row.Dedicated) | $($row.Shared) |"
        }
        ''
        if ($English) {
            'CPU usage is the mean for each phase, including background indexing. GPU memory was sampled while the main window was open for the first time. Windows may count shared allocations in multiple processes. A dash indicates incomplete samples.'
        } else {
            'CPU 占用取各阶段的平均值，包含后台索引开销。显存取主窗口首次打开阶段的读数。Windows 可能将共享显存重复计入多个进程。横线表示采样不足。'
        }
    } else {
        $longRun = $data.Seconds -ge 3600
        if ($English) {
            '## Running in the tray'
            ''
            "The window stayed hidden for $($data.Seconds) seconds after the gateway was ready."
            ''
            '![Median private working set in the tray](benchmark-memory.png)'
            ''
            if ($longRun) { '| Client | At 75 s | At the end | Mean CPU |' }
            else { '| Client | Private working set | Mean CPU |' }
        } else {
            '## 常驻托盘'
            ''
            "网关就绪后，程序在托盘里运行了 $($data.Seconds) 秒，主窗口始终隐藏。"
            ''
            '![托盘状态下的私有工作集](benchmark-memory.png)'
            ''
            if ($longRun) { '| 客户端 | 第 75 秒 | 长测结束时 | 平均 CPU |' }
            else { '| 客户端 | 私有工作集 | 平均 CPU |' }
        }
        if ($longRun) { '|---|---:|---:|---:|' } else { '|---|---:|---:|' }
        foreach ($app in $apps) {
            $tray = $desktop[$app].Tray
            $baseline = if ($longRun) { " $($tray.Baseline) MiB |" }
            "| $($labels[$app]) |$baseline $($tray.Memory) MiB | $($tray.CPU)% |"
        }
    }
    ''
    $machine = "Windows $($data.Windows) ($architecture) · $($data.CPU.Trim())"
    $revision = if ($data.Relayouter.Commit -match '^[a-f0-9]{40}$') { ", $($data.Relayouter.Commit.Substring(0, 7))" }
    if ($English) {
        '## Test setup'
        ''
        "Each desktop run used a fresh portable directory with the same $rows synthetic requests. Sampling began when the gateway was ready and covered the entire process tree once per second."
        if ($data.Rounds -gt 1) { "Launch order rotated between runs. Desktop results are medians across $($data.Rounds) runs per configuration." }
    } else {
        '## 测试环境'
        ''
        "每次启动使用独立的便携目录和相同的 $rows 条模拟请求。网关就绪后，每秒采集一次整个进程树的资源占用。"
        if ($data.Rounds -gt 1) { "每种配置测试 $($data.Rounds) 轮，轮换启动顺序。桌面测试结果取各轮中位数。" }
    }
    ''
    "$machine · $started"
    ''
    "Relayouter $($data.AppVersion) ($($data.Relayouter.GoVersion)$revision) · Magpie $($data.Kernel) ($($data.Magpie.GoVersion))"
}

function Get-Diagnostics {
    "# 接口测试明细 / API measurements"
    ''
    "Relayouter $($data.AppVersion) · Magpie $($data.Kernel) · $($data.Mode) · $started"
    ''
    '## 网关启动 / Gateway startup'
    ''
    '从创建进程到本机网关第一次返回正确的进程 ID 和版本。 / From process creation to the first local response with the expected PID and version.'
    ''
    '| Client | Median (ms) |'
    '|---|---:|'
    foreach ($app in $apps) {
        "| $($names[$app]) | $($desktop[$app].ReadyMS) |"
    }
    if ($historyReport) {
        $config = $historyReport.options
        $size = $historyReport.page_size
        $relay = $historyReport.engines.relayouter
        $upstream = $historyReport.engines.magpie
        $labels = 'First page', 'All requests', 'Provider', 'Provider and model', 'Failed attempt', 'Provider and model'
        ''
        '## 请求历史分页 / Request history API'
        ''
        "$(Format-Number $config.rows 'N0') 条模拟记录，每页 $size 条。首次加载包含初始化和建索引的时间。Magpie 同时生成图表数据和排行，Relayouter 另行加载图表。这里只计 Go 接口耗时。"
        ''
        "$(Format-Number $config.rows 'N0') synthetic requests, $size per page. The first page includes initialization and indexing. Magpie also prepares series and rankings. Relayouter loads charts separately. These timings cover the Go APIs only."
        ''
        '| Query | Page | Relayouter first p50 (ms) | Magpie first p50 (ms) | Relayouter repeat p50 / p95 (ms) | Magpie repeat p50 / p95 (ms) |'
        '|---|---:|---:|---:|---:|---:|'
        $i = 0
        foreach ($query in $historyReport.validated_pages) {
            $number = 1 + $query.offset / $size
            $first = foreach ($engine in $relay, $upstream) {
                $samples = if ($query.name -eq 'first') { $engine.fresh_to_first_page } else { $engine.pages[$query.name].first_visit }
                Format-Milliseconds $samples.p50
            }
            $warm = foreach ($engine in $relay, $upstream) {
                $samples = $engine.pages[$query.name].warm
                "$(Format-Milliseconds $samples.p50) / $(Format-Milliseconds $samples.p95)"
            }
            "| $($labels[$i]) | $number | $($first[0]) | $($first[1]) | $($warm[0]) | $($warm[1]) |"
            $i++
        }
    }
    ''
    '## 本机转发 / Loopback forwarding'
    ''
    "每种负载预热后发送 $requests 个请求。模拟服务立即回复，耗时包含本机网络开销。吞吐量取各轮中位数，延迟合并各轮请求后计算。"
    ''
    "$requests requests per load per round after warmup. A local mock replies immediately. Throughput uses the median across rounds. Latency percentiles pool requests across rounds and include loopback overhead."
    ''
    '| Response | Concurrency | Client | req/s | Latency p50 / p95 (ms) | First byte p50 / p95 (ms) |'
    '|---|---:|---|---:|---:|---:|'
    foreach ($row in $gateway) {
        $type = if ($row.Stream) { 'SSE' } else { 'JSON' }
        "| $type | $($row.Concurrency) | $($names[$row.App]) | $($row.Rate) | $($row.Latency) | $($row.FirstByte) |"
    }
}

function Get-RelativeLink($Directory, $Path) {
    $relative = [IO.Path]::GetRelativePath($Directory, $Path)
    if ([IO.Path]::IsPathRooted($relative)) { return $null }
    [Uri]::EscapeDataString($relative.Replace('\', '/')).Replace('%2F', '/')
}

function Add-Reports($Files, $Directory, $ResultsPath) {
    $dir = Split-Path -Parent $ResultsPath
    $details = Join-Path $Directory 'diagnostics.md'
    $Files[$details] = $utf8.GetBytes($diagnostics)
    $api = Get-RelativeLink $Directory $details
    $link = Get-RelativeLink $Directory $ResultsPath
    $zhData = "[接口测试明细]($api) · [桌面与网关数据]($link)"
    $enData = "[API measurements]($api) · [Desktop and gateway data]($link)"
    if ($ui) {
        $uiLink = Get-RelativeLink $Directory (Join-Path $dir 'ui.json')
        $zhData += " · [界面操作数据]($uiLink)"
        $enData += " · [UI samples]($uiLink)"
    }
    if ($historyReport) {
        $historyLink = Get-RelativeLink $Directory (Join-Path $dir 'history.json')
        $zhData += " · [分页接口数据]($historyLink)"
        $enData += " · [Pagination samples]($historyLink)"
    }
    $upstream = "https://github.com/yetone/magpie/releases/tag/$($data.Kernel)"
    $zh = "$chinese`n`n$zhData · [上游发行版]($upstream)`n"
    $en = "$english`n`n$enData · [Upstream release]($upstream)`n"
    $Files["$Directory/BENCHMARKS.md"] = $utf8.GetBytes($zh)
    $Files["$Directory/BENCHMARKS.en.md"] = $utf8.GetBytes($en)
    $Files["$Directory/benchmark-memory.png"] = $png
}

function Write-Reports($Files) {
    $staged = @{}
    $replaced = @{}
    try {
        foreach ($path in $Files.Keys) {
            [void][IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($path))
            $staged[$path] = "$path.$([IO.Path]::GetRandomFileName())"
            [IO.File]::WriteAllBytes($staged[$path], $Files[$path])
        }
        foreach ($path in $Files.Keys) {
            if ([IO.File]::Exists($path)) {
                $backup = $staged[$path] + '.bak'
                [IO.File]::Replace($staged[$path], $path, $backup)
                $replaced[$path] = $backup
            } else {
                [IO.File]::Move($staged[$path], $path)
                $replaced[$path] = $null
            }
        }
    } catch {
        # Restore the previous set if a later destination was locked or unavailable.
        foreach ($path in $replaced.Keys) {
            if ($replaced[$path]) { [IO.File]::Move($replaced[$path], $path, $true) }
            else { [IO.File]::Delete($path) }
        }
        throw
    } finally {
        foreach ($temp in $staged.Values) { [IO.File]::Delete($temp) }
    }
    foreach ($backup in $replaced.Values) {
        if ($backup) { [IO.File]::Delete($backup) }
    }
}

$source = Get-Item -LiteralPath $InputFile
$raw = [IO.File]::ReadAllBytes($source.FullName)
$data = Read-Benchmark $raw
if ($Publish) { Assert-Publishable $data }
$historyPath = Join-Path $source.DirectoryName 'history.json'
$historyReport = $null
if ([IO.File]::Exists($historyPath)) {
    $historyBytes = [IO.File]::ReadAllBytes($historyPath)
    $historyReport = Read-History $historyBytes $data
} elseif ($Publish) {
    throw 'Missing history.json beside results.json. Run the Standard benchmark to measure both.'
}
$uiPath = Join-Path $source.DirectoryName 'ui.json'
$ui = $null
if ($data.HasWindow -and [IO.File]::Exists($uiPath)) {
    $uiBytes = [IO.File]::ReadAllBytes($uiPath)
    $ui = Read-UI $uiBytes $data
} elseif ($Publish) {
    throw 'Missing ui.json beside results.json. Run the Standard benchmark to collect UI samples.'
}

$architecture = if ($data.Arch -eq 'amd64') { 'x64' } else { $data.Arch.ToUpperInvariant() }
$requests = $data.Runs[0].Gateway[0].LatencyUS.Count
$desktop = @{}
$chart = @{ MemoryMiB = [ordered]@{} }
$phases = @('Tray')
if ($data.HasWindow) {
    $chart.OpenMiB = [ordered]@{}
    $chart.HiddenMiB = [ordered]@{}
    $phases += 'Open', 'Hidden'
}

function Format-GPU($Runs, $Counter) {
    $values = @(foreach ($run in $Runs) {
        if ($null -ne $run.Open[$Counter]) { $run.Open[$Counter] }
    })
    if ($values.Count -ne $Runs.Count) { return '—' }
    "$(Format-Number (Get-Median $values)) MiB"
}

foreach ($app in $apps) {
    $runs = @($data.Runs | Where-Object App -eq $app | Sort-Object Round)
    if ($runs.Count -ne $data.Rounds -or ($runs.Round -join ',') -ne (1..$data.Rounds -join ',')) {
        throw "Expected one $app trial in each round"
    }
    $row = @{ ReadyMS = Format-Number (Get-Median $runs.ReadyMS) }
    foreach ($phase in $phases) {
        $mib = Get-Median $runs.$phase.PrivateWS
        $row[$phase] = @{
            Memory = Format-Number $mib
            CPU    = Format-Number (Get-Median $runs.$phase.CPU) 'N2'
        }
        $series = if ($phase -eq 'Tray') { 'MemoryMiB' } else { $phase + 'MiB' }
        $chart[$series][$names[$app]] = $mib
    }
    if ($data.HasWindow) {
        $row.OpenMS = Format-Number (Get-Median $runs.OpenMS)
        $row.RestoreMS = Format-Number (Get-Median $runs.RestoreMS)
        $row.RestoredMiB = Format-Number (Get-Median $runs.Restored.PrivateWS)
        $row.Dedicated = Format-GPU $runs GPUDedicatedBytes
        $row.Shared = Format-GPU $runs GPUSharedBytes
    } elseif ($data.Seconds -ge 3600) {
        $row.Tray.Baseline = Format-Number (Get-Median $runs.Tray.Baseline)
    }
    $desktop[$app] = $row
}
$gateway = @(Get-GatewayRows $data.Runs | Sort-Object Stream, Concurrency, Order)
$started = ([DateTimeOffset]$data.Started).UtcDateTime.ToString("yyyy-MM-dd HH:mm:ss 'UTC'", $culture)
$rows = Format-Number $data.Rows 'N0'
$png = & "$PSScriptRoot/render/memory.ps1" @chart
$chinese = (Get-Report $false) -join "`n"
$english = (Get-Report $true) -join "`n"
$diagnostics = ((Get-Diagnostics) -join "`n") + "`n"

$files = [ordered]@{}
$archive = [IO.Path]::GetFullPath("$root/benchmarks/$($data.AppVersion)/results.json")
if ($source.FullName -ne $archive) {
    Add-Reports $files $source.DirectoryName $source.FullName
} else {
    $preview = Join-Path $root "dist/benchmark/$($source.Directory.Name)-preview"
    Add-Reports $files $preview $source.FullName
}
if ($Publish) {
    $dir = Split-Path -Parent $archive
    if ($source.FullName -ne $archive) {
        $files[$archive] = $raw
        $files[(Join-Path $dir 'history.json')] = $historyBytes
        $files[(Join-Path $dir 'ui.json')] = $uiBytes
    }
    $files[(Join-Path $dir 'diagnostics.md')] = $utf8.GetBytes($diagnostics)
}
Write-Reports $files
