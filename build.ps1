# 内网代理聚合网关 一键构建脚本
# 用法：powershell -ExecutionPolicy Bypass -File build.ps1
$ErrorActionPreference = "Stop"
$root = $PSScriptRoot

Write-Host "==> [1/3] 构建前端 (web) ..." -ForegroundColor Cyan
Push-Location "$root\web"
npm install
npm run build
Pop-Location

Write-Host "==> [2/3] 构建后端 (gateway.exe) ..." -ForegroundColor Cyan
Push-Location $root
$env:CGO_ENABLED = "0"
go build -trimpath -ldflags "-s -w" -o gateway.exe ./cmd/gateway
if ($LASTEXITCODE -ne 0) { throw "Go build failed" }
Pop-Location

Write-Host "==> [3/3] 完成" -ForegroundColor Green
Write-Host "产物: $root\gateway.exe"
Write-Host "运行: cd $root && .\gateway.exe -config config.yaml"
