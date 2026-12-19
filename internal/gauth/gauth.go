// Package gauth loads Google Search Console credentials and implements the
// interactive OAuth 2.0 PKCE login helper for read-only Search Console access.
package gauth

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

// ScopeReadOnly is the hardcoded read-only Google Search Console OAuth scope.
const ScopeReadOnly = "https://www.googleapis.com/auth/webmasters.readonly"

type credentialEnvelope struct {
	Type string `json:"type"`
}

// AuthorizedUserCredentials matches Google's standard authorized_user JSON format.
type AuthorizedUserCredentials struct {
	Type         string `json:"type"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RefreshToken string `json:"refresh_token"`
	TokenURL     string `json:"token_uri,omitempty"`
}

// LoadTokenSource reads a Google credentials JSON file and returns a read-only
// oauth2.TokenSource. Both "service_account" and "authorized_user" JSON files
// are supported.
func LoadTokenSource(ctx context.Context, path string) (oauth2.TokenSource, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read Google credentials: %w", err)
	}
	return TokenSourceFromJSON(ctx, data)
}

// TokenSourceFromJSON parses Google credentials JSON bytes and returns a
// read-only oauth2.TokenSource.
func TokenSourceFromJSON(ctx context.Context, data []byte) (oauth2.TokenSource, error) {
	var env credentialEnvelope
	if err := json.Unmarshal(data, &env); err != nil {
		return nil, fmt.Errorf("parse Google credentials JSON: %w", err)
	}

	switch env.Type {
	case "service_account":
		jwtCfg, err := google.JWTConfigFromJSON(data, ScopeReadOnly)
		if err != nil {
			return nil, fmt.Errorf("parse service_account credentials: %w", err)
		}
		return jwtCfg.TokenSource(ctx), nil

	case "authorized_user":
		var creds AuthorizedUserCredentials
		if err := json.Unmarshal(data, &creds); err != nil {
			return nil, fmt.Errorf("parse authorized_user credentials: %w", err)
		}
		if strings.TrimSpace(creds.ClientID) == "" {
			return nil, errors.New("authorized_user credentials missing client_id")
		}
		if strings.TrimSpace(creds.ClientSecret) == "" {
			return nil, errors.New("authorized_user credentials missing client_secret")
		}
		if strings.TrimSpace(creds.RefreshToken) == "" {
			return nil, errors.New("authorized_user credentials missing refresh_token")
		}
		endpoint := google.Endpoint
		if strings.TrimSpace(creds.TokenURL) != "" {
			endpoint.TokenURL = strings.TrimSpace(creds.TokenURL)
		}
		cfg := &oauth2.Config{
			ClientID:     creds.ClientID,
			ClientSecret: creds.ClientSecret,
			Endpoint:     endpoint,
			Scopes:       []string{ScopeReadOnly},
		}
		return cfg.TokenSource(ctx, &oauth2.Token{
			RefreshToken: creds.RefreshToken,
		}), nil

	default:
		return nil, fmt.Errorf(
			"unsupported Google credential type %q (expected \"service_account\" or \"authorized_user\"; run \"gsc-mcp login\" to create OAuth credentials)",
			env.Type,
		)
	}
}

// OAuthClient holds OAuth 2.0 client credentials downloaded from Google Cloud Console.
type OAuthClient struct {
	ClientID     string
	ClientSecret string
	AuthURL      string
	TokenURL     string
}

type oauthClientFile struct {
	Installed *oauthClientEntry `json:"installed"`
	Web       *oauthClientEntry `json:"web"`
	// Allow flat format too.
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	AuthURL      string `json:"auth_uri"`
	TokenURL     string `json:"token_uri"`
}

type oauthClientEntry struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	AuthURL      string `json:"auth_uri"`
	TokenURL     string `json:"token_uri"`
}

// LoadOAuthClient reads a Google OAuth 2.0 client JSON file ("installed", "web",
// or flat format).
func LoadOAuthClient(path string) (OAuthClient, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return OAuthClient{}, fmt.Errorf("read OAuth client file: %w", err)
	}
	return ParseOAuthClientJSON(data)
}

// ParseOAuthClientJSON parses Google OAuth 2.0 client JSON bytes.
func ParseOAuthClientJSON(data []byte) (OAuthClient, error) {
	var raw oauthClientFile
	if err := json.Unmarshal(data, &raw); err != nil {
		return OAuthClient{}, fmt.Errorf("parse OAuth client JSON: %w", err)
	}

	var entry oauthClientEntry
	switch {
	case raw.Installed != nil:
		entry = *raw.Installed
	case raw.Web != nil:
		entry = *raw.Web
	default:
		entry = oauthClientEntry{
			ClientID:     raw.ClientID,
			ClientSecret: raw.ClientSecret,
			AuthURL:      raw.AuthURL,
			TokenURL:     raw.TokenURL,
		}
	}

	if strings.TrimSpace(entry.ClientID) == "" {
		return OAuthClient{}, errors.New("OAuth client JSON missing client_id")
	}
	if strings.TrimSpace(entry.ClientSecret) == "" {
		return OAuthClient{}, errors.New("OAuth client JSON missing client_secret")
	}
	if strings.TrimSpace(entry.AuthURL) == "" {
		entry.AuthURL = google.Endpoint.AuthURL
	}
	if strings.TrimSpace(entry.TokenURL) == "" {
		entry.TokenURL = google.Endpoint.TokenURL
	}

	return OAuthClient{
		ClientID:     strings.TrimSpace(entry.ClientID),
		ClientSecret: strings.TrimSpace(entry.ClientSecret),
		AuthURL:      strings.TrimSpace(entry.AuthURL),
		TokenURL:     strings.TrimSpace(entry.TokenURL),
	}, nil
}

// LoginOptions configures the interactive OAuth 2.0 PKCE login flow.
type LoginOptions struct {
	Client       OAuthClient
	OutFile      string
	CallbackPort int
	NoListener   bool
	Stdin        io.Reader
	Stdout       io.Writer
}

// Login performs a read-only OAuth 2.0 Authorization Code + PKCE flow against
// Google and writes an authorized_user credentials JSON file with mode 0600.
//
// It supports both a local loopback HTTP callback and pasting the full
// redirect URL from a remote browser (for headless SSH sessions).
func Login(ctx context.Context, opts LoginOptions) error {
	if strings.TrimSpace(opts.Client.ClientID) == "" || strings.TrimSpace(opts.Client.ClientSecret) == "" {
		return errors.New("OAuth client_id and client_secret are required")
	}
	if strings.TrimSpace(opts.OutFile) == "" {
		return errors.New("output credentials file path is required")
	}
	if opts.CallbackPort < 0 || opts.CallbackPort > 65535 {
		return fmt.Errorf("invalid callback port %d", opts.CallbackPort)
	}
	if opts.Stdin == nil {
		opts.Stdin = os.Stdin
	}
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}

	state, err := randomURLSafe(32)
	if err != nil {
		return fmt.Errorf("generate OAuth state: %w", err)
	}
	verifier := oauth2.GenerateVerifier()

	callbackPort := opts.CallbackPort
	callbackCh := make(chan callbackResult, 1)

	if !opts.NoListener {
		ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", callbackPort))
		if err != nil {
			return fmt.Errorf("listen for OAuth callback: %w", err)
		}
		tcpAddr, ok := ln.Addr().(*net.TCPAddr)
		if !ok {
			_ = ln.Close()
			return errors.New("unexpected callback listener address type")
		}
		callbackPort = tcpAddr.Port

		srv := &http.Server{
			ReadHeaderTimeout: 5 * time.Second,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/callback" {
					http.NotFound(w, r)
					return
				}
				code, err := extractCallbackCode(r.URL, state)
				if err != nil {
					http.Error(w, "Authorization failed: "+err.Error(), http.StatusBadRequest)
					select {
					case callbackCh <- callbackResult{err: err}:
					default:
					}
					return
				}
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				_, _ = io.WriteString(w, "Authorization complete. You may close this tab and return to your terminal.\n")
				select {
				case callbackCh <- callbackResult{code: code}:
				default:
				}
			}),
		}
		go func() {
			_ = srv.Serve(ln)
		}()
		defer func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = srv.Shutdown(shutdownCtx)
		}()
	} else if callbackPort == 0 {
		callbackPort = 8766
	}

	authURL := opts.Client.AuthURL
	if authURL == "" {
		authURL = google.Endpoint.AuthURL
	}
	tokenURL := opts.Client.TokenURL
	if tokenURL == "" {
		tokenURL = google.Endpoint.TokenURL
	}

	oauthCfg := &oauth2.Config{
		ClientID:     opts.Client.ClientID,
		ClientSecret: opts.Client.ClientSecret,
		Endpoint: oauth2.Endpoint{
			AuthURL:  authURL,
			TokenURL: tokenURL,
		},
		RedirectURL: fmt.Sprintf("http://127.0.0.1:%d/callback", callbackPort),
		Scopes:      []string{ScopeReadOnly},
	}

	consentURL := oauthCfg.AuthCodeURL(
		state,
		oauth2.AccessTypeOffline,
		oauth2.ApprovalForce,
		oauth2.S256ChallengeOption(verifier),
	)

	_, _ = fmt.Fprintf(opts.Stdout, "Open the following URL in your browser to authorize read-only Search Console access:\n\n%s\n\n", consentURL)
	if opts.NoListener {
		_, _ = fmt.Fprint(opts.Stdout, "After approving consent, paste the full redirect URL from your browser address bar and press Enter:\n> ")
	} else {
		_, _ = fmt.Fprintf(opts.Stdout, "Waiting for callback on %s (or paste the full redirect URL here if running over SSH):\n> ", oauthCfg.RedirectURL)
	}

	pasteCh := make(chan callbackResult, 1)
	go func() {
		scanner := bufio.NewScanner(opts.Stdin)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			u, err := url.Parse(line)
			if err != nil || u.RawQuery == "" {
				pasteCh <- callbackResult{err: errors.New("invalid redirect URL; paste the full http://127.0.0.1:.../callback?... URL")}
				return
			}
			code, err := extractCallbackCode(u, state)
			pasteCh <- callbackResult{code: code, err: err}
			return
		}
		if err := scanner.Err(); err != nil {
			pasteCh <- callbackResult{err: fmt.Errorf("read redirect URL: %w", err)}
			return
		}
		if opts.NoListener {
			pasteCh <- callbackResult{err: errors.New("EOF waiting for redirect URL")}
		}
	}()

	var code string
	select {
	case <-ctx.Done():
		return ctx.Err()
	case res := <-callbackCh:
		if res.err != nil {
			return res.err
		}
		code = res.code
	case res := <-pasteCh:
		if res.err != nil {
			return res.err
		}
		code = res.code
	}

	tok, err := oauthCfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return fmt.Errorf("exchange authorization code: %w", err)
	}
	if strings.TrimSpace(tok.RefreshToken) == "" {
		return errors.New("oauth token response missing refresh token; revoke existing app access in your Google Account and retry")
	}

	creds := AuthorizedUserCredentials{
		Type:         "authorized_user",
		ClientID:     opts.Client.ClientID,
		ClientSecret: opts.Client.ClientSecret,
		RefreshToken: tok.RefreshToken,
	}
	if tokenURL != google.Endpoint.TokenURL {
		creds.TokenURL = tokenURL
	}

	encoded, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal credentials: %w", err)
	}
	encoded = append(encoded, '\n')

	if err := writeFileAtomic(opts.OutFile, encoded, 0o600); err != nil {
		return fmt.Errorf("write credentials file: %w", err)
	}

	_, _ = fmt.Fprintf(opts.Stdout, "Wrote authorized_user credentials to %s (mode 0600).\n", opts.OutFile)
	return nil
}

type callbackResult struct {
	code string
	err  error
}

func extractCallbackCode(u *url.URL, expectedState string) (string, error) {
	q := u.Query()
	if errCode := strings.TrimSpace(q.Get("error")); errCode != "" {
		desc := strings.TrimSpace(q.Get("error_description"))
		if desc != "" {
			return "", fmt.Errorf("OAuth error %q: %s", errCode, desc)
		}
		return "", fmt.Errorf("OAuth error %q", errCode)
	}
	gotState := q.Get("state")
	if subtle.ConstantTimeCompare([]byte(gotState), []byte(expectedState)) != 1 {
		return "", errors.New("OAuth state mismatch")
	}
	code := strings.TrimSpace(q.Get("code"))
	if code == "" {
		return "", errors.New("OAuth callback missing code parameter")
	}
	return code, nil
}

func randomURLSafe(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".gsc-mcp-creds-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
