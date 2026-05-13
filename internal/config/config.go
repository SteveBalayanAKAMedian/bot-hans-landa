package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	Token              string
	ChatID             int64
	AdminUserID        int64
	DBPath             string
	ActivityWindow     time.Duration
	SweepInterval      time.Duration
	EngagementInterval time.Duration
}

func Load() (*Config, error) {
	cfg := &Config{}
	var err error
	if cfg.Token, err = mustString("TELEGRAM_TOKEN"); err != nil {
		return nil, err
	}
	if cfg.DBPath, err = mustString("DB_PATH"); err != nil {
		return nil, err
	}
	if cfg.ChatID, err = mustInt64("CHAT_ID"); err != nil {
		return nil, err
	}
	if cfg.AdminUserID, err = mustInt64("ADMIN_USER_ID"); err != nil {
		return nil, err
	}
	if cfg.ActivityWindow, err = mustDays("ACTIVITY_WINDOW_DAYS"); err != nil {
		return nil, err
	}
	if cfg.SweepInterval, err = mustHours("SWEEP_INTERVAL_HOURS"); err != nil {
		return nil, err
	}
	if cfg.EngagementInterval, err = mustHours("ENGAGEMENT_INTERVAL_HOURS"); err != nil {
		return nil, err
	}
	return cfg, nil
}

func mustString(name string) (string, error) {
	v := os.Getenv(name)
	if v == "" {
		return "", fmt.Errorf("env %s is required", name)
	}
	return v, nil
}

func mustInt64(name string) (int64, error) {
	s, err := mustString(name)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("env %s: %w", name, err)
	}
	return n, nil
}

func mustDays(name string) (time.Duration, error) {
	n, err := mustPositiveInt(name)
	if err != nil {
		return 0, err
	}
	return time.Duration(n) * 24 * time.Hour, nil
}

func mustHours(name string) (time.Duration, error) {
	n, err := mustPositiveInt(name)
	if err != nil {
		return 0, err
	}
	return time.Duration(n) * time.Hour, nil
}

func mustPositiveInt(name string) (int, error) {
	s, err := mustString(name)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("env %s: %w", name, err)
	}
	if n <= 0 {
		return 0, fmt.Errorf("env %s must be > 0", name)
	}
	return n, nil
}
