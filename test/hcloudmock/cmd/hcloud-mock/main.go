// Command hcloud-mock serves the simulated Hetzner Cloud API for local tests.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/projectious-work/ainfra/test/hcloudmock"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "hcloud-mock:", err)
		os.Exit(1)
	}
}

func run() error {
	address := flag.String("listen", "127.0.0.1:8199", "listen address")
	polls := flag.Int("action-polls", 1, "polls before an action finishes")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var configuration net.ListenConfig
	listener, err := configuration.Listen(ctx, "tcp", *address)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	fmt.Printf("HCLOUD_ENDPOINT=http://%s/v1\n", listener.Addr())

	server := &http.Server{
		Handler:           hcloudmock.New(hcloudmock.Options{ActionPolls: *polls}),
		ReadHeaderTimeout: 5 * time.Second,
	}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	select {
	case err := <-served:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdown); err != nil {
		return fmt.Errorf("shut down: %w", err)
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}
