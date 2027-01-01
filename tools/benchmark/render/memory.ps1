using namespace System.Drawing

param(
    [System.Collections.IDictionary]$MemoryMiB,
    [System.Collections.IDictionary]$OpenMiB,
    [System.Collections.IDictionary]$HiddenMiB
)

# FontFamily reports missing faces, while Font silently substitutes a Latin font.
$headingFamily = 'Segoe UI'
foreach ($name in 'Microsoft YaHei UI', 'Microsoft YaHei', 'DengXian', 'Noto Sans CJK SC', 'SimHei', 'SimSun') {
    try { $family = [FontFamily]::new($name) }
    catch [ArgumentException] { continue }
    $headingFamily = $family.Name
    $family.Dispose()
    break
}

function Get-Caption($Chinese, $English) {
    if ($headingFamily -eq 'Segoe UI') { return $English }
    "$Chinese  /  $English"
}

$heading = Get-Caption '内存占用' 'Memory use'
$states = @(
    @{ Caption = Get-Caption '只在托盘运行' 'Running in the tray'; Data = $MemoryMiB }
    if ($null -ne $OpenMiB) {
        @{ Caption = Get-Caption '打开主窗口' 'Main window open'; Data = $OpenMiB }
    }
    if ($null -ne $HiddenMiB) {
        @{ Caption = Get-Caption '关闭窗口后回到托盘' 'Back in the tray'; Data = $HiddenMiB }
    }
)

# Match by name so every group follows the original tray order.
$apps = @($MemoryMiB.psbase.Keys)
$maximum = 0.0
foreach ($state in $states) {
    if ($state.Data.psbase.Count -ne $apps.Count) { throw "Expected the same apps for $($state.Caption)" }
    foreach ($app in $apps) {
        $sample = $state.Data[$app]
        if ($null -eq $sample -or -not [double]::IsFinite($sample) -or $sample -lt 0) {
            throw "Missing or invalid MiB value for $app ($($state.Caption))"
        }
        $maximum = [Math]::Max($maximum, [double]$sample)
    }
}

$culture = [Globalization.CultureInfo]::InvariantCulture
$colors = '#2166B5', '#48596E', '#138278'
$margin = 32
$titleHeight = 68
$captionHeight = 78
$rowHeight = 68
$plotHeight = $rowHeight * $apps.Count
$groupHeight = $captionHeight + $plotHeight
$height = $titleHeight + $groupHeight * $states.Count + 70

$bitmap = [Bitmap]::new(1360, $height)
$graphics = [Graphics]::FromImage($bitmap)
$stream = [IO.MemoryStream]::new()
$title = [Font]::new($headingFamily, 38, [FontStyle]::Bold, [GraphicsUnit]::Pixel)
$caption = [Font]::new($headingFamily, 30, [FontStyle]::Bold, [GraphicsUnit]::Pixel)
$label = [Font]::new('Segoe UI', 32, [FontStyle]::Regular, [GraphicsUnit]::Pixel)
$value = [Font]::new('Segoe UI', 32, [FontStyle]::Bold, [GraphicsUnit]::Pixel)
$axis = [Font]::new('Segoe UI', 26, [FontStyle]::Regular, [GraphicsUnit]::Pixel)
$format = [StringFormat]::new()
$format.LineAlignment = [StringAlignment]::Center
$ink = [SolidBrush]::new([ColorTranslator]::FromHtml('#18283E'))
$muted = [SolidBrush]::new([ColorTranslator]::FromHtml('#526580'))
$bar = [SolidBrush]::new([Color]::Black)
$grid = [Pen]::new([ColorTranslator]::FromHtml('#DBE3ED'), 2)
try {
    $graphics.Clear([Color]::White)
    $graphics.TextRenderingHint = [Text.TextRenderingHint]::AntiAliasGridFit
    $graphics.DrawString($heading, $title, $ink, $margin, 46, $format)

    # Reserve a right-aligned value column, including thousands separators and the unit.
    $labelWidth = 0.0
    foreach ($app in $apps) {
        $labelWidth = [Math]::Max($labelWidth, $graphics.MeasureString($app, $label).Width)
    }
    $left = $margin + $labelWidth + 32
    $right = $bitmap.Width - $margin
    $unitX = $right - $graphics.MeasureString('MiB', $axis).Width
    $valueWidth = $graphics.MeasureString($maximum.ToString('N1', $culture), $value).Width
    $width = $unitX - $valueWidth - 32 - $left

    # All groups share the same zero and scale. Reduce tick density for wide numbers.
    $limit = [Math]::Max(0.5, $maximum)
    $tickWidth = $graphics.MeasureString($limit.ToString('#,0.##', $culture), $axis).Width + 30
    $target = [Math]::Clamp([Math]::Floor($width / $tickWidth), 2, 5)
    $unit = [Math]::Pow(10, [Math]::Floor([Math]::Log10($limit / $target)))
    foreach ($factor in 1, 2, 2.5, 5, 10) {
        $step = $unit * $factor
        if ($target * $step -ge $limit) { break }
    }
    $ticks = [Math]::Ceiling($limit / $step)
    $scale = $width / ($ticks * $step)
    $top = $titleHeight + $captionHeight
    $format.Alignment = [StringAlignment]::Center
    for ($i = 0; $i -le $ticks; $i++) {
        $x = $left + $width * $i / $ticks
        $tick = ($i * $step).ToString('#,0.##', $culture)
        $graphics.DrawString($tick, $axis, $muted, $x, ($height - 38), $format)
        for ($group = 0; $group -lt $states.Count; $group++) {
            $y = $top + $group * $groupHeight
            $graphics.DrawLine($grid, $x, $y, $x, ($y + $plotHeight))
        }
    }

    $format.Alignment = [StringAlignment]::Near
    foreach ($state in $states) {
        $captionY = $top - $captionHeight / 2
        $graphics.DrawString($state.Caption, $caption, $muted, $margin, $captionY, $format)
        $ruleX = $margin + $graphics.MeasureString($state.Caption, $caption).Width + 20
        $graphics.DrawLine($grid, $ruleX, $captionY, $right, $captionY)
        for ($row = 0; $row -lt $apps.Count; $row++) {
            $app = $apps[$row]
            $mib = [double]$state.Data[$app]
            $y = $top + ($row + 0.5) * $rowHeight
            $bar.Color = [ColorTranslator]::FromHtml($colors[$row % $colors.Count])
            $graphics.FillRectangle($bar, $left, ($y - 18), [Math]::Ceiling($mib * $scale), 36)
            $graphics.DrawString($app, $label, $ink, $margin, $y, $format)
            $graphics.DrawString('MiB', $axis, $muted, $unitX, ($y + 2), $format)
            $format.Alignment = [StringAlignment]::Far
            $graphics.DrawString($mib.ToString('N1', $culture), $value, $ink, $unitX, $y, $format)
            $format.Alignment = [StringAlignment]::Near
        }
        $top += $groupHeight
    }
    $bitmap.Save($stream, [Imaging.ImageFormat]::Png)
    return ,$stream.ToArray()
} finally {
    foreach ($resource in $grid, $bar, $muted, $ink, $format, $axis, $value, $label, $caption, $title, $stream, $graphics, $bitmap) {
        $resource.Dispose()
    }
}
