@echo off
chcp 65001 >nul
setlocal
set "EXE=%~dp0gateway.exe"
set "CONFIG=%~dp0config.yaml"
if not exist "%EXE%" (
    echo 未找到 gateway.exe。
    exit /b 1
)
if /i "%~1"=="uninstall" (
    "%EXE%" -uninstall
    exit /b
)
if not exist "%CONFIG%" (
    echo 请先把 config.yaml.example 复制为 config.yaml 并填写部署配置。
    exit /b 1
)
"%EXE%" -config "%CONFIG%" -install
if errorlevel 1 exit /b 1
powershell -NoProfile -Command "$ErrorActionPreference='Stop'; $s=Get-Service GatewayProxyService; if ($s.Status -eq 'Running') { Restart-Service -InputObject $s } else { Start-Service -InputObject $s }; $s.WaitForStatus('Running',[TimeSpan]::FromSeconds(30))"
if errorlevel 1 (
    echo 服务未启动。请检查服务事件日志和管理员初始化。
    exit /b 1
)
echo 服务 GatewayProxyService 正在运行。
