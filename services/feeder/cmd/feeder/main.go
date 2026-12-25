package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/saasexpress/api-services-portal/services/feeder/internal/feeder"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	f, err := feeder.New()
	if err != nil {
		log.Fatal(err)
	}
	if os.Getenv("SCHEDULE") == "true" {
		f.Schedule(ctx)
	}
	srv := http.Server{
		Addr:              net.JoinHostPort(os.Getenv("FEEDER_HOST"), "6000"),
		Handler:           f.Handler(ctx),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() { <-ctx.Done(); srv.Close() }()
	if err = srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
