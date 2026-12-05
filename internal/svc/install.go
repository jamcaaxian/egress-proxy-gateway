//go:build windows

package svc

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/config"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
	"golang.org/x/sys/windows/svc/mgr"
)

func Install(cfgPath string, cfg *config.Config) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cfgPath, err = filepath.Abs(cfgPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return err
	}
	manager, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("连接服务管理器失败: %w", err)
	}
	defer manager.Disconnect()
	if err := ensureEventSource(); err != nil {
		return fmt.Errorf("注册事件日志来源失败: %w", err)
	}

	options := mgr.Config{
		DisplayName: "内网代理聚合网关", Description: "出口代理聚合和节点故障转移",
		StartType: mgr.StartAutomatic, SidType: windows.SERVICE_SID_TYPE_UNRESTRICTED,
		ServiceStartName: `NT AUTHORITY\LocalService`,
	}
	service, err := manager.OpenService(ServiceName)
	created := false
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		service, err = manager.CreateService(ServiceName, exe, options, "-config", cfgPath)
		created = err == nil
	}
	if err != nil {
		return err
	}
	defer service.Close()
	if !created {
		options.BinaryPathName = syscall.EscapeArg(exe) + " -config " + syscall.EscapeArg(cfgPath)
		if err := service.UpdateConfig(options); err != nil {
			return err
		}
	}
	finish := false
	defer func() {
		if created && !finish {
			_ = service.Delete()
		}
	}()
	identity := "NT SERVICE\\" + ServiceName
	for _, file := range []string{exe, cfgPath} {
		if err := systemCommand("icacls.exe", file, "/grant", identity+":(R)"); err != nil {
			return err
		}
	}
	if cfg.Server.HTTPSEnabled {
		for _, file := range []string{cfg.Server.CertFile, cfg.Server.KeyFile} {
			if err := systemCommand("icacls.exe", file, "/grant", identity+":(R)"); err != nil {
				return err
			}
		}
	}
	if err := systemCommand("icacls.exe", cfg.DataDir, "/grant", identity+":(OI)(CI)M"); err != nil {
		return err
	}
	for _, name := range []string{"gateway.db", "gateway.db-wal", "gateway.db-shm"} {
		p := filepath.Join(cfg.DataDir, name)
		if _, err := os.Stat(p); err == nil {
			if err := systemCommand("icacls.exe", p, "/grant", identity+":(M)"); err != nil {
				return err
			}
		}
	}
	if err := service.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 15 * time.Second},
		{Type: mgr.ServiceRestart, Delay: time.Minute},
		{Type: mgr.NoAction},
	}, 86400); err != nil {
		return err
	}
	if err := service.SetRecoveryActionsOnNonCrashFailures(true); err != nil {
		return err
	}
	if err := installFirewall(exe, cfg); err != nil {
		return err
	}
	finish = true
	return nil
}

func ensureEventSource() error {
	path := `SYSTEM\CurrentControlSet\Services\EventLog\Application\` + ServiceName
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return eventlog.InstallAsEventCreate(ServiceName, eventlog.Error)
	}
	if err != nil {
		return err
	}
	return key.Close()
}

func systemCommand(name string, args ...string) error {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	out, err := exec.Command(filepath.Join(dir, name), args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s 失败: %w (%s)", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

var firewallNames = []string{"Gateway-Web-80", "Gateway-Proxy-7890", "Egress-Gateway-Web", "Egress-Gateway-Proxy", "Egress-Gateway-UDP"}

func removeFirewall() {
	for _, name := range firewallNames {
		_ = systemCommand("netsh.exe", "advfirewall", "firewall", "delete", "rule", "name="+name)
	}
}

func installFirewall(exe string, cfg *config.Config) error {
	removeFirewall()
	proxyIP, _ := netip.ParseAddr(cfg.Proxy.Listen)
	webIP, _ := netip.ParseAddr(cfg.Server.Listen)
	add := func(name, protocol string, port int, prefixes []string) error {
		if len(prefixes) == 0 {
			return nil
		}
		return systemCommand("netsh.exe", "advfirewall", "firewall", "add", "rule", "name="+name, "dir=in", "action=allow", "protocol="+protocol,
			"program="+exe, "localport="+strconv.Itoa(port), "remoteip="+strings.Join(prefixes, ","))
	}
	if !webIP.IsLoopback() {
		webCIDRs := append([]string{}, cfg.Server.AdminCIDRs...)
		webCIDRs = append(webCIDRs, cfg.Server.TrustedProxyCIDRs...)
		webCIDRs = append(webCIDRs, cfg.Proxy.ClientCIDRs...)
		if err := add("Egress-Gateway-Web", "TCP", cfg.Server.WebPort, webCIDRs); err != nil {
			return err
		}
	}
	if !proxyIP.IsLoopback() {
		if err := add("Egress-Gateway-Proxy", "TCP", cfg.Proxy.Port, cfg.Proxy.ClientCIDRs); err != nil {
			return err
		}
		if cfg.Proxy.AllowUDP {
			if err := add("Egress-Gateway-UDP", "UDP", cfg.Proxy.Port, cfg.Proxy.ClientCIDRs); err != nil {
				return err
			}
		}
	}
	return nil
}

func Uninstall() error {
	manager, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer manager.Disconnect()
	service, err := manager.OpenService(ServiceName)
	if err != nil {
		return err
	}
	defer service.Close()
	status, err := service.Query()
	if err != nil {
		return err
	}
	if status.State != svc.Stopped && status.State != svc.StopPending {
		if _, err := service.Control(svc.Stop); err != nil {
			return err
		}
	}
	deadline := time.Now().Add(30 * time.Second)
	for status.State != svc.Stopped {
		if time.Now().After(deadline) {
			return errors.New("等待服务停止超时")
		}
		time.Sleep(200 * time.Millisecond)
		status, err = service.Query()
		if err != nil {
			return err
		}
	}
	if err := service.Delete(); err != nil {
		return err
	}
	removeFirewall()
	return nil
}

func IsWindowsService() bool {
	ok, err := svc.IsWindowsService()
	return err == nil && ok
}
