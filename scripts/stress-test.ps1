# 内网代理聚合网关 · 并发压测脚本（高效版：HttpClient 异步并发）
# 用法：
#   .\stress-test.ps1                      # 默认：250 并发 × 1 分钟快速验证
#   .\stress-test.ps1 -DurationMinutes 60  # 60 分钟
#   .\stress-test.ps1 -DurationHours 24    # 24h 稳定性（S5 正式验收）
#
# 说明：
#   - 通过网关代理发起并发请求，验证 S5（250并发24h稳定）与 S6（RTT增量<20ms）。
#   - 本机单源 IP 无法真实模拟 50 个源 IP；以 250 并发请求近似，多源 IP 验证需多台机器同时执行。
#   - 使用 .NET HttpClient（不走 curl 子进程），避免进程风暴。

param(
    [int]$Concurrency = 250,
    [int]$DurationMinutes = 1,
    [string]$Proxy = "http://127.0.0.1:7890",
    [string]$Target = "https://www.gstatic.com/generate_204"
)

$ErrorActionPreference = "Stop"

# 内联 C# 并发压测器：线程管理与请求全部在 C# 内完成（PowerShell 5.1 的
# ScriptBlock 委托无法在独立线程可靠执行，故不在此用 PowerShell 线程）
Add-Type -ReferencedAssemblies System.Net.Http -TypeDefinition @"
using System;
using System.Net.Http;
using System.Net;
using System.Threading;
using System.Collections.Generic;
using System.Diagnostics;

public class GatewayStressResult {
    public long Total;
    public long Ok;
    public long Fail;
    public double P50;
    public double P95;
    public double P99;
    public double Avg;
}

public class GatewayStresser {
    private static long Total = 0;
    private static long Ok = 0;
    private static long Fail = 0;
    private static List<double> Lats = new List<double>();
    private static volatile bool RunFlag = true;

    private static void Worker(string proxy, string target) {
        var h = new HttpClientHandler { Proxy = new WebProxy(proxy), UseProxy = true };
        using (var c = new HttpClient(h)) {
            c.Timeout = TimeSpan.FromSeconds(20);
            while (RunFlag) {
                var m = Stopwatch.StartNew();
                try {
                    using (var r = c.GetAsync(target).Result) {
                        m.Stop();
                        Interlocked.Increment(ref Total);
                        int code = (int)r.StatusCode;
                        if (code >= 200 && code < 400) {
                            Interlocked.Increment(ref Ok);
                            lock (Lats) { Lats.Add(m.Elapsed.TotalMilliseconds); }
                        } else {
                            Interlocked.Increment(ref Fail);
                        }
                    }
                } catch {
                    m.Stop();
                    Interlocked.Increment(ref Total);
                    Interlocked.Increment(ref Fail);
                }
            }
        }
    }

    public static GatewayStressResult Run(string proxy, string target, int concurrency, int durationSeconds) {
        Total = 0; Ok = 0; Fail = 0; Lats.Clear(); RunFlag = true;
        var threads = new List<Thread>();
        for (int i = 0; i < concurrency; i++) {
            var t = new Thread(() => Worker(proxy, target));
            t.IsBackground = true;
            t.Start();
            threads.Add(t);
        }
        var deadline = DateTime.UtcNow.AddSeconds(durationSeconds);
        while (DateTime.UtcNow < deadline) {
            Thread.Sleep(500);
        }
        RunFlag = false;
        foreach (var t in threads) t.Join();

        var res = new GatewayStressResult();
        res.Total = Interlocked.Read(ref Total);
        res.Ok = Interlocked.Read(ref Ok);
        res.Fail = Interlocked.Read(ref Fail);
        lock (Lats) {
            if (Lats.Count > 0) {
                Lats.Sort();
                res.P50 = Lats[(int)(Lats.Count * 0.50)];
                res.P95 = Lats[(int)(Lats.Count * 0.95)];
                res.P99 = Lats[(int)(Lats.Count * 0.99)];
                double sum = 0; foreach (var v in Lats) sum += v;
                res.Avg = sum / Lats.Count;
            }
        }
        return res;
    }
}
"@

$sw = [System.Diagnostics.Stopwatch]::StartNew()
Write-Host "===== 压测开始 =====" -ForegroundColor Cyan
Write-Host ("并发数: {0} | 时长: {1} 分钟 | 目标: {2}" -f $Concurrency, $DurationMinutes, $Target)
Write-Host ("代理: {0}" -f $Proxy)
Write-Host "-----------------------------------------"

$res = [GatewayStresser]::Run($Proxy, $Target, $Concurrency, ($DurationMinutes * 60))
$sw.Stop()

Write-Host "-----------------------------------------"
Write-Host "===== 压测结果 =====" -ForegroundColor Green
Write-Host ("总请求: {0}" -f $res.Total)
Write-Host ("成功:   {0} ({1}%)" -f $res.Ok, [math]::Round(100.0 * $res.Ok / [math]::Max(1, $res.Total), 2))
Write-Host ("失败:   {0}" -f $res.Fail)
if ($res.Total -gt 0) {
    Write-Host ("P50: {0} ms | P95: {1} ms | P99: {2} ms | AVG: {3} ms" -f [math]::Round($res.P50), [math]::Round($res.P95), [math]::Round($res.P99), [math]::Round($res.Avg))
}

# RTT 对比（S6）
Write-Host "-----------------------------------------"
Write-Host "RTT 对比（S6：经网关增量 <20ms）"
$direct = curl.exe -s -o NUL -w "%{time_total}" --max-time 15 $Target
$viaProxy = curl.exe -s -o NUL -w "%{time_total}" --max-time 15 -x $Proxy $Target
Write-Host ("直连: {0} ms" -f [math]::Round([double]$direct * 1000))
Write-Host ("经代理: {0} ms" -f [math]::Round([double]$viaProxy * 1000))
$delta = ([double]$viaProxy - [double]$direct) * 1000
Write-Host ("增量: {0} ms  {1}" -f [math]::Round($delta), $(if ($delta -lt 20) { "OK(<20ms)" } else { "WARN(>=20ms)，请检查内网链路/节点" }))
Write-Host "===== 压测结束 ====="
