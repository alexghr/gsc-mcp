package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"forge.alexghr.me/codex/gsc-mcp/internal/config"
	"forge.alexghr.me/codex/gsc-mcp/internal/gauth"
	"forge.alexghr.me/codex/gsc-mcp/internal/gsc"
	"forge.alexghr.me/codex/gsc-mcp/internal/server"
	"golang.org/x/oauth2"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "gsc-mcp: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "login":
			return runLogin(args[1:])
		case "version", "-version", "--version":
			fmt.Println(config.Version)
			return nil
		case "-h", "--help", "help":
			printUsage()
			return nil
		}
	}
	return runServe(args)
}

func runServe(args []string) error {
	cfg, err := config.ParseServe(args, os.Getenv)
	if err != nil {
		return err
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	var verifier *server.TokenVerifier
	if cfg.TokenFile != "" {
		verifier, err = server.NewFileTokenVerifier(cfg.TokenFile)
	} else {
		verifier, err = server.NewStaticTokenVerifier(cfg.Token)
	}
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tokenSource, err := gauth.LoadTokenSource(ctx, cfg.CredentialsFile)
	if err != nil {
		return err
	}

	httpClient := &http.Client{
		Timeout: 60 * time.Second,
		Transport: &oauth2.Transport{
			Source: tokenSource,
			Base:   http.DefaultTransport,
		},
	}

	gscClient, err := gsc.NewClient(httpClient, cfg.BaseURL)
	if err != nil {
		return err
	}

	handler, err := server.NewHandler(server.Options{
		Client:   gscClient,
		Verifier: verifier,
		Version:  config.Version,
		Logger:   logger,
	})
	if err != nil {
		return err
	}

	return server.Run(ctx, cfg.ListenAddr, handler, logger)
}

func runLogin(args []string) error {
	fs := flag.NewFlagSet("gsc-mcp login", flag.ContinueOnError)
	clientFile := fs.String("client-file", "", "Path to Google OAuth 2.0 client JSON downloaded from Cloud Console")
	clientID := fs.String("client-id", os.Getenv("GSC_OAUTH_CLIENT_ID"), "Google OAuth 2.0 client ID (env: GSC_OAUTH_CLIENT_ID)")
	clientSecret := fs.String("client-secret", os.Getenv("GSC_OAUTH_CLIENT_SECRET"), "Google OAuth 2.0 client secret (env: GSC_OAUTH_CLIENT_SECRET)")
	outFile := fs.String("out", "", "Destination path for authorized_user credentials JSON (mode 0600)")
	callbackPort := fs.Int("callback-port", 0, "Local loopback port for OAuth redirect (0 picks an ephemeral port)")
	noListener := fs.Bool("no-listener", false, "Do not bind a local callback port; paste the redirect URL manually")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}

	var client gauth.OAuthClient
	var err error
	if strings.TrimSpace(*clientFile) != "" {
		client, err = gauth.LoadOAuthClient(*clientFile)
		if err != nil {
			return err
		}
	} else {
		client = gauth.OAuthClient{
			ClientID:     strings.TrimSpace(*clientID),
			ClientSecret: strings.TrimSpace(*clientSecret),
		}
		if client.ClientID == "" || client.ClientSecret == "" {
			return errors.New("provide --client-file or both --client-id and --client-secret")
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return gauth.Login(ctx, gauth.LoginOptions{
		Client:       client,
		OutFile:      *outFile,
		CallbackPort: *callbackPort,
		NoListener:   *noListener,
		Stdin:        os.Stdin,
		Stdout:       os.Stdout,
	})
}

func printUsage() {
	fmt.Fprint(os.Stderr, `Usage:
  gsc-mcp [flags]
  gsc-mcp login --client-file PATH --out PATH [flags]
  gsc-mcp version

Server flags:
  --listen ADDR              HTTP listen address (default: 127.0.0.1:7825, env: GSC_MCP_LISTEN)
  --credentials-file PATH    Google credentials JSON (service_account or authorized_user, env: GSC_CREDENTIALS_FILE)
  --token-file PATH          MCP bearer token file (env: GSC_MCP_TOKEN_FILE; alternative: GSC_MCP_TOKEN)
  --base-url URL             Google Search Console API base URL (env: GSC_API_BASE_URL)
`)
}
