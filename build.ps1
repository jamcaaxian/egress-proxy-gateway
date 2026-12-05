$ErrorActionPreference = "Stop"
Push-Location "$PSScriptRoot\web"
try {
    npm ci
    if ($LASTEXITCODE -ne 0) { throw "npm ci failed" }
    npm run build
    if ($LASTEXITCODE -ne 0) { throw "Frontend build failed" }
} finally {
    Pop-Location
}

Push-Location $PSScriptRoot
try {
    $env:CGO_ENABLED = "0"
    go build -trimpath -ldflags "-s -w" -o gateway.exe ./cmd/gateway
    if ($LASTEXITCODE -ne 0) { throw "Go build failed" }
} finally {
    Pop-Location
}

Write-Host "已生成 $PSScriptRoot\gateway.exe"
