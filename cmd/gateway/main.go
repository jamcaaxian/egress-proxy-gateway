package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jamcaaxian/egress-proxy-gateway/internal/api"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/app"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/config"
	"github.com/jamcaaxian/egress-proxy-gateway/internal/svc"
	"golang.org/x/term"
)

func main() {
	cfgPath := flag.String("config", "config.yaml", "配置文件路径")
	install := flag.Bool("install", false, "安装或更新 Windows 服务")
	uninstall := flag.Bool("uninstall", false, "停止并卸载 Windows 服务")
	gencert := flag.Bool("gencert", false, "生成部署地址的自签 HTTPS 证书")
	resetAdmin := flag.Bool("reset-admin", false, "在本机恢复 initial_username 指定的管理员")
	check := flag.Bool("check-config", false, "检查 YAML 和启动参数")
	flag.Parse()
	if *uninstall {
		fatalIf(svc.Uninstall())
		fmt.Println("服务已卸载")
		return
	}
	if !*install && !*gencert && !*resetAdmin && !*check && svc.IsWindowsService() {
		fatalIf(runWindowsService(*cfgPath))
		return
	}
	cfg, err := config.Load(*cfgPath)
	fatalIf(err)
	switch {
	case *check:
		fmt.Println("配置检查通过")
	case *gencert:
		fatalIf(generateSelfSignedCert(cfg))
		fmt.Printf("证书已生成至 %s\n", cfg.Server.CertFile)
	case *resetAdmin:
		if cfg.Admin.InitialPassword == "" && term.IsTerminal(int(os.Stdin.Fd())) {
			fmt.Fprint(os.Stderr, "输入新管理员密码（12 到 72 字节） ")
			value, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Fprintln(os.Stderr)
			fatalIf(err)
			cfg.Admin.InitialPassword = string(value)
		}
		fatalIf(app.RecoverAdmin(cfg))
		fmt.Println("管理员已恢复")
	case *install:
		fatalIf(svc.Install(*cfgPath, cfg))
		fmt.Printf("服务 %s 已注册\n", svc.ServiceName)
	default:
		ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer cancel()
		process, err := startGateway(cfg)
		fatalIf(err)
		select {
		case <-ctx.Done():
			process.stop()
		case err := <-process.done:
			process.stop()
			fatalIf(err)
		}
	}
}

func runWindowsService(path string) error {
	var running *gateway
	return svc.Run(&svc.App{
		Start: func() (<-chan error, error) {
			cfg, err := config.Load(path)
			if err != nil {
				return nil, err
			}
			running, err = startGateway(cfg)
			if err != nil {
				return nil, err
			}
			return running.done, nil
		},
		Stop: func() { running.stop() },
	})
}

func fatalIf(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

type gateway struct {
	service *app.Service
	server  *http.Server
	done    chan error
}

// startGateway acquires both listeners and checks the TLS key before returning.
func startGateway(cfg *config.Config) (*gateway, error) {
	address := net.JoinHostPort(cfg.Server.Listen, strconv.Itoa(cfg.Server.WebPort))
	var tlsConfig *tls.Config
	if cfg.Server.HTTPSEnabled {
		cert, err := tls.LoadX509KeyPair(cfg.Server.CertFile, cfg.Server.KeyFile)
		if err != nil {
			return nil, fmt.Errorf("加载 HTTPS 证书失败: %w", err)
		}
		tlsConfig = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, fmt.Errorf("Web 端口监听失败: %w", err)
	}
	service, err := app.New(cfg)
	if err != nil {
		_ = listener.Close()
		return nil, err
	}
	if err := service.Start(); err != nil {
		_ = listener.Close()
		service.Stop()
		return nil, err
	}
	server := &http.Server{
		Addr: address, Handler: api.NewServer(service).Handler(), TLSConfig: tlsConfig,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 40 * time.Second,
		IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10,
	}
	process := &gateway{service: service, server: server, done: make(chan error, 1)}
	webDone := make(chan error, 1)
	go func() {
		var err error
		if tlsConfig != nil {
			err = server.ServeTLS(listener, "", "")
		} else {
			err = server.Serve(listener)
		}
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		webDone <- err
	}()
	go func() {
		select {
		case err := <-webDone:
			process.done <- err
		case err := <-service.Kernel().Failures():
			process.done <- err
		}
	}()
	log.Printf("Web 服务监听 %s，代理已监听 %s:%d", address, cfg.Proxy.Listen, cfg.Proxy.Port)
	return process, nil
}

func (g *gateway) stop() {
	if g == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := g.server.Shutdown(ctx); err != nil {
		_ = g.server.Close()
	}
	g.service.Stop()
}
