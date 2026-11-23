package config

import "testing"

func validProd() *Config {
	return &Config{
		Port:          "8080",
		AppEnv:        "production",
		JWTSecret:     "a-long-random-secret-with-more-than-32-chars!",
		AdminUsername: "ops",
		AdminPassword: "a-unique-admin-password",
		DatabaseURL:   "postgres://x",
	}
}

func TestProductionAcceptsRealSecrets(t *testing.T) {
	if err := validProd().Validate(); err != nil {
		t.Fatalf("expected valid config, got %v", err)
	}
}

func TestProductionRejectsPlaceholdersAndWeakSecrets(t *testing.T) {
	cases := map[string]func(*Config){
		"default jwt secret":  func(c *Config) { c.JWTSecret = devJWTSecret },
		"example jwt secret":  func(c *Config) { c.JWTSecret = "change-me-to-a-long-random-string" },
		"short jwt secret":    func(c *Config) { c.JWTSecret = "short" },
		"empty jwt secret":    func(c *Config) { c.JWTSecret = "" },
		"default admin pass":  func(c *Config) { c.AdminPassword = devAdminPassword },
		"example admin pass":  func(c *Config) { c.AdminPassword = "change-me-admin-password" },
		"short admin pass":    func(c *Config) { c.AdminPassword = "abc" },
		"empty admin user":    func(c *Config) { c.AdminUsername = " " },
		"empty database url":  func(c *Config) { c.DatabaseURL = "" },
		"empty port":          func(c *Config) { c.Port = "" },
		"capitalised unknown": func(c *Config) { c.AppEnv = "Staging"; c.JWTSecret = devJWTSecret },
	}
	for name, mutate := range cases {
		c := validProd()
		mutate(c)
		if err := c.Validate(); err == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}

func TestOnlyExplicitDevelopmentAllowsDefaults(t *testing.T) {
	for _, env := range []string{"development", "dev", "DEVELOPMENT"} {
		c := &Config{Port: "8080", AppEnv: env, JWTSecret: devJWTSecret, AdminUsername: "admin", AdminPassword: devAdminPassword, DatabaseURL: "postgres://x"}
		if err := c.Validate(); err != nil {
			t.Errorf("APP_ENV=%s should allow defaults: %v", env, err)
		}
		if c.IsProduction() {
			t.Errorf("APP_ENV=%s must not count as production", env)
		}
	}
	for _, env := range []string{"", "prod", "Production", "staging"} {
		c := &Config{AppEnv: env}
		if !c.IsProduction() {
			t.Errorf("APP_ENV=%q must be treated as production (fail closed)", env)
		}
	}
}

func TestLoadDefaultsFailClosed(t *testing.T) {
	t.Setenv("APP_ENV", "")
	t.Setenv("JWT_SECRET", "")
	t.Setenv("ADMIN_PASSWORD", "")
	c := Load()
	if err := c.Validate(); err == nil {
		t.Fatal("running with no configuration at all must not validate")
	}
}

func TestNumericEnvFallsBackOnGarbage(t *testing.T) {
	t.Setenv("ROUTE_MAX_SNAP_KM", "abc")
	t.Setenv("ROUTE_SPEED_KMH", "-5")
	c := Load()
	if c.MaxSnapKM != 3 || c.RouteSpeedKMH != 30 {
		t.Fatalf("expected defaults, got %v %v", c.MaxSnapKM, c.RouteSpeedKMH)
	}
}
