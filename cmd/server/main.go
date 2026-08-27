package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"leo-conjunction-uplink-arbiter/internal/adjudication"
	"leo-conjunction-uplink-arbiter/internal/domain"
	"leo-conjunction-uplink-arbiter/internal/httpapi"
	"leo-conjunction-uplink-arbiter/internal/store"
)

func main() {
	if err := run(); err != nil {
		log.Printf("server stopped: %v", err)
		os.Exit(1)
	}
}

func run() error {
	var databasePath string
	var listenAddress string
	var scanInterval time.Duration
	flag.StringVar(&databasePath, "db", "arbiter.db", "SQLite database path")
	flag.StringVar(&listenAddress, "listen", "127.0.0.1:8080", "HTTP listen address")
	flag.DurationVar(&scanInterval, "scan-interval", time.Second, "deadline scan interval")
	flag.Parse()

	storage, err := store.Open(databasePath)
	if err != nil {
		return fmt.Errorf("open persistence: %w", err)
	}
	defer storage.Close()

	engine := adjudication.New(storage, domain.RealClock{})
	recovery, err := engine.Recover(context.Background())
	if err != nil {
		return fmt.Errorf("startup recovery: %w", err)
	}
	for eventID, recoveryErr := range recovery.Isolated {
		log.Printf("isolated event %s during recovery: %s", eventID, recoveryErr)
	}
	log.Printf("startup recovery complete: recovered=%d isolated=%d",
		len(recovery.Recovered), len(recovery.Isolated))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go engine.RunScanner(ctx, scanInterval)

	api := httpapi.New(engine)
	server := &http.Server{
		Addr:              listenAddress,
		Handler:           api.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	serverErrors := make(chan error, 1)
	go func() {
		log.Printf("listening on http://%s", listenAddress)
		serverErrors <- server.ListenAndServe()
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	case err := <-serverErrors:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
