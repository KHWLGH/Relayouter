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

function Read-Trial($Trial, $LogicalCPUs) {
    $samples = $Trial.GetProperty('Samples')
    $count = $samples.GetArrayLength()
    if ($count -lt 5) { throw 'Each trial needs at least five idle samples' }
    $first = $samples[0].GetRawText() | ConvertFrom-Json
    $tail = for ($i = $count - 5; $i -lt $count; $i++) {
        $samples[$i].GetRawText() | ConvertFrom-Json
    }
    $last = $tail[-1]
    $elapsed = $last.Seconds - $first.Seconds
    $cpuTime = ($last.CPU100ns - $first.CPU100ns) / [TimeSpan]::TicksPerSecond
    if ($elapsed -le 0 -or $cpuTime -lt 0 -or ($tail | Where-Object PrivateWS -le 0)) {
        throw 'Invalid idle sample timestamps, CPU counters or private working sets'
    }
    [pscustomobject]@{
        App          = $Trial.GetProperty('App').GetString()
        Round        = $Trial.GetProperty('Round').GetInt32()
        ReadyMS      = $Trial.GetProperty('ReadyMS').GetDouble()
        Samples      = $count
        Seconds      = $last.Seconds
        PrivateWS    = Get-Median $tail.PrivateWS
        PrivateBytes = Get-Median $tail.PrivateBytes
        WorkingSet   = Get-Median $tail.WorkingSet
        Processes    = Get-Median $tail.Processes
        CPU          = 100 * $cpuTime / $elapsed / $LogicalCPUs
        Gateway      = $Trial.GetProperty('Gateway').GetRawText() | ConvertFrom-Json -NoEnumerate
    }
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
        return $result
    } finally {
        $document.Dispose()
    }
}

function Assert-Publishable($Data) {
    if ($Data.Mode -ne 'Standard' -or $Data.Rounds -lt 3 -or $Data.Seconds -lt 75) {
        throw 'Publishing requires Standard mode with at least three rounds of 75 seconds per app'
    }
    foreach ($run in $Data.Runs) {
        if ($run.Samples -ne $Data.Seconds + 1 -or $run.Seconds -lt $Data.Seconds - 0.1 -or $run.ReadyMS -le 0) {
            throw "Incomplete resource sampling for $($run.App) round $($run.Round)"
        }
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

function Get-HistoryReport([bool]$English) {
    $config = $historyReport.options
    $count = Format-Number $config.rows 'N0'
    $size = $historyReport.page_size
    $relay = $historyReport.engines.relayouter
    $upstream = $historyReport.engines.magpie
    $coldRelay = Format-Milliseconds $relay.fresh_to_first_page.p50
    $coldMagpie = Format-Milliseconds $upstream.fresh_to_first_page.p50
    $firstRead = Format-Milliseconds $relay.pages.first.first_visit.p50
    if ($English) {
        $labels = @('First page', 'Unfiltered', 'Provider', 'Provider and model', 'Failed attempt', 'Provider and model')
        '## Request history'
        ''
        "$count synthetic requests · $size per page · $($config.rounds) rounds · $($historyReport.runtime.go)"
        ''
        "Starting with an empty cache, Relayouter took **$coldRelay ms** to open SQLite, build the index and read the first page. The page read itself took $firstRead ms. Magpie took **$coldMagpie ms** to initialize on demand and return the same page."
        ''
        'Each round starts with the first page, then visits the remaining pages in table order. Only the first visit to page one includes initialization. Times are in milliseconds.'
        ''
        '| Query | Page | Relayouter first p50 | Magpie first p50 | Relayouter repeat p50 / p95 | Magpie repeat p50 / p95 |'
    } else {
        $labels = @('首页', '全部请求', '供应商', '供应商与模型', '含失败尝试', '供应商与模型')
        '## 请求历史'
        ''
        "$count 条合成网关记录 · 每页 $size 条 · $($config.rounds) 轮 · $($historyReport.runtime.go)"
        ''
        "从空缓存开始，Relayouter 打开 SQLite、建立索引并返回首页共耗时 **$coldRelay ms**，其中读取首页耗时 $firstRead ms。Magpie 按需初始化并返回首页耗时 **$coldMagpie ms**。"
        ''
        '每轮先读取首页，再按表中顺序翻页和筛选。仅首页的首次访问计入初始化时间。表内耗时单位为毫秒。'
        ''
        '| 查询条件 | 页码 | Relayouter 首次 p50 | Magpie 首次 p50 | Relayouter 重复 p50 / p95 | Magpie 重复 p50 / p95 |'
    }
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
    ''
    if ($English) {
        "Each round uses fresh processes and identical UTC ledgers. The test checks row order, field values, matching counts, and token totals. After the first visit, each round includes $($config.warmup) warmup and $($config.repeat) measured passes. Repeat percentiles pool all rounds."
        ''
        'The benchmark calls both Go APIs from the same checkout. Magpie also prepares display names, series, and rankings. Relayouter loads charts separately. The timings exclude the UI, HTTP, model inference, and local conversation search.'
    } else {
        "每轮使用独立进程和相同的 UTC 账本，逐次校验排序、记录字段、匹配数量和 Token 合计。首遍访问后额外预热 $($config.warmup) 遍，每轮再重复 $($config.repeat) 遍。重复访问的分位数按各轮合并后的样本计算。"
        ''
        '测试程序使用相同版本的 Magpie 依赖，直接调用双方的 Go 分页接口。Magpie 同时生成显示名称、时间序列和排行，Relayouter 的图表由界面另行加载。计时范围不含界面绘制、HTTP、模型推理和本机会话正文搜索。'
    }
}

function Get-Report([bool]$English) {
    $labels = if ($English) { $names } else { $chineseNames }
    $machine = "Windows NT $($data.Windows) ($architecture) · $($data.CPU.Trim())"
    $revision = if ($data.Relayouter.Commit -match '^[a-f0-9]{40}$') { ", $($data.Relayouter.Commit.Substring(0, 7))" }
    $builds = "Relayouter $($data.AppVersion) (EXE $relaySize MiB, $($data.Relayouter.GoVersion)$revision) · Magpie $($data.Kernel) (EXE $magpieSize MiB, $($data.Magpie.GoVersion))"
    if ($English) {
        '# Relayouter and Magpie benchmarks'
        ''
        '[简体中文](BENCHMARKS.md)'
        ''
        "$machine · $($data.LogicalCPUs) logical CPUs · $started"
        ''
        $builds
        ''
        '## Tray-only idle memory and gateway startup'
        ''
        "**$($data.Mode)** · $($data.Rounds) × $($data.Seconds) s per configuration · $rows synthetic ledger entries"
        ''
        '![Median idle private working set in MiB](benchmark-memory.png)'
        ''
        '| Configuration | Private WS (MiB) | Private bytes (MiB) | Total WS (MiB) | Processes | Mean CPU | Ready (ms) |'
    } else {
        '# Relayouter 与 Magpie 基准测试'
        ''
        '[English](BENCHMARKS.en.md)'
        ''
        "$machine · $($data.LogicalCPUs) 个逻辑处理器 · $started"
        ''
        $builds
        ''
        '## 托盘空闲内存与网关启动'
        ''
        "**$($data.Mode)** · 每组 $($data.Rounds) 轮，每轮 $($data.Seconds) 秒 · $rows 条合成账本记录"
        ''
        '![空闲私有工作集中位数，单位 MiB](benchmark-memory.png)'
        ''
        '| 配置 | 私有工作集 (MiB) | 私有字节 (MiB) | 总工作集 (MiB) | 进程数 | 平均 CPU | 就绪 (ms) |'
    }
    '|---|---:|---:|---:|---:|---:|---:|'
    foreach ($app in $apps) {
        $row = $idle[$app]
        "| $($labels[$app]) | **$($row.PrivateWS)** | $($row.PrivateBytes) | $($row.WorkingSet) | $($row.Processes) | $($row.CPU)% | $($row.ReadyMS) |"
    }
    ''
    if ($English) {
        '- The test rotates run order each round. Each app starts in the tray from a fresh portable directory with the same ledger. Automatic updates and account discovery are off. Proxies point to loopback.'
        '- The test samples each Windows Job process tree, including WebView2 and indexers, once a second. Memory and process counts use the median of the last five samples, then the median across rounds. Total WS counts shared pages in each process. Use private WS to compare resident memory.'
        '- CPU covers the entire sampling window after gateway readiness, including any initial indexing. It is the increase in process tree CPU time divided by elapsed time and logical CPU count. Gateway startup spans process creation to the first valid `GET /` response with matching PID and version (polling every ~10 ms). Both figures are medians across rounds.'
        ''
        'The main window stays closed throughout the test. Memory use changes after the first window opens. Magpie light mode releases hidden WebView2 windows after 30–60 seconds, after Quick sampling ends. Each desktop build uses its own Go toolchain and build flags.'
    } else {
        '- 每轮轮换三组的启动顺序。每次使用全新便携目录和相同账本，仅驻留托盘，关闭自动更新和账号发现，代理指向回环地址。'
        '- 网关就绪后，每秒采集 Windows Job 进程树（含 WebView2 和索引进程）。内存与进程数先取每次末 5 个样本的中位数，再取各轮中位数。总工作集会重复计算共享页，比较常驻内存请看私有工作集。'
        '- 平均 CPU 覆盖网关就绪后的整个采样期，包含首次索引等后台工作。用进程树累计 CPU 时间增量除以采样时长和逻辑处理器数。就绪耗时从创建进程算起，直到 `GET /` 首次返回 PID 和版本均匹配的有效响应（约每 10 ms 轮询一次）。两项均取各轮中位数。'
        ''
        '采样期间主窗口始终隐藏。首次打开主窗口后，内存占用会随界面内容和图形驱动变化。Magpie 轻量模式在窗口隐藏 30–60 秒后释放 WebView2，Quick 短测会早于释放时间结束。两款程序使用各自的 Go 版本和构建参数。'
    }
    if ($historyReport) {
        ''
        Get-HistoryReport $English
    }
    if (!$gateway.Count) { return }
    ''
    if ($English) {
        '## HTTP gateway'
        ''
        "Each load sends $requests requests per round after warmup. The local mock provider replies immediately. Rates are medians across rounds. Latency and time to the first HTTP response byte use pooled requests for each configuration and load. These figures include loopback and mock service overhead and exclude model inference."
        ''
        '| Response | Concurrency | Configuration | req/s | Latency p50 / p95 (ms) | First byte p50 / p95 (ms) |'
    } else {
        '## HTTP 网关'
        ''
        "每轮每种负载预热后发出 $requests 个请求，本机模拟供应商立即回复。吞吐量取各轮中位数，延迟和 HTTP 响应首字节时间按配置与负载合并各轮请求后取分位数。耗时包括本机回环和模拟服务开销，未调用真实模型。"
        ''
        '| 响应 | 并发 | 配置 | 请求/秒 | 延迟 p50 / p95 (ms) | 首字节 p50 / p95 (ms) |'
    }
    '|---|---:|---|---:|---:|---:|'
    foreach ($row in $gateway) {
        $type = if ($row.Stream) { 'SSE' } else { 'JSON' }
        "| $type | $($row.Concurrency) | $($labels[$row.App]) | $($row.Rate) | $($row.Latency) | $($row.FirstByte) |"
    }
}

function Get-RelativeLink($Directory, $Path) {
    $relative = [IO.Path]::GetRelativePath($Directory, $Path)
    if ([IO.Path]::IsPathRooted($relative)) { return $null }
    [Uri]::EscapeDataString($relative.Replace('\', '/')).Replace('%2F', '/')
}

function Add-Reports($Files, $Directory, $ResultsPath) {
    $link = Get-RelativeLink $Directory $ResultsPath
    $zhData = "[桌面与网关数据]($link)"
    $enData = "[Desktop and gateway data]($link)"
    if ($historyReport) {
        $historyLink = Get-RelativeLink $Directory (Join-Path (Split-Path -Parent $ResultsPath) 'history.json')
        $zhData += " · [请求历史数据]($historyLink)"
        $enData += " · [Request history data]($historyLink)"
    }
    $tool = if ($Directory -eq (Join-Path $root 'docs')) { Get-RelativeLink $Directory $PSScriptRoot }
    $zhTool = if ($tool) { "[测试工具源码]($tool/)" } else { '`tools/benchmark/`' }
    $enTool = if ($tool) { "[Benchmark source]($tool/)" } else { '`tools/benchmark/`' }
    $upstream = "https://github.com/yetone/magpie/releases/tag/$($data.Kernel)"
    $zh = "$chinese`n`n<!-- github-only -->`n$zhData · $zhTool · [上游发行版]($upstream)`n<!-- /github-only -->`n"
    $en = "$english`n`n<!-- github-only -->`n$enData · $enTool · [Upstream release]($upstream)`n<!-- /github-only -->`n"
    $Files["$Directory/BENCHMARKS.md"] = $utf8.GetBytes($zh)
    $Files["$Directory/BENCHMARKS.en.md"] = $utf8.GetBytes($en)
    $Files["$Directory/benchmark-memory.png"] = $png
}

function Get-Summary([bool]$English) {
    $relay = $idle.relayouter
    $magpie = $idle.magpie
    $light = $idle.light
    $records = Format-Number $historyReport.options.rows 'N0'
    $deep = $historyReport.validated_pages | Where-Object name -eq deep
    $page = 1 + $deep.offset / $historyReport.page_size
    $ours = Format-Milliseconds $historyReport.engines.relayouter.pages.deep.first_visit.p50
    $theirs = Format-Milliseconds $historyReport.engines.magpie.pages.deep.first_visit.p50
    $initial = Format-Number ($historyReport.engines.relayouter.fresh_to_first_page.p50 / 1e9) 'N2'
    if ($English) {
        "**Tray memory and startup.** When started directly in the tray on Windows $architecture, Relayouter used **$($relay.PrivateWS) MiB** of private working set and its gateway was ready in **$($relay.ReadyMS) ms**. Magpie $($data.Kernel) used $($magpie.PrivateWS) MiB and took $($magpie.ReadyMS) ms in default mode, or $($light.PrivateWS) MiB and $($light.ReadyMS) ms in light mode."
        ''
        "**Request history.** Relayouter took $initial s to index $records synthetic requests and return the first page. The median time for the first query for page $page was **$ours ms** in Relayouter and **$theirs ms** in Magpie, measured at the pagination API."
    } else {
        "**托盘内存与启动速度**　Windows $architecture 下直接启动到托盘，Relayouter 的私有工作集为 **$($relay.PrivateWS) MiB**，网关就绪耗时 **$($relay.ReadyMS) ms**。同内核 Magpie $($data.Kernel) 默认模式为 $($magpie.PrivateWS) MiB、$($magpie.ReadyMS) ms，轻量模式为 $($light.PrivateWS) MiB、$($light.ReadyMS) ms。"
        ''
        "**请求历史查询**　以 $records 条合成记录为例，Relayouter 首次建立索引并返回首页耗时 $initial 秒。随后首次读取第 $page 页，分页接口的耗时中位数为 Relayouter **$ours ms**、Magpie **$theirs ms**。"
    }
}

function Get-Readme($Path, $Summary) {
    # Decoding the bytes directly preserves an existing UTF-8 BOM.
    $text = $utf8.GetString([IO.File]::ReadAllBytes($Path))
    $start = '<!-- benchmark:start -->'
    $end = '<!-- benchmark:end -->'
    $left = $text.IndexOf($start)
    $right = $text.IndexOf($end)
    if ($left -lt 0 -or $right -le $left -or $text.LastIndexOf($start) -ne $left -or $text.LastIndexOf($end) -ne $right) {
        throw "Expected one ordered pair of benchmark markers in $Path"
    }
    $newline = if ($text.Contains("`r`n")) { "`r`n" } else { "`n" }
    $text.Substring(0, $left + $start.Length) + $newline * 2 + ($Summary -join $newline) + $newline * 2 + $text.Substring($right)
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
$architecture = if ($data.Arch -eq 'amd64') { 'x64' } else { $data.Arch.ToUpperInvariant() }
$requests = $data.Runs[0].Gateway[0].LatencyUS.Count

$idle = @{}
$memory = [ordered]@{}
if ($data.Runs.Count -ne $apps.Count * $data.Rounds) { throw 'Unexpected trial count' }
foreach ($app in $apps) {
    $runs = @($data.Runs | Where-Object App -eq $app | Sort-Object Round)
    if ($runs.Count -ne $data.Rounds -or ($runs.Round -join ',') -ne (1..$data.Rounds -join ',')) {
        throw "Expected one $app trial in each round"
    }
    $mib = (Get-Median $runs.PrivateWS) / 1MB
    $memory[$names[$app]] = $mib
    $idle[$app] = @{
        PrivateWS    = Format-Number $mib
        PrivateBytes = Format-Number ((Get-Median $runs.PrivateBytes) / 1MB)
        WorkingSet   = Format-Number ((Get-Median $runs.WorkingSet) / 1MB)
        Processes    = Format-Number (Get-Median $runs.Processes) '0.#'
        CPU          = Format-Number (Get-Median $runs.CPU) 'N3'
        ReadyMS      = Format-Number (Get-Median $runs.ReadyMS)
    }
}
$gateway = @(Get-GatewayRows $data.Runs | Sort-Object Stream, Concurrency, Order)
$started = ([DateTimeOffset]$data.Started).UtcDateTime.ToString("yyyy-MM-dd HH:mm:ss 'UTC'", $culture)
$relaySize = Format-Number ($data.Relayouter.Bytes / 1MB)
$magpieSize = Format-Number ($data.Magpie.Bytes / 1MB)
$rows = Format-Number $data.Rows 'N0'
$png = & "$PSScriptRoot/render/memory.ps1" $memory
$chinese = (Get-Report $false) -join "`n"
$english = (Get-Report $true) -join "`n"

$files = [ordered]@{}
$archive = [IO.Path]::GetFullPath("$root/benchmarks/$($data.AppVersion)/results.json")
if ($source.FullName -ne $archive) {
    Add-Reports $files $source.DirectoryName $source.FullName
} elseif (!$Publish) {
    $preview = Join-Path $root "dist/benchmark/$($source.Directory.Name)-preview"
    Add-Reports $files $preview $source.FullName
}
if ($Publish) {
    if ($source.FullName -ne $archive) {
        $files[$archive] = $raw
        $files[(Join-Path (Split-Path -Parent $archive) 'history.json')] = $historyBytes
    }
    Add-Reports $files (Join-Path $root 'docs') $archive
    $files["$root/README.md"] = $utf8.GetBytes((Get-Readme "$root/README.md" (Get-Summary $false)))
    $files["$root/README.en.md"] = $utf8.GetBytes((Get-Readme "$root/README.en.md" (Get-Summary $true)))
}
Write-Reports $files
