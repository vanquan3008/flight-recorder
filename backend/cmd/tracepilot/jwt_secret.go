package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/config"
)

func ensureJWTSecret(cfg *config.Config, logger *slog.Logger) error {
	log := logger.With("component", "authentication")
	if cfg.Auth.JWTSecret == "" {
		if cfg.App.Production {
			return errors.New("TRACEPILOT_AUTH_JWT_SECRET is required in production")
		}
		secret, err := auth.NewJWTSecret()
		if err != nil {
			return fmt.Errorf("generate JWT secret: %w", err)
		}
		cfg.Auth.JWTSecret = hex.EncodeToString(secret)
		log.Warn("generated an ephemeral JWT secret; when the process restarts, sessions end and two-step sign-in secrets become unreadable")
	}
	if cfg.Auth.IngestJWTSecret == "" {
		cfg.Auth.IngestJWTSecret = cfg.Auth.JWTSecret
		log.Warn("ingest JWT secret not configured; ingest tokens use the account secret")
	}
	return nil
}
