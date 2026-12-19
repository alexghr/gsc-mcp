package gauth

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func generateTestPrivateKeyPEM(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal private key: %v", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: der,
	}))
}

func TestTokenSourceFromJSONServiceAccount(t *testing.T) {
	var gotScope string
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		assertion := r.FormValue("assertion")
		parts := strings.Split(assertion, ".")
		if len(parts) != 3 {
			t.Errorf("unexpected JWT format")
			http.Error(w, "bad jwt", http.StatusBadRequest)
			return
		}
		payload, err := base64.RawURLEncoding.DecodeString(parts[1])
		if err != nil {
			t.Errorf("decode JWT payload: %v", err)
			http.Error(w, "bad jwt", http.StatusBadRequest)
			return
		}
		var claims struct {
			Scope string `json:"scope"`
		}
		if err := json.Unmarshal(payload, &claims); err != nil {
			t.Errorf("unmarshal JWT claims: %v", err)
		}
		gotScope = claims.Scope

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"sa-access-token","token_type":"Bearer","expires_in":3600}`)
	}))
	t.Cleanup(tokenSrv.Close)

	saJSON, err := json.Marshal(map[string]string{
		"type":         "service_account",
		"client_email": "gsc-reader@example.iam.gserviceaccount.com",
		"private_key":  generateTestPrivateKeyPEM(t),
		"token_uri":    tokenSrv.URL,
	})
	if err != nil {
		t.Fatalf("marshal service account JSON: %v", err)
	}

	ts, err := TokenSourceFromJSON(t.Context(), saJSON)
	if err != nil {
		t.Fatalf("TokenSourceFromJSON: %v", err)
	}
	tok, err := ts.Token()
	if err != nil {
		t.Fatalf("Token(): %v", err)
	}
	if tok.AccessToken != "sa-access-token" {
		t.Errorf("AccessToken = %q, want %q", tok.AccessToken, "sa-access-token")
	}
	if gotScope != ScopeReadOnly {
		t.Errorf("JWT scope = %q, want hardcoded read-only scope %q", gotScope, ScopeReadOnly)
	}
}

func TestTokenSourceFromJSONAuthorizedUser(t *testing.T) {
	var gotGrantType, gotRefreshToken string
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		gotGrantType = r.FormValue("grant_type")
		gotRefreshToken = r.FormValue("refresh_token")

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"user-access-token","token_type":"Bearer","expires_in":3600}`)
	}))
	t.Cleanup(tokenSrv.Close)

	credsJSON, err := json.Marshal(AuthorizedUserCredentials{
		Type:         "authorized_user",
		ClientID:     "client-123",
		ClientSecret: "secret-456",
		RefreshToken: "refresh-789",
		TokenURL:     tokenSrv.URL,
	})
	if err != nil {
		t.Fatalf("marshal authorized_user JSON: %v", err)
	}

	ts, err := TokenSourceFromJSON(t.Context(), credsJSON)
	if err != nil {
		t.Fatalf("TokenSourceFromJSON: %v", err)
	}
	tok, err := ts.Token()
	if err != nil {
		t.Fatalf("Token(): %v", err)
	}
	if tok.AccessToken != "user-access-token" {
		t.Errorf("AccessToken = %q, want %q", tok.AccessToken, "user-access-token")
	}
	if gotGrantType != "refresh_token" {
		t.Errorf("grant_type = %q, want refresh_token", gotGrantType)
	}
	if gotRefreshToken != "refresh-789" {
		t.Errorf("refresh_token = %q, want refresh-789", gotRefreshToken)
	}
}

func TestTokenSourceFromJSONErrors(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		wantErr string
	}{
		{
			name:    "invalid json",
			input:   `{bad`,
			wantErr: "parse Google credentials JSON",
		},
		{
			name:    "unsupported type",
			input:   `{"type":"external_account"}`,
			wantErr: "unsupported Google credential type",
		},
		{
			name:    "authorized_user missing refresh token",
			input:   `{"type":"authorized_user","client_id":"cid","client_secret":"sec"}`,
			wantErr: "missing refresh_token",
		},
		{
			name:    "authorized_user missing client_id",
			input:   `{"type":"authorized_user","client_secret":"sec","refresh_token":"rt"}`,
			wantErr: "missing client_id",
		},
		{
			name:    "authorized_user missing client_secret",
			input:   `{"type":"authorized_user","client_id":"cid","refresh_token":"rt"}`,
			wantErr: "missing client_secret",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := TokenSourceFromJSON(t.Context(), []byte(tc.input))
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestParseOAuthClientJSON(t *testing.T) {
	cases := []struct {
		name  string
		input string
	}{
		{
			name:  "installed wrapper",
			input: `{"installed":{"client_id":"id1","client_secret":"sec1"}}`,
		},
		{
			name:  "web wrapper",
			input: `{"web":{"client_id":"id1","client_secret":"sec1"}}`,
		},
		{
			name:  "flat format",
			input: `{"client_id":"id1","client_secret":"sec1"}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := ParseOAuthClientJSON([]byte(tc.input))
			if err != nil {
				t.Fatalf("ParseOAuthClientJSON: %v", err)
			}
			if c.ClientID != "id1" || c.ClientSecret != "sec1" {
				t.Errorf("got (%q, %q), want (id1, sec1)", c.ClientID, c.ClientSecret)
			}
		})
	}
}

func TestLoginCopyPasteFlow(t *testing.T) {
	var gotVerifier, gotCode string
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		gotVerifier = r.FormValue("code_verifier")
		gotCode = r.FormValue("code")

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"at","refresh_token":"rt-from-google","token_type":"Bearer","expires_in":3600}`)
	}))
	t.Cleanup(tokenSrv.Close)

	outPath := filepath.Join(t.TempDir(), "creds.json")

	// Pipe stdout so we can inspect the consent URL and feed the matching state back into stdin.
	stdoutR, stdoutW := io.Pipe()
	stdinR, stdinW := io.Pipe()

	errCh := make(chan error, 1)
	go func() {
		defer stdoutW.Close()
		errCh <- Login(t.Context(), LoginOptions{
			Client: OAuthClient{
				ClientID:     "test-client-id",
				ClientSecret: "test-client-secret",
				AuthURL:      "https://accounts.example.com/auth",
				TokenURL:     tokenSrv.URL,
			},
			OutFile:      outPath,
			CallbackPort: 8766,
			NoListener:   true,
			Stdin:        stdinR,
			Stdout:       stdoutW,
		})
	}()

	var output bytes.Buffer
	buf := make([]byte, 4096)
	var consentURL *url.URL
	for consentURL == nil {
		n, err := stdoutR.Read(buf)
		if n > 0 {
			output.Write(buf[:n])
			for line := range strings.SplitSeq(output.String(), "\n") {
				if strings.HasPrefix(line, "https://accounts.example.com/auth?") {
					u, parseErr := url.Parse(strings.TrimSpace(line))
					if parseErr != nil {
						t.Fatalf("parse consent URL: %v", parseErr)
					}
					consentURL = u
					break
				}
			}
		}
		if err != nil {
			t.Fatalf("reading stdout before consent URL: %v", err)
		}
	}

	// Drain remaining stdout before writing to stdin so Login cannot block on the unbuffered pipe.
	go func() { _, _ = io.Copy(io.Discard, stdoutR) }()

	q := consentURL.Query()
	if got := q.Get("scope"); got != ScopeReadOnly {
		t.Errorf("consent URL scope = %q, want %q", got, ScopeReadOnly)
	}
	if got := q.Get("code_challenge_method"); got != "S256" {
		t.Errorf("code_challenge_method = %q, want S256", got)
	}
	if got := q.Get("access_type"); got != "offline" {
		t.Errorf("access_type = %q, want offline", got)
	}

	redirect := fmt.Sprintf("http://127.0.0.1:8766/callback?state=%s&code=auth-code-xyz\n", url.QueryEscape(q.Get("state")))
	if _, err := io.WriteString(stdinW, redirect); err != nil {
		t.Fatalf("write redirect URL to stdin: %v", err)
	}
	_ = stdinW.Close()

	if err := <-errCh; err != nil {
		t.Fatalf("Login failed: %v", err)
	}

	if gotCode != "auth-code-xyz" {
		t.Errorf("exchanged code = %q, want auth-code-xyz", gotCode)
	}
	if gotVerifier == "" {
		t.Error("expected PKCE code_verifier in token exchange request")
	}

	info, err := os.Stat(outPath)
	if err != nil {
		t.Fatalf("stat output file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("output file mode = %o, want 0600", perm)
	}

	// Verify the written file loads cleanly via LoadTokenSource.
	ts, err := LoadTokenSource(t.Context(), outPath)
	if err != nil {
		t.Fatalf("LoadTokenSource on Login output: %v", err)
	}
	tok, err := ts.Token()
	if err != nil {
		t.Fatalf("Token() from written credentials: %v", err)
	}
	if tok.AccessToken != "at" {
		t.Errorf("AccessToken = %q, want at", tok.AccessToken)
	}
}

func TestLoginLoopbackCallback(t *testing.T) {
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"at","refresh_token":"rt-loopback","token_type":"Bearer","expires_in":3600}`)
	}))
	t.Cleanup(tokenSrv.Close)

	outPath := filepath.Join(t.TempDir(), "creds.json")
	stdoutR, stdoutW := io.Pipe()

	errCh := make(chan error, 1)
	go func() {
		defer stdoutW.Close()
		errCh <- Login(t.Context(), LoginOptions{
			Client: OAuthClient{
				ClientID:     "test-client-id",
				ClientSecret: "test-client-secret",
				AuthURL:      "https://accounts.example.com/auth",
				TokenURL:     tokenSrv.URL,
			},
			OutFile:      outPath,
			CallbackPort: 0,
			NoListener:   false,
			Stdin:        strings.NewReader(""),
			Stdout:       stdoutW,
		})
	}()

	var output bytes.Buffer
	buf := make([]byte, 4096)
	var consentURL *url.URL
	for consentURL == nil {
		n, err := stdoutR.Read(buf)
		if n > 0 {
			output.Write(buf[:n])
			for line := range strings.SplitSeq(output.String(), "\n") {
				if strings.HasPrefix(line, "https://accounts.example.com/auth?") {
					u, parseErr := url.Parse(strings.TrimSpace(line))
					if parseErr != nil {
						t.Fatalf("parse consent URL: %v", parseErr)
					}
					consentURL = u
					break
				}
			}
		}
		if err != nil {
			t.Fatalf("reading stdout: %v", err)
		}
	}
	go func() { _, _ = io.Copy(io.Discard, stdoutR) }()

	q := consentURL.Query()
	callbackURL := fmt.Sprintf("%s?state=%s&code=loopback-code", q.Get("redirect_uri"), url.QueryEscape(q.Get("state")))
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, callbackURL, nil)
	if err != nil {
		t.Fatalf("build callback request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET callback: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("callback status = %d, want 200", resp.StatusCode)
	}

	if err := <-errCh; err != nil {
		t.Fatalf("Login failed: %v", err)
	}
}

func TestExtractCallbackCodeRejectsErrorsAndStateMismatch(t *testing.T) {
	u, _ := url.Parse("http://127.0.0.1:8766/callback?error=access_denied&error_description=user+cancelled")
	if _, err := extractCallbackCode(u, "expected"); err == nil || !strings.Contains(err.Error(), "access_denied") {
		t.Fatalf("expected access_denied error, got %v", err)
	}

	u, _ = url.Parse("http://127.0.0.1:8766/callback?state=wrong&code=abc")
	if _, err := extractCallbackCode(u, "expected"); err == nil || !strings.Contains(err.Error(), "state mismatch") {
		t.Fatalf("expected state mismatch error, got %v", err)
	}
}
