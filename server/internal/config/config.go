package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Environment names allowed for SPOTTER_ENV (docs/spec/02-architecture.md §2.5).
const (
	EnvLocal = "local"
	EnvTest  = "test"
	EnvDev   = "dev"
	EnvProd  = "prod"
)

// Config holds all server configuration loaded from environment variables.
type Config struct {
	Port                        string
	DatabaseURL                 string
	Env                         string
	Version                     string
	FirebaseProjectID           string
	DevAuth                     bool
	ControllableClock           bool
	VideoBucket                 string
	TickSecret                  string
	PublicURL                   string
	AdminEmails                 []string
	GeminiEnabled               bool
	GeminiProject               string
	GeminiModel                 string
	GeminiLocation              string
	AIMaxOpenProposals          int
	AIMaxDailyProposalsPerCoach int
}

// LoadFromEnv loads and validates server configuration from process environment variables.
func LoadFromEnv() (Config, error) {
	return Load(os.LookupEnv)
}

// Load reads and validates server configuration using lookup.
func Load(lookup func(string) (string, bool)) (Config, error) {
	get := func(key, fallback string) string {
		if v, ok := lookup(key); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		return fallback
	}
	getBool := func(key string) (bool, error) {
		v, ok := lookup(key)
		if !ok || strings.TrimSpace(v) == "" {
			return false, nil
		}
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			return false, fmt.Errorf("invalid boolean for %s: %w", key, err)
		}
		return b, nil
	}

	devAuth, err := getBool("SPOTTER_DEV_AUTH")
	if err != nil {
		return Config{}, err
	}
	controllableClock, err := getBool("SPOTTER_CONTROLLABLE_CLOCK")
	if err != nil {
		return Config{}, err
	}
	geminiEnabled, err := getBool("GEMINI_ENABLED")
	if err != nil {
		return Config{}, err
	}
	getInt := func(key string, fallback int) (int, error) {
		v, ok := lookup(key)
		if !ok || strings.TrimSpace(v) == "" {
			return fallback, nil
		}
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || n < 1 {
			return 0, fmt.Errorf("invalid positive integer for %s: %q", key, v)
		}
		return n, nil
	}
	maxOpenProposals, err := getInt("AI_MAX_OPEN_PROPOSALS", 3)
	if err != nil {
		return Config{}, err
	}
	maxDailyProposals, err := getInt("AI_MAX_DAILY_PROPOSALS_PER_COACH", 50)
	if err != nil {
		return Config{}, err
	}

	firebaseProject := get("FIREBASE_PROJECT_ID", "")
	geminiProject := get("GEMINI_PROJECT", "")
	if geminiProject == "" {
		geminiProject = get("GOOGLE_CLOUD_PROJECT", firebaseProject)
	}

	cfg := Config{
		Port:                        get("PORT", "8080"),
		DatabaseURL:                 get("DATABASE_URL", ""),
		Env:                         get("SPOTTER_ENV", EnvLocal),
		Version:                     get("SPOTTER_VERSION", "dev"),
		FirebaseProjectID:           firebaseProject,
		DevAuth:                     devAuth,
		ControllableClock:           controllableClock,
		VideoBucket:                 get("VIDEO_BUCKET", ""),
		TickSecret:                  get("TICK_SECRET", ""),
		PublicURL:                   get("PUBLIC_URL", "http://localhost:5173"),
		AdminEmails:                 splitCSV(get("SPOTTER_ADMIN_EMAILS", "")),
		GeminiEnabled:               geminiEnabled,
		GeminiProject:               geminiProject,
		GeminiModel:                 get("GEMINI_MODEL", "gemini-2.5-flash"),
		GeminiLocation:              get("GEMINI_LOCATION", "global"),
		AIMaxOpenProposals:          maxOpenProposals,
		AIMaxDailyProposalsPerCoach: maxDailyProposals,
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func splitCSV(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// Validate enforces environment safety constraints from docs/spec/02-architecture.md §2.4-2.5.
func (c Config) Validate() error {
	switch c.Env {
	case EnvLocal, EnvTest, EnvDev, EnvProd:
	default:
		return fmt.Errorf("invalid SPOTTER_ENV %q: must be local, test, dev, or prod", c.Env)
	}

	if c.DatabaseURL == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}

	if c.DevAuth && c.Env != EnvLocal && c.Env != EnvTest {
		return fmt.Errorf("SPOTTER_DEV_AUTH cannot be enabled when SPOTTER_ENV=%s", c.Env)
	}

	if c.ControllableClock && c.Env == EnvProd {
		return fmt.Errorf("SPOTTER_CONTROLLABLE_CLOCK cannot be enabled in prod")
	}

	if !c.DevAuth && c.FirebaseProjectID == "" {
		return fmt.Errorf("FIREBASE_PROJECT_ID is required unless SPOTTER_DEV_AUTH is enabled")
	}

	if c.Env == EnvDev || c.Env == EnvProd {
		if c.VideoBucket == "" {
			return fmt.Errorf("VIDEO_BUCKET is required when SPOTTER_ENV=%s", c.Env)
		}
		if c.TickSecret == "" {
			return fmt.Errorf("TICK_SECRET is required when SPOTTER_ENV=%s", c.Env)
		}
	}

	if c.GeminiEnabled && c.GeminiProject == "" {
		return fmt.Errorf("GEMINI_PROJECT (or FIREBASE_PROJECT_ID / GOOGLE_CLOUD_PROJECT) is required when GEMINI_ENABLED is true")
	}

	return nil
}
