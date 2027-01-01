#requires -Version 7.4
[CmdletBinding()]
param([Parameter(Mandatory)][string]$InputFile)
Set-StrictMode -Version 3.0
$ErrorActionPreference = 'Stop'

$source = Get-Item -LiteralPath $InputFile
$data = Get-Content -LiteralPath $source.FullName -Encoding utf8 -Raw | ConvertFrom-Json -AsHashtable
$direct = $data.Mode -ceq 'Startup'
$apps = 'relayouter','magpie','light'
if ((!$direct -and $data.Mode -cne 'EarlyTray') -or !$data.ObserveContent -or
    $data.Rounds -lt 1 -or $data.Runs.Count -ne 3 * $data.Rounds) {
    throw 'Expected a complete Startup or EarlyTray comparison'
}
if ($direct -and $data.Contains('TodayRows') -and ($data.TodayRows -lt 1 -or $data.TodayRows -gt $data.Rows)) {
    throw 'Invalid local-day count. Rerun Startup within a single local day.'
}

function Format-Timing($Values) {
    $sorted = @($Values | Sort-Object)
    if ($sorted.Count -eq 0 -or $sorted[0] -le 0) { return '—' }
    $middle = [int][Math]::Floor($sorted.Count / 2)
    $median = ($sorted[$middle] + $sorted[$sorted.Count - 1 - $middle]) / 2
    $median.ToString('F1',[Globalization.CultureInfo]::InvariantCulture)
}

$rows = foreach ($app in $apps) {
    $trials = @($data.Runs | Where-Object App -eq $app | Sort-Object Round)
    if (($trials.Round -join ',') -ne (1..$data.Rounds -join ',')) { throw "Missing $app trial" }
    foreach ($trial in $trials) {
        $s = $trial.Startup
        $o = $s.Open
        if ($o.VisibleMS -le 0 -or $s.ResponsiveMS -lt $o.VisibleMS -or $trial.ReadyMS -le 0 -or
            (!$direct -and $s.TrayEventMS -lt $trial.ReadyMS)) { throw "Invalid $app timing" }
        $requests = $s['Requests']
        [pscustomobject]@{
            App = $app
            Round = $trial.Round
            Gateway = $trial.ReadyMS
            Event = [double]$s['TrayEventMS']
            Visible = $o.VisibleMS
            Response = $s.ResponsiveMS
            FirstSample = [double]$o['FirstSampleMS']
            Detail = [double]$o['FirstDetailMS']
            Reference = [double]$o['ContentMS']
            LaunchReference = if (!$direct -and $o['ContentMS']) { $s.TrayEventMS + $o.ContentMS } else { 0 }
            FirstCount = [double]$o['FirstValueMS']
            CountRegion = [double]$o['ValueMS']
            Requests = if ($requests) { [double]$requests['ContentMS'] } else { 0 }
            RequestRegion = if ($requests) { [double]$requests['ValueMS'] } else { 0 }
        }
    }
}

$report = & {
    "# $($data.Mode) · Relayouter $($data.AppVersion) · Magpie $($data.Kernel)"
    ''
    "Windows $($data.Arch) · $($data.Rows) rows · $($data.Rounds) rounds · ms"
    ''
    if ($data['IsolatedAllUsersProfile']) {
        'ALLUSERSPROFILE 和 ProgramData 均指向本轮隔离目录。旧基准未设置前者，显卡驱动行为可能不同。'
        ''
        'ALLUSERSPROFILE and ProgramData both point to the trial directory. Driver behavior can differ from older runs that omitted ALLUSERSPROFILE.'
        ''
    }
    if ($direct) {
        if ($data.Contains('TodayRows')) {
            "模拟日志中有 $($data.TodayRows) 条记录落在测试当天，按本地时间计算。"
            ''
            "$($data.TodayRows) fixture rows fall on the local day of this test."
            ''
        }
        '由新目录直接启动到用量页。计时从创建进程前开始，网关与窗口独立观测。概览读数取 Relayouter 今日请求数或 Magpie 今日未计价数所在区域，模拟请求均未计价。切换耗时从发送「请求」点击事件重新计时。'
        ''
        "Fresh profiles open Usage. Process launch starts both the window and gateway clocks. CountRegion uses today's requests or unpriced requests. All test requests are unpriced. Requests timings start separately at the tab input."
    } else {
        '网关就绪后立即点击托盘。Gateway、Event 和 LaunchReference 从创建进程前计时，其他列从点击计时。LaunchReference 包含等到托盘就绪的时间。两边打开各自的默认页面，内容不同。'
        ''
        'Gateway, Event and LaunchReference include startup time. All other columns measure from the click. Default landing pages differ.'
    }
    ''
    '首个细节表示画面中心连续两次出现足够对比度。画面匹配和局部匹配以各自阶段末的像素特征为参考。首个有效样本前的变化无法观测。任一轮缺测则中位数留空。'
    ''
    'Detail requires contrast in two consecutive frames. Reference and region times estimate when pixels resemble the final view. The first sample bounds precision. Any missing run suppresses the median.'
    ''
    'Visible 和 Response 只检查系统窗口可见标志与消息响应。FirstSample 是首次有效采样。匹配仅比较像素，不核对文字和可交互状态。'
    ''
    'Visible and Response check window flags and message handling. FirstSample is the earliest valid capture. Pixel matches do not verify text or interactivity.'
    ''
    $keys = 'Gateway'
    if (!$direct) { $keys = @($keys) + 'Event' }
    $keys = @($keys) + @('Visible','Response','FirstSample','Detail','Reference')
    if (!$direct) { $keys += 'LaunchReference' }
    if ($direct) {
        $keys += 'FirstCount','CountRegion','Requests','RequestRegion'
        'FirstCount 检查读数在最终位置或下移 42 个逻辑像素时与最终读数区域的首次连续匹配。可覆盖建库时出现的预览。CountRegion 只检查最终位置。'
        ''
        'FirstCount includes previews, checking the same pixels at the final position and 42 logical pixels below it in both clients. CountRegion checks only the final position.'
        ''
        'RequestRegion 在 Relayouter 取首行模型与供应商，在 Magpie 取请求统计。Magpie 的记录在首屏下方。这列只说明各自布局何时出现数据。'
        ''
        'RequestRegion tracks the first row in Relayouter and the request total in Magpie. Magpie rows are below the fold. These endpoints differ.'
        ''
    }
    '| App | Round | ' + ($keys -join ' | ') + ' |'
    '|---|---|' + ('---:|' * $keys.Count)
    foreach ($app in $apps) {
        $group = @($rows | Where-Object App -eq $app)
        foreach ($row in $group) {
            $values = foreach ($key in $keys) { Format-Timing $row.$key }
            "| $app | $($row.Round) | " + ($values -join ' | ') + ' |'
        }
        if ($group.Count -gt 1) {
            $values = foreach ($key in $keys) { Format-Timing $group.$key }
            "| **$app** | Median | " + ($values -join ' | ') + ' |'
        }
    }
    ''
    foreach ($trial in $data.Runs) {
        if ($trial.Startup['Skipped']) {
            "- $($trial.App) #$($trial.Round) · Requests skipped ($($trial.Startup.Skipped))"
        }
    }
    ''
    "[Raw measurements]($($source.Name))"
}
$path = Join-Path $source.DirectoryName 'startup.md'
$report | Set-Content -LiteralPath $path -Encoding utf8NoBOM
Write-Host $path
