package config

import (
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	AppEnv   string
	HTTPAddr string

	PublicBaseURL string
	DatabaseURL   string

	RedisAddr     string
	RedisPassword string
	RedisDB       int

	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
	JWTIssuer       string
	JWTSecret       string

	UploadRoot                  string
	ExportRoot                  string
	MaxAssignmentAttachmentSize int64
	MaxSupportingFileSize       int64
	RetentionDays               int
	PasswordlessDevMode         bool
}

func Load() (Config, error) {
	_ = godotenv.Load()

	redisDB, _ := strconv.Atoi(env("REDIS_DB", "0"))
	retentionDays, _ := strconv.Atoi(env("RETENTION_DAYS", "365"))
	assignmentLimit, _ := strconv.ParseInt(env("MAX_ASSIGNMENT_ATTACHMENT_BYTES", "10485760"), 10, 64)
	supportingLimit, _ := strconv.ParseInt(env("MAX_SUPPORTING_FILE_BYTES", "26214400"), 10, 64)
	accessTTL, err := time.ParseDuration(env("ACCESS_TOKEN_TTL", "15m"))
	if err != nil {
		return Config{}, err
	}
	refreshTTL, err := time.ParseDuration(env("REFRESH_TOKEN_TTL", "336h"))
	if err != nil {
		return Config{}, err
	}

	return Config{
		AppEnv:                      env("APP_ENV", "local"),
		HTTPAddr:                    env("HTTP_ADDR", ":8080"),
		PublicBaseURL:               env("PUBLIC_BASE_URL", "http://localhost:8080"),
		DatabaseURL:                 env("DATABASE_URL", ""),
		RedisAddr:                   env("REDIS_ADDR", "localhost:6379"),
		RedisPassword:               env("REDIS_PASSWORD", ""),
		RedisDB:                     redisDB,
		AccessTokenTTL:              accessTTL,
		RefreshTokenTTL:             refreshTTL,
		JWTIssuer:                   env("JWT_ISSUER", "drafttrace-local"),
		JWTSecret:                   env("JWT_SECRET", "change-me-in-production"),
		UploadRoot:                  env("UPLOAD_ROOT", "var/uploads"),
		ExportRoot:                  env("EXPORT_ROOT", "var/exports"),
		MaxAssignmentAttachmentSize: assignmentLimit,
		MaxSupportingFileSize:       supportingLimit,
		RetentionDays:               retentionDays,
		PasswordlessDevMode:         envBool("PASSWORDLESS_DEV_MODE", true),
	}, nil
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}
