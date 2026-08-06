@echo off
REM 内网代理聚合网关 一键安装/卸载脚本
REM 必须以管理员身份运行（右键 → 以管理员身份运行）
chcp 65001 >nul
setlocal

set "ROOT=%~dp0"
set "EXE=%ROOT%gateway.exe"

if not exist "%EXE%" (
    echo [错误] 未找到 gateway.exe，请先运行 build.ps1 构建。
    pause
    exit /b 1
)

echo ============================================
echo  内网代理聚合网关 安装工具
echo ============================================
echo.
echo [1] 安装为 Windows 服务（开机自启 + 崩溃自重启）
echo [2] 卸载服务
echo [3] 仅放行防火墙端口
echo [4] 退出
echo.
set /p CHOICE=请选择操作 (1-4):

if "%CHOICE%"=="1" goto install
if "%CHOICE%"=="2" goto uninstall
if "%CHOICE%"=="3" goto firewall
if "%CHOICE%"=="4" exit /b 0

:install
echo.
echo [1/3] 放行防火墙端口 80/443/7890 ...
netsh advfirewall firewall delete rule name="Gateway-Web-80" >nul 2>&1
netsh advfirewall firewall delete rule name="Gateway-Proxy-7890" >nul 2>&1
netsh advfirewall firewall add rule name="Gateway-Web-80" dir=in action=allow protocol=TCP localport=80
netsh advfirewall firewall add rule name="Gateway-Proxy-7890" dir=in action=allow protocol=TCP localport=7890
echo.
echo [2/3] 注册 Windows 服务 ...
"%EXE%" -install
if errorlevel 1 (
    echo [错误] 服务安装失败。
    pause
    exit /b 1
)
echo.
echo [3/3] 启动服务 ...
sc start GatewayProxyService
echo.
echo 安装完成！服务名：GatewayProxyService
echo 员工代理地址：网关IP:7890    管理后台：http://网关IP/admin
echo.
pause
exit /b 0

:uninstall
echo.
echo 停止并卸载服务 ...
sc stop GatewayProxyService >nul 2>&1
"%EXE%" -uninstall
echo 卸载完成。
pause
exit /b 0

:firewall
echo.
netsh advfirewall firewall delete rule name="Gateway-Web-80" >nul 2>&1
netsh advfirewall firewall delete rule name="Gateway-Proxy-7890" >nul 2>&1
netsh advfirewall firewall add rule name="Gateway-Web-80" dir=in action=allow protocol=TCP localport=80
netsh advfirewall firewall add rule name="Gateway-Proxy-7890" dir=in action=allow protocol=TCP localport=7890
echo 防火墙规则已放行 80/7890。
pause
exit /b 0
