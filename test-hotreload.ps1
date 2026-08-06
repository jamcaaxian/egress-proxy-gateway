# S8 热重载不断连验证
# 经代理下载大文件，下载中途保存规则触发热重载，验证连接不断
$ErrorActionPreference = "Stop"
$base = "http://127.0.0.1:18080"
$null = Invoke-RestMethod -Method Post "$base/api/admin/login" -ContentType "application/json" -Body '{"username":"admin","password":"admin123"}' -SessionVariable sess -TimeoutSec 10

# 读取当前规则
$rule = Invoke-RestMethod "$base/api/admin/rules" -WebSession $sess -TimeoutSec 10
Write-Output "CURRENT-RULES: len=$($rule.content.Length)"

# 后台开始经代理下载（大文件，速度慢）
$proc = Start-Process -FilePath "curl.exe" -ArgumentList '-x','http://127.0.0.1:7890','-s','--max-time','60','-o','data\download-test.bin','https://speed.cloudflare.com/__down?bytes=50000000' -PassThru -WindowStyle Hidden
Start-Sleep -Seconds 5
Write-Output "DOWNLOADING: pid=$($proc.Id) size-so-far=$((Get-Item 'data\download-test.bin' -ErrorAction SilentlyContinue).Length)"

# 下载中途保存规则（触发热重载）
$body = @{content = "# S8 热重载测试规则`nDOMAIN-SUFFIX,test.example,DIRECT"} | ConvertTo-Json
$null = Invoke-RestMethod -Method Put "$base/api/admin/rules" -ContentType "application/json" -Body $body -WebSession $sess -TimeoutSec 10
Write-Output "RULES-SAVED (hot reload triggered)"

# 等待下载完成
$proc.WaitForExit(60000) | Out-Null
$finalSize = (Get-Item 'data\download-test.bin' -ErrorAction SilentlyContinue).Length
Write-Output "DOWNLOAD-DONE: exit=$($proc.ExitCode) finalSize=$finalSize"
if ($finalSize -gt 1000000 -and $proc.ExitCode -eq 0) {
    Write-Output "S8-PASS: 热重载未中断长连接"
} else {
    Write-Output "S8-FAIL: 连接可能被中断"
}

# 还原规则
$orig = @{content = $rule.content} | ConvertTo-Json
$null = Invoke-RestMethod -Method Put "$base/api/admin/rules" -ContentType "application/json" -Body $orig -WebSession $sess -TimeoutSec 10
Remove-Item 'data\download-test.bin' -ErrorAction SilentlyContinue
Write-Output "RULES-RESTORED"
