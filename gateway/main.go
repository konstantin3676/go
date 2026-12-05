package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"gateway/internal/api"
	ledgerv1 "gateway/ledger/v1"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	timeout, err := requestTimeout()
	if err != nil {
		return err
	}
	port := os.Getenv("GATEWAY_PORT")
	if port == "" {
		port = "8080"
	}
	if number, err := strconv.Atoi(port); err != nil || number < 1 || number > 65535 {
		return fmt.Errorf("GATEWAY_PORT must be an integer from 1 to 65535")
	}
	ledgerAddr := os.Getenv("LEDGER_ADDR")
	if ledgerAddr == "" {
		ledgerAddr = "localhost:50051"
	}
	conn, err := grpc.NewClient(ledgerAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		// Accept list and import responses up to the default gRPC send limit.
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(math.MaxInt32)),
	)
	if err != nil {
		return fmt.Errorf("initialize Ledger client: %w", err)
	}
	defer conn.Close()

	startupCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	readiness, err := healthpb.NewHealthClient(conn).Check(startupCtx, &healthpb.HealthCheckRequest{
		Service: ledgerv1.LedgerService_ServiceDesc.ServiceName,
	}, grpc.WaitForReady(true))
	cancel()
	if err != nil {
		return fmt.Errorf("check Ledger at %s: %w", ledgerAddr, err)
	}
	if readiness.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		return fmt.Errorf("Ledger at %s is not serving: %s", ledgerAddr, readiness.GetStatus())
	}
	log.Printf("Gateway connected to Ledger at %s", ledgerAddr)

	server := &http.Server{
		Addr:    ":" + port,
		Handler: api.LoggingMiddleware(api.TimeoutMiddleware(timeout, api.NewHandler(ledgerv1.NewLedgerServiceClient(conn)).Routes())),
	}
	serverErr := make(chan error, 1)
	log.Printf("Gateway service started on :%s", port)
	go func() { serverErr <- server.ListenAndServe() }()
	select {
	case err := <-serverErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve HTTP: %w", err)
		}
		return nil
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			_ = server.Close()
			return fmt.Errorf("shutdown HTTP: %w", err)
		}
		return nil
	}
}

func requestTimeout() (time.Duration, error) {
	value := os.Getenv("REQUEST_TIMEOUT")
	if value == "" {
		return api.DefaultRequestTimeout, nil
	}
	timeout, err := time.ParseDuration(value)
	if err != nil || timeout <= 0 {
		return 0, fmt.Errorf("REQUEST_TIMEOUT must be a positive duration (for example 2s or 50ms)")
	}
	return timeout, nil
}
