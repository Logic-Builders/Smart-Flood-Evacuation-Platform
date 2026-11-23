package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

const (
	devJWTSecret     = "dev-secret-change-in-production"
	devAdminPassword = "admin123"
	minSecretLength  = 32
	minPasswordLen   = 8
)

type Config struct {
	Port          string
	AppEnv        string
	JWTSecret     string
	CORSOrigin    string
	AdminUsername string
	AdminPassword string
	DatabaseURL   string
	// FloodHubAPIKey enables the Google Flood Hub auto-prediction poller when
	// set. Leave empty to keep flood zones manual-only (default/current
	// behavior) — see internal/application/floodhub/poller.go.
	FloodHubAPIKey string

	// MaxSnapKM is how far a requested route point may be from the nearest
	// known road before the request is rejected as outside the covered area.
	MaxSnapKM float64
	// RouteSpeedKMH is the assumed average evacuation speed used for the ETA.
	RouteSpeedKMH float64
	// AutoMigrate applies pending database migrations when the API starts (default
	// true). Set AUTO_MIGRATE=false to run them only with `api migrate`.
	AutoMigrate bool
	// TrustedProxies lists the proxies (IPs/CIDRs) whose X-Forwarded-For header
	// is believed when working out a client's IP (used for rate limiting). The
	// default covers loopback and private networks, which is where a reverse
	// proxy such as the dashboard's nginx container lives.
	TrustedProxies []string
}

func Load() *Config {
	return &Config{
		// Unset APP_ENV means production: the strict checks in Validate apply
		// unless a developer explicitly opts in with APP_ENV=development.
		Port:           getEnv("PORT", "8080"),
		AppEnv:         getEnv("APP_ENV", "production"),
		JWTSecret:      getEnv("JWT_SECRET", devJWTSecret),
		CORSOrigin:     getEnv("CORS_ORIGIN", "*"),
		AdminUsername:  getEnv("ADMIN_USERNAME", "admin"),
		AdminPassword:  getEnv("ADMIN_PASSWORD", devAdminPassword),
		DatabaseURL:    getEnv("DATABASE_URL", "postgres://postgres:password@localhost:5432/flood_evacuation?sslmode=disable"),
		FloodHubAPIKey: getEnv("GOOGLE_FLOOD_HUB_API_KEY", ""),
		MaxSnapKM:      getEnvFloat("ROUTE_MAX_SNAP_KM", 3),
		RouteSpeedKMH:  getEnvFloat("ROUTE_SPEED_KMH", 30),
		AutoMigrate:    getEnvBool("AUTO_MIGRATE", true),
		TrustedProxies: splitList(getEnv("TRUSTED_PROXIES", "127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16")),
	}
}

func getEnvBool(key string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return fallback
}

func splitList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func getEnv(key, fallback string) string {
	if val := strings.TrimSpace(os.Getenv(key)); val != "" {
		return val
	}
	return fallback
}

func getEnvFloat(key string, fallback float64) float64 {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v <= 0 {
		return fallback
	}
	return v
}

// IsDevelopment is true only when APP_ENV is explicitly development/dev.
func (c *Config) IsDevelopment() bool {
	env := strings.ToLower(strings.TrimSpace(c.AppEnv))
	return env == "development" || env == "dev"
}

// IsProduction is true for every environment that is not explicitly development.
func (c *Config) IsProduction() bool {
	return !c.IsDevelopment()
}

// isPlaceholder reports values copied from .env.example or the built-in
// development defaults, which must never protect a real deployment.
func isPlaceholder(v string) bool {
	l := strings.ToLower(strings.TrimSpace(v))
	return l == "" ||
		l == devJWTSecret ||
		l == devAdminPassword ||
		l == "password" ||
		strings.Contains(l, "change-me") ||
		strings.Contains(l, "changeme")
}

func (c *Config) Validate() error {
	if strings.TrimSpace(c.Port) == "" {
		return fmt.Errorf("PORT must not be empty")
	}
	if strings.TrimSpace(c.DatabaseURL) == "" {
		return fmt.Errorf("DATABASE_URL must not be empty")
	}
	if strings.TrimSpace(c.AdminUsername) == "" {
		return fmt.Errorf("ADMIN_USERNAME must not be empty")
	}
	if c.IsDevelopment() {
		return nil // developers may use the built-in defaults locally
	}
	if isPlaceholder(c.JWTSecret) || len(c.JWTSecret) < minSecretLength {
		return fmt.Errorf("JWT_SECRET must be a unique secret of at least %d characters (set APP_ENV=development to use the built-in dev defaults locally)", minSecretLength)
	}
	if isPlaceholder(c.AdminPassword) || len(c.AdminPassword) < minPasswordLen {
		return fmt.Errorf("ADMIN_PASSWORD must be a unique secret of at least %d characters (set APP_ENV=development to use the built-in dev defaults locally)", minPasswordLen)
	}
	return nil
}
