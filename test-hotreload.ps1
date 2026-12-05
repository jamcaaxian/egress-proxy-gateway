$ErrorActionPreference = "Stop"
Push-Location $PSScriptRoot
try {
    go test -count=1 ./internal/kernel -run '^TestLiveProxyPublishesNewRoutesAndKeepsOldTransfer$'
    if ($LASTEXITCODE -ne 0) { throw "Live route update test failed" }
} finally {
    Pop-Location
}
