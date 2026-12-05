param([ValidateRange(1, 1440)][int]$DurationMinutes = 1)
$ErrorActionPreference = "Stop"
Push-Location (Split-Path $PSScriptRoot -Parent)
try {
    go test -run '^$' -bench '^BenchmarkLocalProxy$' -benchmem "-benchtime=${DurationMinutes}m" ./internal/kernel
    if ($LASTEXITCODE -ne 0) { throw "Local proxy benchmark failed" }
} finally {
    Pop-Location
}
