// Package config loads and validates configuration for gsc-mcp.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
)

const (
	// DefaultListenAddr is the default loopback address for the HTTP server.
	DefaultListenAddr = "127.0.0.1:7825"

	// DefaultBaseURL is the official Google Search Console API root URL.
	DefaultBaseURL = "https://searchconsole.googleapis.com"
)

// Version is set at build time via -ldflags.
var Version = "dev"

// Config holds runtime configuration for the MCP HTTP server.
type Config struct {
	ListenAddr      string
	CredentialsFile string
	TokenFile       string
	Token           string
	BaseURL         string
}

// ParseServe parses CLI flags and environment variables for the server command.
// CLI flags take precedence over environment variables.
func ParseServe(args []string, getenv func(string) string) (Config, error) {
	if getenv == nil {
		getenv = os.Getenv
	}

	cfg := Config{
		ListenAddr:      firstNonEmpty(getenv("GSC_MCP_LISTEN"), DefaultListenAddr),
		CredentialsFile: strings.TrimSpace(getenv("GSC_CREDENTIALS_FILE")),
		TokenFile:       strings.TrimSpace(getenv("GSC_MCP_TOKEN_FILE")),
		Token:           getenv("GSC_MCP_TOKEN"),
		BaseURL:         firstNonEmpty(getenv("GSC_API_BASE_URL"), DefaultBaseURL),
	}

	fs := flag.NewFlagSet("gsc-mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&cfg.ListenAddr, "listen", cfg.ListenAddr, "HTTP listen address (env: GSC_MCP_LISTEN)")
	fs.StringVar(&cfg.CredentialsFile, "credentials-file", cfg.CredentialsFile, "Path to Google credentials JSON (env: GSC_CREDENTIALS_FILE)")
	fs.StringVar(&cfg.TokenFile, "token-file", cfg.TokenFile, "Path to MCP bearer token file (env: GSC_MCP_TOKEN_FILE)")
	fs.StringVar(&cfg.BaseURL, "base-url", cfg.BaseURL, "Google Search Console API base URL (env: GSC_API_BASE_URL)")

	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}
	if fs.NArg() > 0 {
		return Config{}, fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}

	cfg.ListenAddr = strings.TrimSpace(cfg.ListenAddr)
	cfg.CredentialsFile = strings.TrimSpace(cfg.CredentialsFile)
	cfg.TokenFile = strings.TrimSpace(cfg.TokenFile)
	cfg.BaseURL = strings.TrimSpace(cfg.BaseURL)

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate checks that Config is complete and well-formed.
func (c Config) Validate() error {
	host, port, err := net.SplitHostPort(c.ListenAddr)
	if err != nil || port == "" {
		return fmt.Errorf("invalid listen address %q: expected host:port", c.ListenAddr)
	}
	if strings.ContainsAny(host, " \t\r\n") {
		return fmt.Errorf("invalid listen address %q", c.ListenAddr)
	}

	if c.CredentialsFile == "" {
		return errors.New("credentials file is required (--credentials-file or GSC_CREDENTIALS_FILE)")
	}

	hasTokenFile := c.TokenFile != ""
	hasToken := c.Token != ""
	switch {
	case !hasTokenFile && !hasToken:
		return errors.New("MCP bearer token is required (--token-file, GSC_MCP_TOKEN_FILE, or GSC_MCP_TOKEN)")
	case hasTokenFile && hasToken:
		return errors.New("configure only one of --token-file/GSC_MCP_TOKEN_FILE or GSC_MCP_TOKEN")
	case hasToken:
		if _, err := NormalizeToken(c.Token); err != nil {
			return fmt.Errorf("invalid GSC_MCP_TOKEN: %w", err)
		}
	}

	u, err := url.Parse(c.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("invalid base URL %q: must be an http or https URL", c.BaseURL)
	}

	return nil
}

// NormalizeToken trims leading/trailing whitespace and rejects empty or multi-line tokens.
func NormalizeToken(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("token is empty")
	}
	if strings.ContainsAny(trimmed, "\r\n") {
		return "", errors.New("token must not contain line breaks")
	}
	return trimmed, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
