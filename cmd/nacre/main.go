// Nacre — a quiet SSH workspace.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/Mr-losfer/nacre/internal/api"
	"github.com/Mr-losfer/nacre/internal/config"
	"github.com/Mr-losfer/nacre/internal/sshx"
	"github.com/Mr-losfer/nacre/internal/store"
)

var version = "1.0.0"

func main() {
	// Keep the footprint small: this process may sit on a NAS with 1GB RAM.
	debug.SetGCPercent(50)
	debug.SetMemoryLimit(320 << 20)

	cfg := config.Load(version)
	log.SetFlags(log.Ldate | log.Ltime)

	st, err := store.Open(cfg.DataDir)
	if err != nil {
		log.Fatalf("无法初始化数据目录 %s: %v", cfg.DataDir, err)
	}
	if pw, ok := cfg.ProvisionPassword(); ok {
		if err := st.SetPassword(pw); err != nil {
			log.Printf("安装密码写入失败: %v", err)
		} else {
			log.Printf("已应用安装向导中的访问密码")
		}
	}

	mgr := sshx.NewManager(st, cfg)
	srv, err := api.New(cfg, st, mgr)
	if err != nil {
		log.Fatalf("初始化失败: %v", err)
	}

	httpSrv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for range t.C {
			mgr.Reap()
		}
	}()

	go func() {
		log.Printf("Nacre %s 已启动 · http://%s", version, cfg.Addr)
		if !st.HasPassword() {
			log.Printf("首次运行：请打开页面设置访问密码")
		}
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("监听失败: %v", err)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig

	log.Printf("正在退出，关闭所有 SSH 会话…")
	mgr.CloseAll()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
}
