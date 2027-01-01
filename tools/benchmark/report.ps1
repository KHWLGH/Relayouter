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

function Read-Phase($Samples, $LogicalCPUs, $IncludeCycle) {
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
        Commit    = (Get-Median $tail.PrivateBytes) / 1MB
        Processes = Get-Median $tail.Processes
        TotalCPU  = $last.CPU100ns / [TimeSpan]::TicksPerSecond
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
    if ($includeCycle -or $Publish) {
        # Integrate each trial before taking medians. Time starts over in
        # each phase and the gaps between phases have no samples.
        $phase.Elapsed = $elapsed
        $phase.WSArea = $phase.CommitArea = 0.0
        $phase.PeakWS = $phase.PeakCommit = 0
        for ($i = 0; $i -lt $count; $i++) {
            $point = $Samples[$i]
            $time = $point.GetProperty('Seconds').GetDouble()
            $ws = $point.GetProperty('PrivateWS').GetInt64()
            $commit = $point.GetProperty('PrivateBytes').GetInt64()
            if (($Publish -and [Math]::Abs($time - $i) -gt 0.9) -or ($i -and $time -le $previousTime) -or
                $ws -le 0 -or $commit -le 0 -or $point.GetProperty('Processes').GetInt32() -lt 1) {
                throw "Invalid desktop sample at second $i"
            }
            if ($i) {
                $phase.WSArea += ($time - $previousTime) * ($ws + $previousWS) / 2
                $phase.CommitArea += ($time - $previousTime) * ($commit + $previousCommit) / 2
            }
            $phase.PeakWS = [Math]::Max([long]$phase.PeakWS, $ws)
            $phase.PeakCommit = [Math]::Max([long]$phase.PeakCommit, $commit)
            $previousTime, $previousWS, $previousCommit = $time, $ws, $commit
        }
    }
    return $phase
}

function Read-Trial($Trial, $LogicalCPUs) {
    $window = [Text.Json.JsonElement]::new()
    $includeCycle = $Trial.TryGetProperty('Window', [ref]$window)
    $run = [ordered]@{
        App     = $Trial.GetProperty('App').GetString()
        Round   = $Trial.GetProperty('Round').GetInt32()
        ReadyMS = $Trial.GetProperty('ReadyMS').GetDouble()
        Tray    = Read-Phase $Trial.GetProperty('Samples') $LogicalCPUs $includeCycle
        Gateway = $Trial.GetProperty('Gateway').GetRawText() | ConvertFrom-Json -NoEnumerate
    }
    if ($includeCycle) {
        foreach ($phase in 'Open', 'Hidden', 'Restored') {
            $run[$phase] = Read-Phase $window.GetProperty($phase) $LogicalCPUs $includeCycle
        }
        $run.OpenMS = $window.GetProperty('OpenMS').GetDouble()
        $run.RestoreMS = $window.GetProperty('RestoreMS').GetDouble()
        if ($run.OpenMS -le 0 -or $run.RestoreMS -le 0) { throw 'Invalid window timings' }
        $points = $run.Tray, $run.Open, $run.Hidden, $run.Restored
        $duration = ($points.Elapsed | Measure-Object -Sum).Sum
        $run.AverageWS = ($points.WSArea | Measure-Object -Sum).Sum / $duration / 1MB
        $run.AverageCommit = ($points.CommitArea | Measure-Object -Sum).Sum / $duration / 1MB
        $run.PeakWS = ($points.PeakWS | Measure-Object -Maximum).Maximum / 1MB
        $run.PeakCommit = ($points.PeakCommit | Measure-Object -Maximum).Maximum / 1MB
        foreach ($key in 'First','Reopen') {
            $observation = [Text.Json.JsonElement]::new()
            $run[$key] = @{}
            if ($window.TryGetProperty($key, [ref]$observation)) {
                $v = $observation.GetRawText() | ConvertFrom-Json -AsHashtable
                if ($v.VisibleMS -le 0 -or ($v.Contains('ContentMS') -and
                    ($v.ContentMS -lt $v.VisibleMS -or $v.ValidFrames -lt 2 -or $v.Width -lt 1 -or $v.Height -lt 1))) {
                    throw "Invalid $key observation"
                }
                $run[$key] = $v
            }
        }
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
    if ($Data.Relayouter.PSObject.Properties['Modified'] -and $Data.Relayouter.Modified) {
        throw 'Publish requires a desktop build from a clean revision'
    }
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
    $report.HasCharts = $report.engines.relayouter.Contains('page_and_chart')
    if ($report.HasCharts -ne $report.engines.magpie.Contains('page_and_chart') -or ($Publish -and !$report.HasCharts)) {
        throw 'The matched history comparison needs both clients'
    }
    if ($report.HasCharts) {
        foreach ($query in $report.validated_pages) {
            if ($query.model_bucket -notin 'day','week','hour' -or $query.model_points -lt 1 -or
                $query.model_series_sha256 -cnotmatch '^[0-9a-f]{64}$') {
                throw 'Missing verified model chart'
            }
        }
        foreach ($pair in @(@(0, 1), @(3, 5))) {
            $a, $b = $report.validated_pages[$pair[0]], $report.validated_pages[$pair[1]]
            if ($a.model_bucket -cne $b.model_bucket -or $a.model_points -ne $b.model_points -or
                $a.model_series_sha256 -cne $b.model_series_sha256) {
                throw 'Changing page offsets changed the model chart'
            }
        }
    }
    foreach ($key in 'relayouter', 'magpie') {
        $engine = $report.engines[$key]
        $suites = @($engine)
        if ($report.HasCharts) {
            $suites += $engine.page_and_chart
            Assert-HistorySamples $engine.page_and_chart.restart_to_first_page $config.rounds
            Assert-HistorySamples $engine.page_and_chart.fresh_sequence $config.rounds
            Assert-HistorySamples $engine.page_and_chart.warm_sequence ($config.rounds * $config.repeat)
            $matched = $engine.page_and_chart
            for ($i = 0; $i -lt $config.rounds; $i++) {
                $elapsed = $matched.fresh_to_first_page.raw[$i]
                foreach ($scenario in $scenarios[1..5]) {
                    $elapsed += $matched.pages[$scenario].first_visit.raw[$i]
                }
                if ($elapsed -ne $matched.fresh_sequence.raw[$i]) { throw 'Inconsistent first sequence' }
            }
            for ($i = 0; $i -lt $config.rounds * $config.repeat; $i++) {
                $elapsed = 0L
                foreach ($scenario in $scenarios) { $elapsed += $matched.pages[$scenario].warm.raw[$i] }
                if ($elapsed -ne $matched.warm_sequence.raw[$i]) { throw 'Inconsistent warm sequence' }
            }
        }
        foreach ($suite in $suites) {
            Assert-HistorySamples $suite.fresh_to_first_page $config.rounds
            foreach ($scenario in $scenarios) {
                $page = $suite.pages[$scenario]
                Assert-HistorySamples $page.first_visit $config.rounds
                Assert-HistorySamples $page.warm ($config.rounds * $config.repeat)
            }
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

function Get-HistoryReport([bool]$English) {
    $config = $historyReport.options
    $count = Format-Number $config.rows 'N0'
    $r = $historyReport.engines.relayouter.page_and_chart
    $m = $historyReport.engines.magpie.page_and_chart
    if ($English) {
        '## Request list and model chart'
        ''
        "Both clients return the same pages and model trends for $count synthetic requests. We verify row order and the calls and tokens for each model in each time bucket. Timings cover Go APIs, including index setup for a fresh directory. A restart reuses the directory in a new process. Process launch and rendering are excluded."
        ''
        '| Median (ms) | Relayouter | Magpie |'
        $labels = 'Fresh directory to first page', 'Restart to first page', 'Fresh directory through all six queries', 'Repeat all six queries'
    } else {
        '## 请求列表和按模型趋势图'
        ''
        "两边使用相同的 $count 条模拟请求，核对每页的行序和每个时间桶、每个模型的请求数与 Token。计时覆盖 Go 接口，新目录包含建索引，重启则用新进程复用原目录。进程启动和界面绘制不计时。"
        ''
        '| 耗时中位数（毫秒） | Relayouter | Magpie |'
        $labels = '新目录到首页', '重启到首页', '新目录完成全部六步', '重复全部六步'
    }
    '|---|---:|---:|'
    $i = 0
    foreach ($key in 'fresh_to_first_page','restart_to_first_page','fresh_sequence','warm_sequence') {
        "| $($labels[$i]) | $(Format-Milliseconds $r[$key].p50) | $(Format-Milliseconds $m[$key].p50) |"
        $i++
    }
    ''
    if ($English) {
        "The six queries use four distinct chart selections. The repeat test measures cache reuse for this sequence. Magpie also prepares rankings. Each client ran $($config.rounds) rounds with $($config.repeat) measured repeats per round."
    } else {
        "六步共用四组图表筛选条件。重复测试反映这组操作的缓存复用效果，Magpie 还生成排行。每款程序运行 $($config.rounds) 轮，每轮预热后重复 $($config.repeat) 次。"
    }
}

function Get-UIReport([bool]$English) {
    $count = Format-Number $ui.rows 'N0'
    $page = $ui.deep_page
    $dimensions = "$($ui.width) × $($ui.height)"
    if ($English) {
        $actions = 'Open Requests from Overview', 'Go to the second page', "Jump to page $page", 'Show failed requests'
        '## Relayouter offscreen regression test'
        ''
        "The Relayouter test used $count indexed synthetic requests and a $dimensions offscreen canvas. MyGo rendered the list in software. The test repeated each action in the table $($ui.iterations) times."
        ''
        '| Action | Median | Range |'
    } else {
        $actions = '从概览切换到「请求」', '翻到第 2 页', "跳到第 $page 页", '只看失败的请求'
        '## Relayouter 离屏绘制回归测试'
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
    if ($historyReport -and $historyReport.runtime['vcs.modified'] -eq 'true') {
        if ($English) { 'Local benchmark with uncommitted changes. These results are outside the release archive.' }
        else { '本地测试包含未提交的修改，结果未归入正式发行版。' }
        ''
    }
    $apiRevision = if ($historyReport) { $historyReport.runtime['vcs.revision'] }
    if (($historyReport -or $ui) -and ($data['ExternalDesktop'] -or
        ($apiRevision -and $data.Relayouter.Commit -and $apiRevision -cne $data.Relayouter.Commit))) {
        if ($English) {
            'The desktop and gateway measurements use a separately supplied executable. The UI and history tests use their own builds from the source checkout. These builds may differ.'
        } else {
            '桌面与网关测试使用单独提供的程序。界面操作和历史接口测试从工作区源码独立构建，代码版本可能不同。'
        }
        ''
    }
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
            "| $($labels[$app]) | $($row.Tray.Memory) MiB | $($row.Open.Memory) MiB | $($row.Hidden.Memory) MiB | $($row.Restored.Memory) MiB |"
        }
        ''
        if ($English) {
            'Private commit measures memory committed to each process, including pages outside its working set. The two memory metrics overlap. Values below are in MiB.'
            ''
            '| Configuration | Initial commit | Open commit | Hidden commit | Reopened commit | Hidden processes |'
        } else {
            '私有提交量包括当前不在工作集中的已提交私有内存。两项内存指标有重叠，不能相加。下表内存单位为 MiB。'
            ''
            '| 配置 | 初始提交量 | 打开提交量 | 隐藏提交量 | 重开提交量 | 隐藏进程数 |'
        }
        '|---|---:|---:|---:|---:|---:|'
        foreach ($app in $apps) {
            $row = $desktop[$app]
            "| $($labels[$app]) | $($row.Tray.Commit) | $($row.Open.Commit) | $($row.Hidden.Commit) | $($row.Restored.Commit) | $($row.Hidden.Processes) |"
        }
        ''
        if ($English) {
            'The cycle means weight samples by time within each phase, excluding gaps. Peaks use one-second samples. CPU time covers the full job from startup through the last reopen sample, including exited processes.'
            ''
            '| Configuration | Mean private WS (MiB) | Mean commit (MiB) | Peak private WS (MiB) | Peak commit (MiB) | CPU (s) |'
        } else {
            '整轮均值按各阶段内部的采样间隔加权，排除阶段间空档。峰值取每秒采样的最大值。CPU 时间从进程启动累计到重开末次采样，包含已经退出的子进程。'
            ''
            '| 配置 | 平均私有工作集（MiB） | 平均提交量（MiB） | 私有工作集峰值（MiB） | 提交量峰值（MiB） | CPU 秒 |'
        }
        '|---|---:|---:|---:|---:|---:|'
        foreach ($app in $apps) {
            $row = $desktop[$app]
            "| $($labels[$app]) | $($row.AverageWS) | $($row.AverageCommit) | $($row.PeakWS) | $($row.PeakCommit) | $($row.TotalCPU) |"
        }
        ''
        if ($English) {
            if ($data.Mode -eq 'Quick') { 'Quick reopens after five seconds. Use Standard to measure recovery after cleanup.'; '' }
            '## Window response time'
            ''
            'All times start at the same tray click event. Visible uses the window flag. Responsive requires a reply to WM_NULL. Content estimates when two consecutive samples match the main features of the final frame. It cannot confirm that data is ready. A dash means at least one observation was unavailable.'
            ''
            '| Configuration | Visible (ms) | Responsive (ms) | Content (ms) | Reopen visible (ms) | Reopen responsive (ms) | Reopen content (ms) |'
        } else {
            if ($data.Mode -eq 'Quick') { 'Quick 仅隐藏 5 秒。回收资源后的恢复耗时需用 Standard 测量。'; '' }
            '## 窗口响应时间'
            ''
            '从同一托盘点击事件开始计时。可见以窗口标志为准，响应要求窗口回复 WM_NULL。画面时间估算连续两次采样符合阶段末画面主要特征的起点，无法确认数据已全部加载。任一轮缺测时显示横线。'
            ''
            '| 配置 | 首开可见（ms） | 首开响应（ms） | 首开画面（ms） | 重开可见（ms） | 重开响应（ms） | 重开画面（ms） |'
        }
        '|---|---:|---:|---:|---:|---:|---:|'
        foreach ($app in $apps) {
            $row = $desktop[$app]
            "| $($labels[$app]) | $($row.FirstVisibleMS) | $($row.OpenMS) | $($row.FirstContentMS) | $($row.ReopenVisibleMS) | $($row.RestoreMS) | $($row.ReopenContentMS) |"
        }
        if ($historyReport -and $historyReport.HasCharts) {
            ''
            Get-HistoryReport $English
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
    if ($data.Relayouter.PSObject.Properties['Modified'] -and $data.Relayouter.Modified) { $revision += ' + local changes' }
    if ($English) {
        '## Test setup'
        ''
        "Each desktop run used a fresh portable directory with the same $rows synthetic requests. Sampling began when the gateway was ready and covered the entire process tree once per second."
        if ($data.Rounds -gt 1) { "Launch order rotated between runs. Desktop results are medians across $($data.Rounds) runs per configuration." }
        else { 'One desktop run per configuration. Treat timing differences as preliminary.' }
        if ($data['IsolatedAllUsersProfile']) { 'ALLUSERSPROFILE and ProgramData both point to the trial directory. Driver behavior can differ from older runs that omitted ALLUSERSPROFILE.' }
        if ($data['ObserveContent']) { 'The test windows stayed on top during content sampling. Screen readback can affect rendering time.' }
    } else {
        '## 测试环境'
        ''
        "每次启动使用独立的便携目录和相同的 $rows 条模拟请求。网关就绪后，每秒采集一次整个进程树的资源占用。"
        if ($data.Rounds -gt 1) { "每种配置测试 $($data.Rounds) 轮，轮换启动顺序。桌面测试结果取各轮中位数。" }
        else { '每种配置仅测试一轮，桌面耗时差异仅供初步参考。' }
        if ($data['IsolatedAllUsersProfile']) { 'ALLUSERSPROFILE 和 ProgramData 均指向本轮隔离目录。旧基准未设置前者，显卡驱动行为可能不同。' }
        if ($data['ObserveContent']) { '画面采样期间测试窗置顶，屏幕回读可能影响绘制耗时。' }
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
        if ($historyReport.HasCharts) {
            ''
            '## 列表和模型图表 / Request pages with model charts'
            ''
            '同一轮逐步计时，首步包含建库。六步总计使用同一轮的耗时之和，重复列为预热后的中位数和第 95 百分位。'
            ''
            'The first step includes setup. Sequence samples sum all six operations within each pass. A restart uses a fresh process and the existing directory.'
            ''
            '| Query | Page | Relayouter first p50 (ms) | Magpie first p50 (ms) | Relayouter repeat p50 / p95 (ms) | Magpie repeat p50 / p95 (ms) |'
            '|---|---:|---:|---:|---:|---:|'
            $r = $relay.page_and_chart
            $m = $upstream.page_and_chart
            Get-QueryRows $r $m $labels $size
            "| All six | — | $(Format-Milliseconds $r.fresh_sequence.p50) | $(Format-Milliseconds $m.fresh_sequence.p50) | $(Format-Milliseconds $r.warm_sequence.p50) / $(Format-Milliseconds $r.warm_sequence.p95) | $(Format-Milliseconds $m.warm_sequence.p50) / $(Format-Milliseconds $m.warm_sequence.p95) |"
            "| Restart | 1 | $(Format-Milliseconds $r.restart_to_first_page.p50) | $(Format-Milliseconds $m.restart_to_first_page.p50) | — | — |"
        }
        ''
        '## 请求历史分页 / Request history API'
        ''
        "$(Format-Number $config.rows 'N0') 条模拟记录，每页 $size 条。首次加载包含初始化和建索引的时间。Magpie 同时生成图表数据和排行，Relayouter 另行加载图表。这里只计 Go 接口耗时。"
        ''
        "$(Format-Number $config.rows 'N0') synthetic requests, $size per page. The first page includes initialization and indexing. Magpie also prepares series and rankings. Relayouter loads charts separately. These timings cover the Go APIs only."
        ''
        '| Query | Page | Relayouter first p50 (ms) | Magpie first p50 (ms) | Relayouter repeat p50 / p95 (ms) | Magpie repeat p50 / p95 (ms) |'
        '|---|---:|---:|---:|---:|---:|'
        Get-QueryRows $relay $upstream $labels $size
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

function Get-QueryRows($Relay, $Upstream, $Labels, $Size) {
    $i = 0
    foreach ($query in $historyReport.validated_pages) {
        $number = 1 + $query.offset / $Size
        $first = foreach ($engine in $Relay, $Upstream) {
            $samples = if ($query.name -eq 'first') { $engine.fresh_to_first_page } else { $engine.pages[$query.name].first_visit }
            Format-Milliseconds $samples.p50
        }
        $warm = foreach ($engine in $Relay, $Upstream) {
            $samples = $engine.pages[$query.name].warm
            "$(Format-Milliseconds $samples.p50) / $(Format-Milliseconds $samples.p95)"
        }
        "| $($Labels[$i]) | $number | $($first[0]) | $($first[1]) | $($warm[0]) | $($warm[1]) |"
        $i++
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
    $phases += 'Open', 'Hidden', 'Restored'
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
            Commit = Format-Number (Get-Median $runs.$phase.Commit)
            Processes = Get-Median $runs.$phase.Processes
            CPU    = Format-Number (Get-Median $runs.$phase.CPU) 'N2'
        }
        if ($phase -eq 'Restored') { continue }
        $series = if ($phase -eq 'Tray') { 'MemoryMiB' } else { $phase + 'MiB' }
        $chart[$series][$names[$app]] = $mib
    }
    if ($data.HasWindow) {
        $row.OpenMS = Format-Number (Get-Median $runs.OpenMS)
        $row.RestoreMS = Format-Number (Get-Median $runs.RestoreMS)
        foreach ($key in 'AverageWS','AverageCommit','PeakWS','PeakCommit') {
            $row[$key] = Format-Number (Get-Median $runs.$key)
        }
        $row.TotalCPU = Format-Number (Get-Median $runs.Restored.TotalCPU) 'N2'
        foreach ($key in 'First','Reopen') {
            foreach ($metric in 'VisibleMS','ContentMS') {
                $values = @(foreach ($run in $runs) {
                    if ($run.$key.Contains($metric)) { $run.$key[$metric] }
                })
                $row[$key + $metric] = if ($values.Count -eq $runs.Count) { Format-Number (Get-Median $values) } else { '—' }
            }
        }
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
