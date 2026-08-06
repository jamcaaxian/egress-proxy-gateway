// Package scripts 生成各平台的一键配置脚本（PRD FR-EMP-03）。
// 下载前由前端弹窗确认；脚本内含 SmartScreen / 未签名提示。
package scripts

import (
	"fmt"
	"strings"
)

// OS 平台标识
type OS string

const (
	OSWindows OS = "windows"
	OSMac     OS = "mac"
	OSLinux   OS = "linux"
)

// Generate 生成脚本内容。format 仅 windows 生效：reg / bat。
func Generate(os OS, gatewayIP string, port int, format string) (filename, content, mime string, err error) {
	addr := fmt.Sprintf("%s:%d", gatewayIP, port)
	switch os {
	case OSWindows:
		if format == "bat" {
			return "set-proxy.bat", winBat(addr), "application/x-msdownload; charset=utf-8", nil
		}
		return "set-proxy.reg", winReg(addr), "text/plain; charset=utf-16le", nil
	case OSMac:
		return "set-proxy.command", macCommand(gatewayIP, port), "text/plain; charset=utf-8", nil
	case OSLinux:
		return "set-proxy.sh", linuxSh(addr), "text/plain; charset=utf-8", nil
	default:
		return "", "", "", fmt.Errorf("不支持的操作系统: %s", os)
	}
}

// winReg 注册表脚本（作用于浏览器/WinINET 系统代理）
func winReg(addr string) string {
	return "Windows Registry Editor Version 5.00\r\n\r\n" +
		"[HKEY_CURRENT_USER\\Software\\Microsoft\\Windows\\CurrentVersion\\Internet Settings]\r\n" +
		"\"ProxyEnable\"=dword:00000001\r\n" +
		fmt.Sprintf("\"ProxyServer\"=\"%s\"\r\n", addr) +
		"\"ProxyOverride\"=\"<local>\"\r\n" +
		"\r\n" +
		"; 若 SmartScreen 提示，点击「更多信息」→「仍要运行」\r\n"
}

// winBat netsh winhttp 脚本（作用于 WinHTTP 应用，与 .reg 差异见运维 FAQ）
func winBat(addr string) string {
	return "@echo off\r\n" +
		"echo 正在配置 WinHTTP 系统代理为 " + addr + " ...\r\n" +
		"netsh winhttp set proxy proxy-server=\"" + addr + "\" bypass-list=\"<local>\"\r\n" +
		"echo 完成。若提示权限不足，请右键「以管理员身份运行」。\r\n" +
		"pause\r\n"
}

// macCommand macOS 网络代理脚本
func macCommand(ip string, port int) string {
	return "#!/bin/bash\n" +
		"# 配置 macOS 系统代理（Wi-Fi 接口）\n" +
		"# 若提示未签名，请在「系统设置 → 隐私与安全性」中允许运行\n" +
		fmt.Sprintf("networksetup -setwebproxy \"Wi-Fi\" %s %d\n", ip, port) +
		fmt.Sprintf("networksetup -setsecurewebproxy \"Wi-Fi\" %s %d\n", ip, port) +
		"networksetup -setproxybypassdomains \"Wi-Fi\" \"*.local\" \"localhost\"\n" +
		"echo \"代理已配置为 " + ip + ":" + fmt.Sprint(port) + "\"\n"
}

// linuxSh Linux 环境变量代理脚本
func linuxSh(addr string) string {
	return "#!/bin/bash\n" +
		"# 配置 http_proxy / https_proxy 环境变量\n" +
		fmt.Sprintf("export http_proxy=\"http://%s\"\n", addr) +
		fmt.Sprintf("export https_proxy=\"http://%s\"\n", addr) +
		"# 持久化建议：将上述两行追加到 ~/.bashrc；或写入 /etc/environment（需 sudo）\n"
}

// Supported 是否支持该平台
func Supported(os string) bool {
	switch OS(strings.ToLower(os)) {
	case OSWindows, OSMac, OSLinux:
		return true
	}
	return false
}
