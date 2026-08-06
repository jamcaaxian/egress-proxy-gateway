//go:build windows

// Package svc 提供 Windows 服务支持（golang.org/x/sys/windows/svc）。
// 前台运行与 SCM 服务模式共用同一套启动逻辑。
package svc

import (
	"fmt"
	"log"

	"golang.org/x/sys/windows/svc"
)

// ServiceName Windows 服务名
const ServiceName = "GatewayProxyService"

// App 服务主体：由外部提供启动/停止函数
type App struct {
	Start func() error
	Stop  func()
}

// handler 实现 svc.Handler
type handler struct {
	app  *App
	stop chan struct{}
	done chan error
}

func (h *handler) Execute(args []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	const cmdsAccepted = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.StartPending}

	// 启动应用
	errCh := make(chan error, 1)
	go func() {
		errCh <- h.app.Start()
	}()
	select {
	case err := <-errCh:
		if err != nil {
			log.Printf("服务启动失败: %v", err)
			return false, 1
		}
	case <-r:
		return false, 1
	}

	changes <- svc.Status{State: svc.Running, Accepts: cmdsAccepted}

	for {
		select {
		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				changes <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				changes <- svc.Status{State: svc.StopPending}
				if h.app.Stop != nil {
					h.app.Stop()
				}
				return false, 0
			}
		case err := <-errCh:
			// 应用异常退出
			log.Printf("服务运行异常: %v", err)
			if h.app.Stop != nil {
				h.app.Stop()
			}
			return false, 1
		}
	}
}

// Run 以服务模式运行（由 SCM 启动时）
func Run(app *App) error {
	isService, err := svc.IsWindowsService()
	if err != nil {
		return fmt.Errorf("判断服务上下文失败: %w", err)
	}
	if !isService {
		return fmt.Errorf("非服务上下文，请直接前台运行")
	}
	return svc.Run(ServiceName, &handler{app: app})
}

// Install 安装服务
func Install() error {
	return installService(ServiceName)
}

// Uninstall 卸载服务
func Uninstall() error {
	return uninstallService(ServiceName)
}
