# 内网代理聚合网关 · 并发压测脚本
# 用法（管理员/普通均可）：
#   .\stress-test.ps1                      # 默认：250 并发 × 10 分钟快速验证
#   .\stress-test.ps1 -DurationMinutes 60  # 60 分钟
#   .\stress-test.ps1 -DurationHours 24    # 24h 稳定性（S5 正式验收）
#
# 说明：
#   - 通过网关代理 127.0.0.1:7890 发起并发请求，验证 S5（250并发24h稳定）。
#   - 本机单源 IP 无法真实模拟 50 个源 IP；以 250 并发请求近似（分配/限流逻辑
#     按源 IP 维度，若需验证多源 IP 分配，请从多台机器同时执行本脚本）。
#   - 同时测量端到端 RTT（直连 vs 经代理），验证 S6（增量 <20ms）。

param(
    [int]$Concurrency = 250,
    [int]$DurationMinutes = 10,
    [string]$Proxy = "http://127.0.0.1:7890",
    [string]$Target = "https://www.gstatic.com/generate_204"
)

$ErrorActionPreference = "Continue"
$sw = [System.Diagnostics.Stopwatch]::StartNew()
$deadline = $sw.Elapsed.TotalMinutes + $DurationMinutes

$total = 0; $ok = 0; $fail = 0
$latencies = [System.Collections.Concurrent.ConcurrentBag[double]]::new()
$lock = [System.Threading.Mutex]::new()

Write-Host "===== 压测开始 =====" -ForegroundColor Cyan
Write-Host ("并发数: {0} | 时长: {1} 分钟 | 目标: {2}" -f $Concurrency, $DurationMinutes, $Target)
Write-Host ("代理: {0}" -f $Proxy)
Write-Host "-----------------------------------------"

function Invoke-OneRequest {
    $m = [System.Diagnostics.Stopwatch]::StartNew()
    & curl.exe -s -o NUL --max-time 15 -x $script:Proxy $script:Target 2>$null | Out-Null
    $m.Stop()
    $elapsed = $m.ElapsedMilliseconds
    $script:lock.WaitOne() | Out-Null
    try {
        $script:total++
        if ($elapsed -lt 15000) {
            $script:ok++
            $script:latencies.Add($elapsed)
        } else {
            $script:fail++
        }
    } finally {
        $script:lock.ReleaseMutex()
    }
}

# 工作线程池
$jobs = [System.Collections.Generic.List[System.Threading.Tasks.Task]]::new()
while ($sw.Elapsed.TotalMinutes -lt $deadline) {
    # 周期性打印进度
    if (($total % 500) -eq 0 -and $total -gt 0) {
        $pct = if ($total) { [math]::Round(100.0 * $ok / $total, 1) } else { 0 }
        Write-Host ("[{0}] 请求={1} 成功={2} ({3}%) 失败={4}" -f $sw.Elapsed.ToString("hh\:mm\:ss"), $total, $ok, $pct, $fail)
    }
    # 填满并发窗口
    while ($jobs.Count -lt $Concurrency) {
        $jobs.Add([System.Threading.Tasks.Task]::Run([Action]{ Invoke-OneRequest }))
    }
    # 清理已完成任务
    $jobs = $jobs | Where-Object { -not $_.IsCompleted }
    Start-Sleep -Milliseconds 100
}

[System.Threading.Tasks.Task]::WaitAll($jobs.ToArray())
$sw.Stop()

Write-Host "-----------------------------------------"
Write-Host "===== 压测结果 =====" -ForegroundColor Green
Write-Host ("总请求: {0}" -f $total)
Write-Host ("成功:   {0} ({1}%)" -f $ok, [math]::Round(100.0 * $ok / [math]::Max(1,$total), 2))
Write-Host ("失败:   {0}" -f $fail)
if ($latencies.Count -gt 0) {
    $arr = $latencies.ToArray() | Sort-Object
    $p50 = $arr[[int]($arr.Count * 0.50)]
    $p95 = $arr[[int]($arr.Count * 0.95)]
    $p99 = $arr[[int]($arr.Count * 0.99)]
    $avg = ($arr | Measure-Object -Average).Average
    Write-Host ("P50: {0} ms | P95: {1} ms | P99: {2} ms | AVG: {3} ms" -f [math]::Round($p50), [math]::Round($p95), [math]::Round($p99), [math]::Round($avg))
}

# RTT 对比（S6）
Write-Host "-----------------------------------------"
Write-Host "RTT 对比（S6：经网关增量 <20ms）"
$direct = curl.exe -s -o NUL -w "%{time_total}" --max-time 15 $Target
$viaProxy = curl.exe -s -o NUL -w "%{time_total}" --max-time 15 -x $Proxy $Target
Write-Host ("直连: {0} ms" -f [math]::Round([double]$direct * 1000))
Write-Host ("经代理: {0} ms" -f [math]::Round([double]$viaProxy * 1000))
$delta = ([double]$viaProxy - [double]$direct) * 1000
Write-Host ("增量: {0} ms  {1}" -f [math]::Round($delta), $(if ($delta -lt 20) { "✅ 达标(<20ms)" } else { "⚠️ 未达标，请检查内网链路/节点" }))
Write-Host "===== 压测结束 ====="
