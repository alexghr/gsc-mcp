// Package server implements the Streamable HTTP transport and bearer auth for gsc-mcp.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"forge.alexghr.me/codex/gsc-mcp/internal/gsc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const maxMCPRequestBodyBytes = 1 << 20 // 1 MiB

// Options configures the gsc-mcp HTTP handler.
type Options struct {
	Client   *gsc.Client
	Verifier *TokenVerifier
	Version  string
	Logger   *slog.Logger
}

// NewHandler returns the HTTP handler exposing GET /healthz and authenticated /mcp.
func NewHandler(opts Options) (http.Handler, error) {
	if opts.Client == nil {
		return nil, errors.New("GSC client is required")
	}
	if opts.Verifier == nil {
		return nil, errors.New("bearer token verifier is required")
	}

	mcpServer := NewMCPServer(opts.Client, opts.Version)

	// Stateless JSON responses avoid session state and SSE keepalives.
	// DisableLocalhostProtection is required when fronted by a reverse proxy
	// (such as Caddy on trip) that forwards a non-localhost Host header;
	// BearerAuth protects /mcp against unauthenticated browser requests.
	mcpHandler := mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return mcpServer },
		&mcp.StreamableHTTPOptions{
			Stateless:                    true,
			JSONResponse:                 true,
			DisableLocalhostProtection:   true,
			PropagateRequestCancellation: true,
			MaxRequestBodyBytes:          maxMCPRequestBodyBytes,
			StreamKeepAlive:              -1,
			Logger:                       opts.Logger,
		},
	)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.Handle("/mcp", BearerAuth(opts.Verifier, opts.Logger, mcpHandler))

	return mux, nil
}

// Run serves HTTP traffic on addr until ctx is cancelled.
func Run(ctx context.Context, addr string, handler http.Handler, logger *slog.Logger) error {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}

	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    http.DefaultMaxHeaderBytes,
		BaseContext: func(net.Listener) context.Context {
			return ctx
		},
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	if logger != nil {
		logger.Info("gsc-mcp listening", "addr", ln.Addr().String())
	}

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		if logger != nil {
			logger.Info("gsc-mcp shutting down")
		}
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown http server: %w", err)
		}
		if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}
