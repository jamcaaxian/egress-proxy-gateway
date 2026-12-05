$ErrorActionPreference = "Stop"
Push-Location $PSScriptRoot
try {
    go test -count=1 ./internal/app -run '^TestFailoverMigratesWithoutEmployeeRequest$'
    if ($LASTEXITCODE -ne 0) { throw "Failover test failed" }
} finally {
    Pop-Location
}
