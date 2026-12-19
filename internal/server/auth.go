package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"forge.alexghr.me/codex/gsc-mcp/internal/config"
)

// TokenVerifier validates incoming Bearer tokens using constant-time digest comparison.
type TokenVerifier struct {
	staticDigest [sha256.Size]byte
	tokenFile    string
}

// NewStaticTokenVerifier creates a verifier from an in-memory bearer token.
func NewStaticTokenVerifier(raw string) (*TokenVerifier, error) {
	token, err := config.NormalizeToken(raw)
	if err != nil {
		return nil, err
	}
	return &TokenVerifier{
		staticDigest: sha256.Sum256([]byte(token)),
	}, nil
}

// NewFileTokenVerifier creates a verifier backed by a file on disk.
// The file is validated at startup and re-read per request to support token rotation.
func NewFileTokenVerifier(path string) (*TokenVerifier, error) {
	v := &TokenVerifier{tokenFile: path}
	if _, err := v.loadDigest(); err != nil {
		return nil, fmt.Errorf("load bearer token file: %w", err)
	}
	return v, nil
}

func (v *TokenVerifier) loadDigest() ([sha256.Size]byte, error) {
	if v.tokenFile == "" {
		return v.staticDigest, nil
	}
	raw, err := os.ReadFile(v.tokenFile)
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	token, err := config.NormalizeToken(string(raw))
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	return sha256.Sum256([]byte(token)), nil
}

// Verify checks whether candidate matches the configured bearer token.
func (v *TokenVerifier) Verify(candidate string) (bool, error) {
	expected, err := v.loadDigest()
	if err != nil {
		return false, err
	}
	got := sha256.Sum256([]byte(candidate))
	return subtle.ConstantTimeCompare(got[:], expected[:]) == 1, nil
}

// BearerAuth wraps next with mandatory RFC 6750 Bearer token authentication.
func BearerAuth(verifier *TokenVerifier, logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := parseBearerHeader(r.Header.Get("Authorization"))
		if !ok {
			writeUnauthorized(w)
			return
		}
		matched, err := verifier.Verify(token)
		if err != nil {
			if logger != nil {
				logger.Error("bearer token verification failed", "error", err)
			}
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "authentication backend unavailable", http.StatusInternalServerError)
			return
		}
		if !matched {
			writeUnauthorized(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func parseBearerHeader(header string) (string, bool) {
	scheme, rest, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	if rest == "" || strings.ContainsAny(rest, " \t\r\n") {
		return "", false
	}
	return rest, true
}

func writeUnauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="gsc-mcp"`)
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, "unauthorized", http.StatusUnauthorized)
}
