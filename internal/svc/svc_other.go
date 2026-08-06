//go:build !windows

// Package svc 的非 Windows 桩实现：Windows 服务能力仅支持 Windows 平台。
// 非 Windows 平台以前台方式运行，服务安装/卸载相关命令返回明确错误提示。
package svc

import "errors"

// ServiceName Windows 服务名（仅 Windows 平台使用）
const ServiceName = "GatewayProxyService"

// App 服务主体：由外部提供启动/停止函数（与 Windows 实现保持同构）
type App struct {
	Start func() error
	Stop  func()
}

// IsWindowsService 非 Windows 平台恒为 false，程序将走前台运行路径
func IsWindowsService() bool { return false }

// Run 非 Windows 平台不支持服务模式
func Run(_ *App) error { return errors.New("服务模式仅支持 Windows，请直接前台运行") }

// Install 非 Windows 平台不支持
func Install() error { return errors.New("安装 Windows 服务仅支持 Windows 平台") }

// Uninstall 非 Windows 平台不支持
func Uninstall() error { return errors.New("卸载 Windows 服务仅支持 Windows 平台") }
