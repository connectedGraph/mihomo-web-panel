# 卸载 mihomo-web-panel（Windows）。
#
#   powershell -ExecutionPolicy Bypass -File .\uninstall.ps1
#   powershell -ExecutionPolicy Bypass -File .\uninstall.ps1 -Purge
#
# 默认只删除计划任务；-Purge 同时删除二进制。panel.yaml 不会被删除。
param(
    [switch]$Purge,
    [string]$Prefix = (Join-Path $env:LOCALAPPDATA "mihomo-web-panel"),
    [string]$Config = ""
)
$ErrorActionPreference = "Continue"
$Bin = Join-Path $Prefix "bin\mihomo-panel.exe"
if (Test-Path $Bin) {
    $args = @("service", "uninstall")
    if ($Config) { $args += @("--config", $Config) }
    & $Bin @args
} else {
    & schtasks /Delete /F /TN "mihomo-web-panel" | Out-Null
    & schtasks /Delete /F /TN "mihomo-web-panel-update" | Out-Null
}
if ($Purge -and (Test-Path $Bin)) {
    Remove-Item -Force $Bin
    Write-Host "已删除 $Bin"
}
Write-Host "卸载完成。配置文件与 mihomo 内核未改动。"
