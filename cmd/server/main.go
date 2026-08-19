package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/sync/errgroup"

	"github.com/godaily/laundry-track/internal/config"
	"github.com/godaily/laundry-track/internal/domain"
	"github.com/godaily/laundry-track/internal/jobs"
	"github.com/godaily/laundry-track/internal/notify"
	"github.com/godaily/laundry-track/internal/repo"
	"github.com/godaily/laundry-track/internal/service"
	"github.com/godaily/laundry-track/internal/web"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("laundry-track: %v", err)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	db, err := repo.Open(cfg.DBPath)
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	defer db.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 首次启动种子
	if err := seed(ctx, db, cfg); err != nil {
		return fmt.Errorf("seed: %w", err)
	}

	provider := notify.NewMockSMS()
	queue := notify.NewQueue(db, provider, 3)
	svc := service.New(db, queue, time.Now)

	srv := web.NewServer(svc, db, cfg.Addr, cfg.Location)

	g, gctx := errgroup.WithContext(ctx)

	g.Go(func() error {
		return queue.Run(gctx)
	})
	g.Go(func() error {
		return jobs.RunOverdueScanner(gctx, db, 10*time.Minute, time.Now)
	})
	g.Go(func() error {
		return jobs.RunSessionCleaner(gctx, db, time.Hour, time.Now)
	})
	g.Go(func() error {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})

	// 信号监听
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	select {
	case sig := <-sigCh:
		log.Printf("received signal %v, shutting down", sig)
	case <-gctx.Done():
	}
	cancel()

	// 优雅停机: 先关 http, 再等 errgroup, 总超时 10s
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("http shutdown: %v", err)
	}

	done := make(chan struct{})
	go func() {
		_ = g.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-shutdownCtx.Done():
		log.Printf("shutdown timeout reached")
	}
	return nil
}

func seed(ctx context.Context, db *repo.DB, cfg *config.Config) error {
	// 种子 owner
	n, err := db.CountStaff(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		hash, err := bcrypt.GenerateFromPassword([]byte(cfg.AdminPassword), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		staff := &domain.Staff{
			Name:         "owner",
			Phone:        cfg.AdminPhone,
			PasswordHash: string(hash),
			Role:         "owner",
			CreatedAt:    time.Now().UTC(),
		}
		if err := db.CreateStaff(ctx, staff); err != nil {
			return err
		}
		log.Printf("seeded owner %s", cfg.AdminPhone)
	}

	// 种子价目
	if cfg.SeedCatalog {
		if err := seedCatalog(ctx, db); err != nil {
			return err
		}
	}
	return nil
}

func seedCatalog(ctx context.Context, db *repo.DB) error {
	cats := []domain.Category{
		{Name: "衬衫", BasePriceCents: 2000, EstHours: 48, Active: true},
		{Name: "西裤", BasePriceCents: 2500, EstHours: 48, Active: true},
		{Name: "西服上衣", BasePriceCents: 4000, EstHours: 72, Active: true},
		{Name: "连衣裙", BasePriceCents: 3500, EstHours: 48, Active: true},
		{Name: "羽绒服", BasePriceCents: 5000, EstHours: 96, Active: true},
		{Name: "大衣", BasePriceCents: 4500, EstHours: 72, Active: true},
		{Name: "毛衣", BasePriceCents: 3000, EstHours: 48, Active: true},
		{Name: "皮衣", BasePriceCents: 6000, EstHours: 96, Active: true},
		{Name: "床单", BasePriceCents: 1500, EstHours: 48, Active: true},
		{Name: "窗帘", BasePriceCents: 2000, EstHours: 72, Active: true},
	}
	for i := range cats {
		if err := db.SaveCategory(ctx, &cats[i]); err != nil {
			return err
		}
	}

	fabrics := []domain.Fabric{
		{Name: "棉麻", Coeff: 1.0},
		{Name: "化纤", Coeff: 0.9},
		{Name: "羊毛", Coeff: 1.3},
		{Name: "真丝", Coeff: 1.6},
		{Name: "皮革", Coeff: 2.2},
		{Name: "羽绒", Coeff: 1.4},
	}
	for i := range fabrics {
		if err := db.SaveFabric(ctx, &fabrics[i]); err != nil {
			return err
		}
	}

	addons := []domain.Addon{
		{Name: "去渍", PriceCents: 800, Active: true},
		{Name: "精熨", PriceCents: 600, Active: true},
		{Name: "除螨", PriceCents: 1000, Active: true},
		{Name: "独立包装", PriceCents: 300, Active: true},
	}
	for i := range addons {
		if err := db.SaveAddon(ctx, &addons[i]); err != nil {
			return err
		}
	}
	log.Printf("seeded catalog")
	return nil
}
