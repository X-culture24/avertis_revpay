// Package config reads settings from the environment (as the Django app read
// them through python-decouple), with the same defaults where they were safe.
package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr          string
	DatabaseURL   string
	SecretKey     string // JWT signing key
	EncryptionKey string // Fernet key for device CMC keys
	Debug         bool
	AccessTTL     time.Duration
	RefreshTTL    time.Duration

	KRAEnvironment string // sandbox | production
	KRASandboxURL  string
	KRAProdURL     string
	KRATimeout     time.Duration
	KRAUseMock     bool

	// KRAAPI picks KRA's interface: "classic" (etims-api, OSCU spec v2.0)
	// or "gateway" (sbx.kra.go.ke/etims-oscu/api/v1 with an OAuth token,
	// as KRA's integrator sandbox uses). Default: gateway when a consumer
	// key is set.
	KRAAPI            string
	KRAGatewayURL     string
	KRATokenURL       string
	KRAConsumerKey    string
	KRAConsumerSecret string
	KRAAppID          string // apigee_app_id header, when KRA issued one

	CORSOrigins []string
}

func Load() (Config, error) {
	c := Config{
		Addr:              env("ADDR", ":8000"),
		DatabaseURL:       env("DATABASE_URL", "postgres://localhost:5432/revpay?sslmode=disable"),
		SecretKey:         os.Getenv("SECRET_KEY"),
		EncryptionKey:     os.Getenv("ENCRYPTION_KEY"),
		Debug:             envBool("DEBUG", false),
		AccessTTL:         60 * time.Minute,
		RefreshTTL:        7 * 24 * time.Hour,
		KRAEnvironment:    env("KRA_ENVIRONMENT", "sandbox"),
		KRASandboxURL:     env("KRA_SANDBOX_BASE_URL", "https://etims-api-sbx.kra.go.ke"),
		KRAProdURL:        env("KRA_PROD_BASE_URL", "https://etims-api.kra.go.ke"),
		KRATimeout:        time.Duration(envInt("KRA_TIMEOUT", 30)) * time.Second,
		KRAUseMock:        envBool("KRA_USE_MOCK", true),
		KRAConsumerKey:    os.Getenv("KRA_CONSUMER_KEY"),
		KRAConsumerSecret: os.Getenv("KRA_CONSUMER_SECRET"),
		KRAAppID:          os.Getenv("KRA_APIGEE_APP_ID"),
		CORSOrigins:       strings.Split(env("CORS_ORIGINS", "*"), ","),
	}
	c.KRAAPI = env("KRA_API", map[bool]string{true: "gateway", false: "classic"}[c.KRAConsumerKey != ""])
	if c.KRAAPI != "classic" && c.KRAAPI != "gateway" {
		return c, errors.New("KRA_API must be classic or gateway")
	}
	sbx := c.KRAEnvironment != "production"
	c.KRAGatewayURL = env("KRA_GATEWAY_URL", map[bool]string{true: "https://sbx.kra.go.ke/etims-oscu/api/v1", false: ""}[sbx])
	c.KRATokenURL = env("KRA_TOKEN_URL", map[bool]string{true: "https://sbx.kra.go.ke/v1/token/generate", false: ""}[sbx])
	if c.KRAAPI == "gateway" && !c.KRAUseMock {
		switch {
		case c.KRAConsumerKey == "" || c.KRAConsumerSecret == "":
			return c, errors.New("KRA_API=gateway needs KRA_CONSUMER_KEY and KRA_CONSUMER_SECRET")
		case c.KRAGatewayURL == "" || c.KRATokenURL == "":
			return c, errors.New("KRA_API=gateway in production needs KRA_GATEWAY_URL and KRA_TOKEN_URL")
		}
	}
	if c.SecretKey == "" {
		if !c.Debug {
			return c, errors.New("SECRET_KEY is required (set DEBUG=true to use a development key)")
		}
		c.SecretKey = "dev-insecure-secret-change-me"
	}
	if c.EncryptionKey == "" {
		if !c.Debug {
			return c, errors.New("ENCRYPTION_KEY is required: a Fernet key (32 url-safe base64 bytes)")
		}
		// Development only: the key the Django settings defaulted to, so
		// CMC keys encrypted by a development Django install still decrypt.
		c.EncryptionKey = "IcBAMfaCjiVrVuGCZ07aC4bRN0Rb0Nu1dBUz9mEL6uI="
	}
	return c, nil
}

// KRABaseURL is the eTIMS API for the configured environment and interface.
func (c Config) KRABaseURL() string {
	if c.KRAAPI == "gateway" {
		return c.KRAGatewayURL
	}
	if c.KRAEnvironment == "production" {
		return c.KRAProdURL
	}
	return c.KRASandboxURL
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envBool(k string, def bool) bool {
	if v, err := strconv.ParseBool(os.Getenv(k)); err == nil {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil {
		return v
	}
	return def
}
