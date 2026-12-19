package config

import (
	"strings"
	"testing"
)

func mapEnv(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestParseServeDefaultsAndEnv(t *testing.T) {
	env := mapEnv(map[string]string{
		"GSC_CREDENTIALS_FILE": "/run/credentials/sa.json",
		"GSC_MCP_TOKEN_FILE":   "/run/credentials/token",
	})

	cfg, err := ParseServe(nil, env)
	if err != nil {
		t.Fatalf("ParseServe returned unexpected error: %v", err)
	}
	if cfg.ListenAddr != DefaultListenAddr {
		t.Errorf("ListenAddr = %q, want %q", cfg.ListenAddr, DefaultListenAddr)
	}
	if cfg.BaseURL != DefaultBaseURL {
		t.Errorf("BaseURL = %q, want %q", cfg.BaseURL, DefaultBaseURL)
	}
	if cfg.CredentialsFile != "/run/credentials/sa.json" {
		t.Errorf("CredentialsFile = %q", cfg.CredentialsFile)
	}
	if cfg.TokenFile != "/run/credentials/token" {
		t.Errorf("TokenFile = %q", cfg.TokenFile)
	}
}

func TestParseServeFlagsOverrideEnv(t *testing.T) {
	env := mapEnv(map[string]string{
		"GSC_MCP_LISTEN":       "127.0.0.1:9999",
		"GSC_CREDENTIALS_FILE": "/env/sa.json",
		"GSC_MCP_TOKEN_FILE":   "/env/token",
		"GSC_API_BASE_URL":     "https://env.example.com",
	})

	args := []string{
		"--listen", "127.0.0.1:8123",
		"--credentials-file", "/flag/sa.json",
		"--token-file", "/flag/token",
		"--base-url", "https://flag.example.com",
	}

	cfg, err := ParseServe(args, env)
	if err != nil {
		t.Fatalf("ParseServe returned unexpected error: %v", err)
	}
	if cfg.ListenAddr != "127.0.0.1:8123" {
		t.Errorf("ListenAddr = %q, want %q", cfg.ListenAddr, "127.0.0.1:8123")
	}
	if cfg.CredentialsFile != "/flag/sa.json" {
		t.Errorf("CredentialsFile = %q, want %q", cfg.CredentialsFile, "/flag/sa.json")
	}
	if cfg.TokenFile != "/flag/token" {
		t.Errorf("TokenFile = %q, want %q", cfg.TokenFile, "/flag/token")
	}
	if cfg.BaseURL != "https://flag.example.com" {
		t.Errorf("BaseURL = %q, want %q", cfg.BaseURL, "https://flag.example.com")
	}
}

func TestParseServeValidationErrors(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		env     map[string]string
		wantErr string
	}{
		{
			name:    "missing credentials file",
			env:     map[string]string{"GSC_MCP_TOKEN": "secret-token"},
			wantErr: "credentials file is required",
		},
		{
			name:    "missing bearer token",
			env:     map[string]string{"GSC_CREDENTIALS_FILE": "/sa.json"},
			wantErr: "bearer token is required",
		},
		{
			name: "both token file and env token",
			env: map[string]string{
				"GSC_CREDENTIALS_FILE": "/sa.json",
				"GSC_MCP_TOKEN_FILE":   "/token",
				"GSC_MCP_TOKEN":        "secret",
			},
			wantErr: "only one of",
		},
		{
			name: "whitespace-only env token",
			env: map[string]string{
				"GSC_CREDENTIALS_FILE": "/sa.json",
				"GSC_MCP_TOKEN":        "   \t  ",
			},
			wantErr: "token is empty",
		},
		{
			name: "multiline env token",
			env: map[string]string{
				"GSC_CREDENTIALS_FILE": "/sa.json",
				"GSC_MCP_TOKEN":        "line1\nline2",
			},
			wantErr: "line breaks",
		},
		{
			name: "invalid listen address",
			env: map[string]string{
				"GSC_MCP_LISTEN":       "127.0.0.1",
				"GSC_CREDENTIALS_FILE": "/sa.json",
				"GSC_MCP_TOKEN":        "secret",
			},
			wantErr: "invalid listen address",
		},
		{
			name: "invalid base URL scheme",
			env: map[string]string{
				"GSC_CREDENTIALS_FILE": "/sa.json",
				"GSC_MCP_TOKEN":        "secret",
				"GSC_API_BASE_URL":     "ftp://searchconsole.googleapis.com",
			},
			wantErr: "invalid base URL",
		},
		{
			name: "unexpected positional args",
			args: []string{"extra"},
			env: map[string]string{
				"GSC_CREDENTIALS_FILE": "/sa.json",
				"GSC_MCP_TOKEN":        "secret",
			},
			wantErr: "unexpected arguments",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseServe(tc.args, mapEnv(tc.env))
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}
