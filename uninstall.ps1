param([switch]$DryRun)

$ErrorActionPreference = "Stop"
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$exe  = Join-Path $here "docvault.exe"

Write-Host ""
Write-Host "  文档存档 - 卸载"
Write-Host "  -------------------------"
Write-Host ""

if (-not (Test-Path $exe)) {
    Write-Host "  找不到 docvault.exe，请把它和这个脚本放在同一个文件夹。" -ForegroundColor Red
    Read-Host "  按回车退出"
    exit 1
}

$cliArgs = @("uninstall")
if ($DryRun) { $cliArgs += "--dry-run" }
& $exe @cliArgs

Write-Host ""
Write-Host "  说明：这一步只移除助手里的配置，你的文档一个都不会动。"

if (-not $DryRun) {
    $ans = Read-Host "  是否同时删除版本历史？（只删 .docvault 目录，文档保留）(y/N)"
    if ($ans -match '^(y|Y|是|yes|Yes)$') {
        $default = Join-Path $env:USERPROFILE "Documents\我的文档"
        $ws = Read-Host "  历史在哪个文件夹？（直接回车用默认：$default）"
        if ([string]::IsNullOrWhiteSpace($ws)) { $ws = $default }
        $hist = Join-Path $ws ".docvault"
        if (Test-Path $hist) {
            Remove-Item -Recurse -Force $hist
            Write-Host "  已删除版本历史：$hist" -ForegroundColor Yellow
            Write-Host "  （如果这些历史已经推到 Gitee，远端仍然保留一份）"
        } else {
            Write-Host "  没找到 $hist，跳过"
        }
    } else {
        Write-Host "  保留版本历史。"
    }
}

Write-Host ""
if (-not $DryRun) { Read-Host "  按回车退出" }
