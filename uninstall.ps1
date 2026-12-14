# 卸载 mihomo-web-panel（Windows）。只删计划任务、桌面快捷方式和构建产物，
# 不删 %APPDATA%\mihomo 里的 config.yaml / app-proxy.list / guard.conf。

$Src = Split-Path -Parent $MyInvocation.MyCommand.Path
$TaskPrefix = "mihomo-web-panel"

Write-Host "==> 删除计划任务"
foreach ($name in @("$TaskPrefix-panel", "$TaskPrefix-guard", "$TaskPrefix-webui", "$TaskPrefix-update")) {
    & schtasks /Delete /F /TN $name 2>$null | Out-Null
}

Write-Host "==> 删除桌面快捷方式"
$desktop = [Environment]::GetFolderPath("Desktop")
foreach ($name in @("mihomo 控制台.url", "mihomo 官方WebUI.url", "mihomo 兜底WebUI.url")) {
    Remove-Item -Force -ErrorAction SilentlyContinue (Join-Path $desktop $name)
}

Write-Host "==> 删除依赖与下载的静态包（web\dist 是仓库自带产物，保留）"
foreach ($p in @("web\node_modules", "webui\dist")) {
    Remove-Item -Recurse -Force -ErrorAction SilentlyContinue (Join-Path $Src $p)
}

Write-Host "完成。配置与进程清单仍在 $env:APPDATA\mihomo"
