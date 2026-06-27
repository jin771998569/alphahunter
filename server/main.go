// Package main is the entry point of alphahunter server.
//
// Bootstrapping happens in dependency order; each subsystem is owned
// by its own package under server/initialize.
//
// Current ordering (Phase G3):
//
//	InitConfig → InitLogger → InitGorm → InitRedis
//	  → InitSourceManager → InitRouter → InitScheduler (if enabled)
//
// HTTP server uses graceful shutdown: SIGINT / SIGTERM triggers a 5s
// drain window; outstanding connections are forcibly closed after.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/zap"

	"alphahunter/core"
	"alphahunter/global"
	"alphahunter/initialize"
)

func main() {
	// ---- bootstrap subsystems ----
	initialize.InitConfig()
	initialize.InitLogger()
	initialize.InitGorm()
	initialize.InitRedis()
	mgr := initialize.InitSourceManager()
	r := initialize.InitRouter()

	// ---- scheduler (optional) ----
	var sched *core.Scheduler
	if global.AH_CONFIG.Scheduler.Enabled {
		sched = initialize.InitScheduler(mgr, global.AH_DB)
		global.AH_SCHED = sched
		if sched != nil {
			sched.Start()
		}
	}

	// ---- start HTTP server ----
	addr := fmt.Sprintf("%s:%d", global.AH_CONFIG.Server.Host, global.AH_CONFIG.Server.Port)
	srv := &http.Server{
		Addr:    addr,
		Handler: r,
	}

	go func() {
		global.AH_LOG.Info("http server listening", zap.String("addr", addr))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			global.AH_LOG.Fatal("server failed", zap.Error(err))
		}
	}()

	// ---- graceful shutdown ----
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	global.AH_LOG.Info("shutdown signal received, draining...")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Scheduler first (stop firing new jobs before HTTP closes).
	if sched != nil {
		if err := sched.Stop(ctx); err != nil {
			global.AH_LOG.Warn("scheduler stop incomplete", zap.Error(err))
		}
	}

	if err := srv.Shutdown(ctx); err != nil {
		global.AH_LOG.Fatal("forced shutdown", zap.Error(err))
	}
	global.AH_LOG.Info("server exited cleanly")
}