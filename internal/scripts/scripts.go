// Package scripts generates platform-specific employee setup scripts.
package scripts

import (
	"encoding/binary"
	"fmt"
	"net"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/config"
)

type OS string

const (
	OSWindows OS = "windows"
	OSMac     OS = "mac"
	OSLinux   OS = "linux"
)

func Generate(os OS, host string, port int, format string) (filename, content, mime string, err error) {
	if !config.ValidHost(host) || port <= 0 || port > 65535 {
		return "", "", "", fmt.Errorf("代理地址无效")
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	switch OS(strings.ToLower(string(os))) {
	case OSWindows:
		switch format {
		case "bat":
			return "set-proxy.bat", winBat(addr), "application/x-msdownload; charset=us-ascii", nil
		case "", "reg":
			return "set-proxy.reg", winReg(addr), "text/plain; charset=utf-16le", nil
		}
	case OSMac:
		return "set-proxy.command", macCommand(host, port), "text/plain; charset=utf-8", nil
	case OSLinux:
		return "set-proxy.sh", linuxSh(addr), "text/plain; charset=utf-8", nil
	}
	return "", "", "", fmt.Errorf("不支持的操作系统或格式")
}

func winReg(addr string) string {
	text := "Windows Registry Editor Version 5.00\r\n\r\n" +
		"[HKEY_CURRENT_USER\\Software\\Microsoft\\Windows\\CurrentVersion\\Internet Settings]\r\n" +
		"\"ProxyEnable\"=dword:00000001\r\n" +
		fmt.Sprintf("\"ProxyServer\"=\"%s\"\r\n", addr) +
		"\"ProxyOverride\"=\"<local>\"\r\n"
	encoded := []byte{0xff, 0xfe}
	for _, value := range utf16.Encode([]rune(text)) {
		encoded = binary.LittleEndian.AppendUint16(encoded, value)
	}
	return string(encoded)
}

func winBat(addr string) string {
	return "@echo off\r\n" +
		"netsh winhttp set proxy proxy-server=\"" + addr + "\" bypass-list=\"<local>\"\r\n" +
		"if errorlevel 1 (\r\n" +
		"  echo WinHTTP proxy could not be configured. Open an elevated command prompt and retry.\r\n" +
		"  exit /b 1\r\n" +
		")\r\n" +
		"echo WinHTTP proxy configured.\r\n"
}

func macCommand(host string, port int) string {
	return "#!/bin/bash\nset -euo pipefail\n" +
		"service=\"${1:-}\"\n" +
		"if [[ -z \"$service\" ]]; then\n" +
		"  networksetup -listallnetworkservices\n" +
		"  read -r -p '请输入要修改的网络服务名 ' service\n" +
		"fi\n" +
		"[[ -n \"$service\" && \"$service\" != -* ]] || exit 1\n" +
		fmt.Sprintf("networksetup -setwebproxy \"$service\" '%s' %d\n", host, port) +
		fmt.Sprintf("networksetup -setsecurewebproxy \"$service\" '%s' %d\n", host, port) +
		"printf '%s\\n' '网页代理已启用'\n"
}

func linuxSh(addr string) string {
	return "#!/bin/bash\n" +
		"if [[ \"${BASH_SOURCE[0]}\" == \"$0\" ]]; then\n" +
		"  printf '%s\\n' '请在 Bash 中运行 source ./set-proxy.sh，使变量应用于当前终端。' >&2\n" +
		"  exit 1\n" +
		"fi\n" +
		"export http_proxy='http://" + addr + "'\n" +
		"export https_proxy=\"$http_proxy\"\n" +
		"# 由此终端启动且支持代理环境变量的程序会使用此地址。\n"
}
