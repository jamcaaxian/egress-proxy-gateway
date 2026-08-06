// 内网代理聚合网关 · 入口
// 用法：
//
//	gateway.exe                    # 前台运行（开发/调试）
//	gateway.exe -config config.yaml
//	gateway.exe -install           # 安装为 Windows 服务（M3）
//	gateway.exe -uninstall         # 卸载 Windows 服务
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

	"gateway/internal/api"
	"gateway/internal/app"
	"gateway/internal/config"
)

func main() {
	cfgPath := flag.String("config", "config.yaml", "配置文件路径")
	runForeground := flag.Bool("fg", true, "前台运行")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("配置加载失败: %v", err)
	}

	svc, err := app.New(cfg)
	if err != nil {
		log.Fatalf("服务初始化失败: %v", err)
	}
	if err := svc.Start(); err != nil {
		log.Fatalf("服务启动失败: %v", err)
	}

	srv := &http.Server{
		Addr:    fmt.Sprintf("%s:%d", cfg.Server.Listen, cfg.Server.WebPort),
		Handler: api.NewServer(svc).Handler(),
	}

	go func() {
		log.Printf("Web 服务监听 %s:%d", cfg.Server.Listen, cfg.Server.WebPort)
		log.Printf("代理端口 %d", cfg.Proxy.Port)
		var err error
		if cfg.Server.HTTPSEnabled {
			err = srv.ListenAndServeTLS(cfg.Server.CertFile, cfg.Server.KeyFile)
		} else {
			err = srv.ListenAndServe()
		}
		if err != nil && err != http.ErrServerClosed {
			log.Fatalf("Web 服务异常: %v", err)
		}
	}()

	waitForShutdown(srv, svc, runForeground)
}

// waitForShutdown 等待退出信号并优雅关闭
func waitForShutdown(srv *http.Server, svc *app.Service, fg *bool) {
	_ = fg
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("正在关闭...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	svc.Stop()
	log.Println("已退出")
}
