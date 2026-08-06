//go:build windows

package svc

import (
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// installService 安装为 Windows 服务（开机自启 + 崩溃自动重启）
func installService(name string) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("获取可执行路径失败: %w", err)
	}
	// 服务工作目录设为可执行文件所在目录（保证找到 config.yaml / data）
	workDir := filepath.Dir(exe)

	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("连接服务管理器失败: %w", err)
	}
	defer m.Disconnect()

	// 若已存在则先删除（重建）
	if s, err := m.OpenService(name); err == nil {
		_ = s.Delete()
		s.Close()
	}

	s, err := m.CreateService(
		name,
		exe,
		mgr.Config{
			DisplayName:      "内网代理聚合网关",
			Description:      "内网代理聚合网关：节点负载均衡与智能路由，员工代理统一入口。",
			StartType:        mgr.StartAutomatic,
			BinaryPathName:   fmt.Sprintf(`"%s" -config "%s"`, exe, filepath.Join(workDir, "config.yaml")),
			ServiceStartName: "",
		},
	)
	if err != nil {
		return fmt.Errorf("创建服务失败: %w", err)
	}
	defer s.Close()

	// 崩溃自动重启（SCM 恢复策略）
	if err := s.SetRecoveryActions(
		[]mgr.RecoveryAction{
			{Type: mgr.ServiceRestart, Delay: 5000},
			{Type: mgr.ServiceRestart, Delay: 15000},
			{Type: mgr.ServiceRestart, Delay: 60000},
		},
		86400, // 重置计数（秒）
	); err != nil {
		return fmt.Errorf("设置恢复策略失败: %w", err)
	}
	return nil
}

// uninstallService 卸载服务
func uninstallService(name string) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("连接服务管理器失败: %w", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return fmt.Errorf("服务不存在: %w", err)
	}
	defer s.Close()
	if err := s.Delete(); err != nil {
		return fmt.Errorf("删除服务失败: %w", err)
	}
	return nil
}

// IsWindowsService 是否运行在 SCM 服务上下文
func IsWindowsService() bool {
	ok, err := svc.IsWindowsService()
	return err == nil && ok
}
