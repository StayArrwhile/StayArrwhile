package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("port: 7000\nurl_base: stay/\nlog_level: debug\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		env     map[string]string
		check   func(t *testing.T, c Config)
		wantErr bool
	}{
		{
			name: "file values apply",
			env:  map[string]string{"STAYARR_CONFIG": dir},
			check: func(t *testing.T, c Config) {
				if c.Port != 7000 || c.URLBase != "/stay" || c.LogLevel != "debug" {
					t.Errorf("got port=%d base=%q level=%q", c.Port, c.URLBase, c.LogLevel)
				}
				if len(c.FromEnv) != 0 {
					t.Errorf("FromEnv = %v, want empty", c.FromEnv)
				}
			},
		},
		{
			name: "env overrides file",
			env:  map[string]string{"STAYARR_CONFIG": dir, "STAYARR_PORT": "6262", "STAYARR_URL_BASE": ""},
			check: func(t *testing.T, c Config) {
				if c.Port != 6262 {
					t.Errorf("port = %d", c.Port)
				}
				if c.FromEnv["port"] != "STAYARR_PORT" {
					t.Errorf("FromEnv = %v", c.FromEnv)
				}
			},
		},
		{
			// The image says where the shipped indexer definitions are.
			name: "the shipped indexer definitions' folder",
			env:  map[string]string{"STAYARR_CONFIG": dir, "STAYARR_INDEXER_DEFINITIONS": "/usr/share/stayarrwhile/indexer-definitions"},
			check: func(t *testing.T, c Config) {
				if c.IndexerDefinitions != "/usr/share/stayarrwhile/indexer-definitions" || c.FromEnv["indexer_definitions"] != "STAYARR_INDEXER_DEFINITIONS" {
					t.Errorf("indexer definitions %q, from %v", c.IndexerDefinitions, c.FromEnv)
				}
			},
		},
		{
			name: "trusted proxies, commas or spaces between them",
			env:  map[string]string{"STAYARR_CONFIG": dir, "STAYARR_TRUSTED_PROXIES": " 172.18.0.5/16, 192.0.2.10  fd00::5 "},
			check: func(t *testing.T, c Config) {
				if got := strings.Join(c.TrustedProxies, " "); got != "172.18.0.0/16 192.0.2.10 fd00::5" || c.FromEnv["trusted_proxies"] != "STAYARR_TRUSTED_PROXIES" {
					t.Errorf("trusted proxies %q, from %v", got, c.FromEnv)
				}
			},
		},
		{
			name: "no trusted proxies: loopback only",
			env:  map[string]string{"STAYARR_CONFIG": dir, "STAYARR_TRUSTED_PROXIES": "  "},
			check: func(t *testing.T, c Config) {
				if c.TrustedProxies != nil || c.FromEnv["trusted_proxies"] != "" {
					t.Errorf("trusted proxies %q, from %v", c.TrustedProxies, c.FromEnv)
				}
			},
		},
		{
			name:    "trusted proxies refuse every address",
			env:     map[string]string{"STAYARR_CONFIG": dir, "STAYARR_TRUSTED_PROXIES": "172.18.0.0/16,0.0.0.0/0"},
			wantErr: true,
		},
		{
			name:    "trusted proxies refuse a name",
			env:     map[string]string{"STAYARR_CONFIG": dir, "STAYARR_TRUSTED_PROXIES": "traefik"},
			wantErr: true,
		},
		{
			name:    "bad port",
			env:     map[string]string{"STAYARR_CONFIG": dir, "STAYARR_PORT": "seventy"},
			wantErr: true,
		},
		{
			name:    "fake clock needs dev",
			env:     map[string]string{"STAYARR_CONFIG": dir, "STAYARR_FAKE_NOW": "2026-11-20T10:58:00Z"},
			wantErr: true,
		},
		{
			name: "dev mode switches to text logs and allows fake clock",
			env:  map[string]string{"STAYARR_CONFIG": dir, "STAYARR_DEV": "1", "STAYARR_FAKE_NOW": "2026-11-20T10:58:00Z"},
			check: func(t *testing.T, c Config) {
				if !c.Dev || c.LogFormat != "text" || c.FakeNow.IsZero() {
					t.Errorf("dev=%v format=%q fake=%v", c.Dev, c.LogFormat, c.FakeNow)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Load(envMap(tt.env))
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.check != nil {
				tt.check(t, c)
			}
		})
	}
}

func TestResolveTimeZone(t *testing.T) {
	name, loc, err := resolveTimeZone("Europe/London", "/nonexistent")
	if err != nil || name != "Europe/London" || loc.String() != "Europe/London" {
		t.Fatalf("TZ: %q %v %v", name, loc, err)
	}
	if _, _, err := resolveTimeZone("Mars/Olympus", "/nonexistent"); err == nil {
		t.Fatal("bad TZ accepted")
	}
	if name, _, err := resolveTimeZone("", "/nonexistent"); err != nil || name != "UTC" {
		t.Fatalf("fallback: %q %v", name, err)
	}
}
