# 故障转移验证脚本
# 1) 添加一个指向可用服务器的重复节点（保证 >= 2 个在线节点）
# 2) 等待健康检查
# 3) 禁用员工当前节点 → 验证会话自动迁移
$ErrorActionPreference = "Stop"
$base = "http://127.0.0.1:18080"

$null = Invoke-RestMethod -Method Post "$base/api/admin/login" -ContentType "application/json" -Body '{"username":"admin","password":"admin123"}' -SessionVariable sess -TimeoutSec 10

# 当前分配的节点
$cur = Invoke-RestMethod "$base/api/current" -TimeoutSec 10
if (-not $cur.node) {
    Write-Output "NO-SESSION"
    exit 1
}
Write-Output "CURRENT: id=$($cur.node.id) name=$($cur.node.name)"

# 添加重复节点（同服务器，保证在线）
$body = '{"name":"测试-重复节点","server":"aws-link2.liangxin1.xyz","port":28346,"protocol":"vless","weight":1.0,"params":{"uuid":"fb00d65a-aa70-4985-b2bc-6b48009d376c","flow":"xtls-rprx-vision","network":"tcp","servername":"www.lamer.com.hk","skip-cert-verify":true,"tls":true,"client-fingerprint":"safari"}}'
$r = Invoke-RestMethod -Method Post "$base/api/admin/nodes" -ContentType "application/json" -Body $body -WebSession $sess -TimeoutSec 10
Write-Output "ADDED dup node id=$($r.id)"

Start-Sleep -Seconds 20
$nodes = Invoke-RestMethod "$base/api/admin/nodes" -WebSession $sess -TimeoutSec 10
$online = @($nodes | Where-Object { $_.status -eq 'online' })
Write-Output "ONLINE count=$($online.Count)"
$online | ForEach-Object { Write-Output "  id=$($_.id) $($_.name)" }

# 禁用员工当前节点
$target = $cur.node.id
$disableBody = '{"enabled":false}'
$null = Invoke-RestMethod -Method Put "$base/api/admin/nodes/$target" -ContentType "application/json" -Body $disableBody -WebSession $sess -TimeoutSec 10
Write-Output "DISABLED node $target"

Start-Sleep -Seconds 4
$cur2 = Invoke-RestMethod "$base/api/current" -TimeoutSec 10
if ($cur2.node) {
    Write-Output "MIGRATED: id=$($cur2.node.id) name=$($cur2.node.name)"
} else {
    Write-Output "MIGRATE-FAILED: " + ($cur2 | ConvertTo-Json -Compress)
}

# 验证代理仍可用
$out = curl.exe -x http://127.0.0.1:7890 -s --max-time 25 "https://api.ipify.org?format=json"
Write-Output "PROXY-TEST: $out"
