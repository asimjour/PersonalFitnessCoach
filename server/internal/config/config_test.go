package config

import "testing"

func TestLoad(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		env     map[string]string
		wantErr bool
		check   func(t *testing.T, cfg Config)
	}{
		{
			name: "local defaults with dev auth",
			env: map[string]string{
				"DATABASE_URL":     "postgres://localhost/spotter",
				"SPOTTER_DEV_AUTH": "1",
			},
			check: func(t *testing.T, cfg Config) {
				if cfg.Port != "8080" || cfg.Env != EnvLocal || cfg.Version != "dev" || !cfg.DevAuth {
					t.Fatalf("unexpected config: %+v", cfg)
				}
				if cfg.PublicURL != "http://localhost:5173" {
					t.Fatalf("unexpected PublicURL: %q", cfg.PublicURL)
				}
				if cfg.GeminiModel != "gemini-3.8-flash" || cfg.GeminiLocation != "us" {
					t.Fatalf("unexpected Gemini defaults: model=%q location=%q", cfg.GeminiModel, cfg.GeminiLocation)
				}
			},
		},
		{
			name:    "missing database url",
			env:     map[string]string{"SPOTTER_DEV_AUTH": "1"},
			wantErr: true,
		},
		{
			name: "missing firebase project id when dev auth disabled",
			env: map[string]string{
				"DATABASE_URL": "postgres://localhost/spotter",
			},
			wantErr: true,
		},
		{
			name: "refuse dev auth in dev env",
			env: map[string]string{
				"DATABASE_URL":     "postgres://localhost/spotter",
				"SPOTTER_ENV":      "dev",
				"SPOTTER_DEV_AUTH": "1",
				"VIDEO_BUCKET":     "b",
				"TICK_SECRET":      "s",
			},
			wantErr: true,
		},
		{
			name: "refuse controllable clock in prod",
			env: map[string]string{
				"DATABASE_URL":               "postgres://localhost/spotter",
				"SPOTTER_ENV":                "prod",
				"FIREBASE_PROJECT_ID":        "proj",
				"VIDEO_BUCKET":               "b",
				"TICK_SECRET":                "s",
				"SPOTTER_CONTROLLABLE_CLOCK": "1",
			},
			wantErr: true,
		},
		{
			name: "dev requires video bucket and tick secret",
			env: map[string]string{
				"DATABASE_URL":        "postgres://localhost/spotter",
				"SPOTTER_ENV":         "dev",
				"FIREBASE_PROJECT_ID": "proj",
			},
			wantErr: true,
		},
		{
			name: "valid dev config with controllable clock",
			env: map[string]string{
				"DATABASE_URL":               "postgres://localhost/spotter",
				"SPOTTER_ENV":                "dev",
				"FIREBASE_PROJECT_ID":        "proj",
				"VIDEO_BUCKET":               "proj-videos",
				"TICK_SECRET":                "secret",
				"SPOTTER_CONTROLLABLE_CLOCK": "1",
				"SPOTTER_VERSION":            "abc1234",
			},
			check: func(t *testing.T, cfg Config) {
				if !cfg.ControllableClock || cfg.Version != "abc1234" {
					t.Fatalf("unexpected config: %+v", cfg)
				}
			},
		},
		{
			name: "invalid env name",
			env: map[string]string{
				"DATABASE_URL":     "postgres://localhost/spotter",
				"SPOTTER_ENV":      "staging",
				"SPOTTER_DEV_AUTH": "1",
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := Load(func(k string) (string, bool) {
				v, ok := tc.env[k]
				return v, ok
			})
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil (cfg=%+v)", cfg)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.check != nil {
				tc.check(t, cfg)
			}
		})
	}
}
