package main

import (
	"context"
	"fmt"
	"log"
	"math"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"ledger"
	"ledger/internal/grpcserver"
	ledgerv1 "ledger/ledger/v1"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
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
	port := os.Getenv("LEDGER_PORT")
	if port == "" {
		port = "50051"
	}
	if number, err := strconv.Atoi(port); err != nil || number < 1 || number > 65535 {
		return fmt.Errorf("LEDGER_PORT must be an integer from 1 to 65535")
	}

	startupCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	svc, closeFn, err := ledger.New(startupCtx)
	cancel()
	if err != nil {
		return fmt.Errorf("initialize Ledger: %w", err)
	}
	defer closeFn()
	log.Println("Ledger connected to PostgreSQL")

	listener, err := net.Listen("tcp", "0.0.0.0:"+port)
	if err != nil {
		return fmt.Errorf("listen for gRPC: %w", err)
	}
	// Keep the receive limit consistent with the default gRPC send limit for bulk imports.
	server := grpc.NewServer(grpc.MaxRecvMsgSize(math.MaxInt32))
	ledgerv1.RegisterLedgerServiceServer(server, grpcserver.New(svc))
	healthServer := health.NewServer()
	healthServer.SetServingStatus(ledgerv1.LedgerService_ServiceDesc.ServiceName, healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(server, healthServer)

	serverErr := make(chan error, 1)
	log.Printf("Ledger gRPC server listening on :%s", port)
	go func() { serverErr <- server.Serve(listener) }()
	select {
	case err := <-serverErr:
		server.Stop()
		return fmt.Errorf("serve gRPC: %w", err)
	case <-ctx.Done():
		healthServer.Shutdown()
		stopped := make(chan struct{})
		go func() {
			server.GracefulStop()
			close(stopped)
		}()
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		select {
		case <-stopped:
		case <-timer.C:
			server.Stop()
		}
		log.Println("Ledger service stopped")
		return nil
	}
}
