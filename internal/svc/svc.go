//go:build windows

package svc

import (
	"fmt"
	"log"
	"sync/atomic"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
)

const ServiceName = "GatewayProxyService"

type App struct {
	Start func() (<-chan error, error)
	Stop  func()
}

type handler struct {
	app    *App
	events *eventlog.Log
	err    error
	failed atomic.Bool
}

func (h *handler) Execute(_ []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending, WaitHint: 30000, CheckPoint: 1}
	done, err := h.app.Start()
	if err != nil {
		return h.failure(err)
	}
	defer h.app.Stop()
	const accepted = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.Running, Accepts: accepted}
	for {
		select {
		case req, ok := <-r:
			if !ok {
				return false, 0
			}
			switch req.Cmd {
			case svc.Interrogate:
				changes <- req.CurrentStatus
			case svc.Stop, svc.Shutdown:
				changes <- svc.Status{State: svc.StopPending, WaitHint: 30000, CheckPoint: 1}
				return false, 0
			}
		case err := <-done:
			if err == nil {
				err = fmt.Errorf("Web 服务意外停止")
			}
			changes <- svc.Status{State: svc.StopPending, WaitHint: 30000, CheckPoint: 1}
			return h.failure(err)
		}
	}
}

func (h *handler) failure(err error) (bool, uint32) {
	log.Printf("网关服务失败: %v", err)
	if h.events != nil {
		if eventErr := h.events.Error(1000, err.Error()); eventErr != nil {
			log.Printf("写入 Windows 事件日志失败: %v", eventErr)
		}
	}
	h.err = err
	h.failed.Store(true)
	return true, 1
}

func Run(app *App) error {
	if !IsWindowsService() {
		return fmt.Errorf("当前进程未由 Windows 服务管理器启动")
	}
	events, err := eventlog.Open(ServiceName)
	if err == nil {
		defer events.Close()
	}
	h := &handler{app: app, events: events}
	if err := svc.Run(ServiceName, h); err != nil {
		return err
	}
	if h.failed.Load() {
		return h.err
	}
	return nil
}
