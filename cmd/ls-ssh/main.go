// LS SSH — a quiet SSH workspace.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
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
	"github.com/Mr-losfer/nacre/internal/update"
)

var version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}

	// Keep the footprint small: this process may sit on a NAS with 1GB RAM.
	debug.SetGCPercent(50)
	debug.SetMemoryLimit(320 << 20)

	cfg := config.Load(version)
	log.SetFlags(log.Ldate | log.Ltime)

	// A previous run may have staged a newer binary. Verify it before handing
	// over, so a bad download cannot take the service down.
	if path, ver, ok := update.Staged(cfg.DataDir, version); ok {
		if err := update.Verify(path, ver); err != nil {
			log.Printf("已下载的 %s 自检失败，继续使用当前版本：%v", ver, err)
		} else {
			log.Printf("切换到已下载的新版本 %s", ver)
			if err := update.Exec(path); err != nil {
				log.Printf("切换失败，继续使用当前版本：%v", err)
			}
		}
	}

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
	srv, err := api.New(cfg, st, mgr, version)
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

	// Check for releases every six hours. The first attempt waits a little so
	// boot stays quiet on slow disks.
	go func() {
		timer := time.NewTimer(45 * time.Second)
		defer timer.Stop()
		for {
			<-timer.C
			if st.UpdateState().AutoCheck {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				if _, err := srv.CheckUpdate(ctx); err != nil {
					log.Printf("检查更新失败: %v", err)
				}
				cancel()
			}
			timer.Reset(6 * time.Hour)
		}
	}()

	go func() {
		log.Printf("LS SSH %s 已启动 · http://%s", version, cfg.Addr)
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
