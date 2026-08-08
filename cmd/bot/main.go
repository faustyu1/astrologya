package main

import (
	"log/slog"
	"os"

	"github.com/faustyu/astrologya/internal/config"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("config", "err", err)
		os.Exit(1)
	}
	slog.Info("started", "channel", cfg.TelegramChannel, "models", len(cfg.OpenRouterModels))
}
