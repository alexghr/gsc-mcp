package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"forge.alexghr.me/codex/gsc-mcp/internal/server"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:7825", "HTTP listen address")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := server.Run(ctx, *listen); err != nil {
		fmt.Fprintf(os.Stderr, "gsc-mcp: %v\n", err)
		os.Exit(1)
	}
}
