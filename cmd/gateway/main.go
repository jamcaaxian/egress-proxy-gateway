// 内网代理聚合网关 · 入口
// 用法：
//
//	gateway.exe                        # 前台运行（开发/调试）
//	gateway.exe -config config.yaml
//	gateway.exe -install               # 安装为 Windows 服务（开机自启+崩溃自重启）
//	gateway.exe -uninstall             # 卸载 Windows 服务
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jamcaaxian/intranet-proxy-gateway/internal/api"
	"github.com/jamcaaxian/intranet-proxy-gateway/internal/app"
	"github.com/jamcaaxian/intranet-proxy-gateway/internal/config"
	"github.com/jamcaaxian/intranet-proxy-gateway/internal/svc"
)

func main() {
	cfgPath := flag.String("config", "config.yaml", "配置文件路径")
	install := flag.Bool("install", false, "安装为 Windows 服务")
	uninstall := flag.Bool("uninstall", false, "卸载 Windows 服务")
	gencert := flag.Bool("gencert", false, "生成自签 HTTPS 证书（data/cert.pem + data/key.pem）")
	flag.Parse()

	// 生成自签证书
	if *gencert {
		cfg, err := config.Load(*cfgPath)
		if err != nil {
			log.Fatalf("配置加载失败: %v", err)
		}
		if err := generateSelfSignedCert(cfg.DataDir, cfg.Server.CertFile, cfg.Server.KeyFile); err != nil {
			log.Fatalf("生成证书失败: %v", err)
		}
		fmt.Printf("自签证书已生成：%s / %s\n", cfg.Server.CertFile, cfg.Server.KeyFile)
		fmt.Println("提示：内网客户端首次访问时需信任该证书（或浏览器确认安全例外）。")
		return
	}

	// 安装/卸载服务
	if *install {
		if err := svc.Install(); err != nil {
			log.Fatalf("安装服务失败: %v", err)
		}
		fmt.Println("服务安装成功：GatewayProxyService（可执行文件所在目录为工作目录）")
		return
	}
	if *uninstall {
		if err := svc.Uninstall(); err != nil {
			log.Fatalf("卸载服务失败: %v", err)
		}
		fmt.Println("服务已卸载")
		return
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("配置加载失败: %v", err)
	}

	// 服务模式：由 SCM 启动
	if svc.IsWindowsService() {
		appCtx, err := app.New(cfg)
		if err != nil {
			log.Fatalf("服务初始化失败: %v", err)
		}
		server := buildHTTPServer(appCtx, cfg)
		err = svc.Run(&svc.App{
			Start: func() error {
				if err := appCtx.Start(); err != nil {
					return err
				}
				go func() {
					var serveErr error
					if cfg.Server.HTTPSEnabled {
						serveErr = server.ListenAndServeTLS(cfg.Server.CertFile, cfg.Server.KeyFile)
					} else {
						serveErr = server.ListenAndServe()
					}
					if serveErr != nil && serveErr != http.ErrServerClosed {
						log.Printf("Web 服务异常: %v", serveErr)
					}
				}()
				log.Printf("网关服务已启动（代理端口 %d / Web 端口 %d）", cfg.Proxy.Port, cfg.Server.WebPort)
				return nil
			},
			Stop: func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = server.Shutdown(ctx)
				appCtx.Stop()
			},
		})
		if err != nil {
			log.Fatalf("服务运行失败: %v", err)
		}
		return
	}

	// 前台模式
	runForeground(cfg)
}

// buildHTTPServer 组装 Web 服务
func buildHTTPServer(svcApp *app.Service, cfg *config.Config) *http.Server {
	return &http.Server{
		Addr:    fmt.Sprintf("%s:%d", cfg.Server.Listen, cfg.Server.WebPort),
		Handler: api.NewServer(svcApp).Handler(),
	}
}

// runForeground 前台运行（开发/调试），Ctrl+C 优雅退出
func runForeground(cfg *config.Config) {
	appCtx, err := app.New(cfg)
	if err != nil {
		log.Fatalf("服务初始化失败: %v", err)
	}
	if err := appCtx.Start(); err != nil {
		log.Fatalf("服务启动失败: %v", err)
	}
	server := buildHTTPServer(appCtx, cfg)
	go func() {
		log.Printf("Web 服务监听 %s:%d", cfg.Server.Listen, cfg.Server.WebPort)
		log.Printf("代理端口 %d", cfg.Proxy.Port)
		var serveErr error
		if cfg.Server.HTTPSEnabled {
			serveErr = server.ListenAndServeTLS(cfg.Server.CertFile, cfg.Server.KeyFile)
		} else {
			serveErr = server.ListenAndServe()
		}
		if serveErr != nil && serveErr != http.ErrServerClosed {
			log.Fatalf("Web 服务异常: %v", serveErr)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("正在关闭...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
	appCtx.Stop()
	log.Println("已退出")
}
