//go:build !windows

package svc

import (
	"errors"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/config"
)

const ServiceName = "GatewayProxyService"

type App struct {
	Start func() (<-chan error, error)
	Stop  func()
}

func IsWindowsService() bool { return false }

func Run(*App) error { return errors.New("当前平台不支持 Windows 服务") }

func Install(string, *config.Config) error {
	return errors.New("当前平台不支持安装 Windows 服务")
}

func Uninstall() error { return errors.New("当前平台不支持卸载 Windows 服务") }
