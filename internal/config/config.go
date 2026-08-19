// Package config 环境变量解析(变量表见 spec §8)。
package config

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	Addr          string // LT_ADDR, 默认 :8080
	DBPath        string // LT_DB_PATH, 默认 /data/laundry.db
	TZ            string // LT_TZ, 默认 Asia/Shanghai
	AdminPhone    string // LT_ADMIN_PHONE
	AdminPassword string // LT_ADMIN_PASSWORD
	SeedCatalog   bool   // LT_SEED_CATALOG, 默认 true
	Location      *time.Location
}

// Load 读取环境变量并加载时区; 时区非法返回错误。
func Load() (*Config, error) {
	cfg := &Config{
		Addr:          getEnv("LT_ADDR", ":8080"),
		DBPath:        getEnv("LT_DB_PATH", "/data/laundry.db"),
		TZ:            getEnv("LT_TZ", "Asia/Shanghai"),
		AdminPhone:    getEnv("LT_ADMIN_PHONE", "13800000000"),
		AdminPassword: getEnv("LT_ADMIN_PASSWORD", "admin123"),
		SeedCatalog:   getBoolEnv("LT_SEED_CATALOG", true),
	}

	loc, err := time.LoadLocation(cfg.TZ)
	if err != nil {
		return nil, err
	}
	cfg.Location = loc

	return cfg, nil
}

func getEnv(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func getBoolEnv(key string, def bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}
