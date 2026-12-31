using namespace System.Drawing

param([System.Collections.IDictionary]$MemoryMiB)

# One shared, zero-based axis. Keep room for the value beyond the longest bar.
$maximum = ($MemoryMiB.Values | Measure-Object -Maximum).Maximum
$unit = [Math]::Pow(10, [Math]::Floor([Math]::Log10($maximum / 5)))
foreach ($factor in 1, 2, 2.5, 5, 10) {
    $step = $unit * $factor
    if (5 * $step -ge $maximum) { break }
}
$ticks = [Math]::Ceiling($maximum / $step)
$left = 340
$width = 770
$culture = [Globalization.CultureInfo]::InvariantCulture
$colors = '#1D4ED8', '#526580', '#08786E'

$bitmap = [Bitmap]::new(1360, 420)
$graphics = [Graphics]::FromImage($bitmap)
$stream = [IO.MemoryStream]::new()
$title = [Font]::new('Microsoft YaHei UI', 36, [FontStyle]::Bold, [GraphicsUnit]::Pixel)
$label = [Font]::new('Segoe UI', 34, [FontStyle]::Regular, [GraphicsUnit]::Pixel)
$value = [Font]::new('Segoe UI', 34, [FontStyle]::Bold, [GraphicsUnit]::Pixel)
$axis = [Font]::new('Segoe UI', 27, [FontStyle]::Regular, [GraphicsUnit]::Pixel)
$ink = [SolidBrush]::new([ColorTranslator]::FromHtml('#18283E'))
$muted = [SolidBrush]::new([ColorTranslator]::FromHtml('#526580'))
$bar = [SolidBrush]::new([Color]::Black)
$grid = [Pen]::new([ColorTranslator]::FromHtml('#DBE3ED'), 2)
try {
    $graphics.Clear([Color]::White)
    $graphics.TextRenderingHint = [Text.TextRenderingHint]::AntiAliasGridFit
    $heading = 'Median idle private working set'
    if ($title.Name -eq 'Microsoft YaHei UI') { $heading = "空闲私有工作集中位数  /  $heading" }
    $graphics.DrawString($heading, $title, $ink, 32, 18)

    for ($i = 0; $i -le $ticks; $i++) {
        $x = $left + $width * $i / $ticks
        $graphics.DrawLine($grid, $x, 90, $x, 354)
        $tick = ($i * $step).ToString('0.##', $culture)
        $graphics.DrawString($tick, $axis, $muted, ($x - $graphics.MeasureString($tick, $axis).Width / 2), 362)
    }
    $row = 0
    foreach ($entry in $MemoryMiB.GetEnumerator()) {
        $y = 106 + $row * 90
        $length = $width * $entry.Value / ($ticks * $step)
        $bar.Color = [ColorTranslator]::FromHtml($colors[$row])
        $graphics.DrawString($entry.Key, $label, $ink, 32, ($y + 2))
        $graphics.FillRectangle($bar, $left, $y, $length, 52)
        $text = $entry.Value.ToString('N1', $culture) + ' MiB'
        $x = $left + $length + 14
        $graphics.FillRectangle([Brushes]::White, $x, $y, $graphics.MeasureString($text, $value).Width, 52)
        $graphics.DrawString($text, $value, $ink, $x, ($y + 2))
        $row++
    }
    $bitmap.Save($stream, [Imaging.ImageFormat]::Png)
    return ,$stream.ToArray()
} finally {
    foreach ($resource in $grid, $bar, $muted, $ink, $axis, $value, $label, $title, $stream, $graphics, $bitmap) {
        $resource.Dispose()
    }
}
