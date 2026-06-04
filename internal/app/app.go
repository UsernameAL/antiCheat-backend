package app

import (
	"github.com/UsernameAL/antiCheat-backend/internal/auth"
	"github.com/UsernameAL/antiCheat-backend/internal/config"
	"github.com/UsernameAL/antiCheat-backend/internal/store"
	"github.com/redis/go-redis/v9"
)

type App struct {
	Config config.Config
	Store  store.Store
	Tokens auth.TokenManager
	Redis  *redis.Client
}

func New(cfg config.Config, st store.Store, redis *redis.Client) App {
	return App{
		Config: cfg,
		Store:  st,
		Tokens: auth.NewTokenManager(cfg.JWTIssuer, cfg.JWTSecret, cfg.AccessTokenTTL),
		Redis:  redis,
	}
}
