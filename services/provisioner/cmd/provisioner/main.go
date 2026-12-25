package main

import (
	"context"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/saasexpress/api-services-portal/services/provisioner/internal/controllers"
	"github.com/saasexpress/api-services-portal/services/provisioner/internal/data"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	clients, err := data.New()
	if err != nil {
		return err
	}
	s := controllers.Server{Clients: clients}
	errs := make(chan error, 2)
	for _, cfg := range []struct {
		key, port string
		partner   bool
	}{{"PORT", "3000", false}, {"PARTNER_PORT", "3001", true}} {
		h, err := s.Handler(ctx, cfg.partner)
		if err != nil {
			return err
		}
		port := os.Getenv(cfg.key)
		if port == "" {
			port = cfg.port
		}
		ln, err := net.Listen("tcp", net.JoinHostPort(os.Getenv("HOST"), port))
		if err != nil {
			return err
		}
		srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
		defer srv.Close()
		go func() { errs <- srv.Serve(ln) }()
	}
	select {
	case <-ctx.Done():
		return nil
	case err := <-errs:
		return err
	}
}
