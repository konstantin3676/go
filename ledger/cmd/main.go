package main

import (
	"context"
	"errors"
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
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := checkHealth(ctx); err != nil {
			log.Fatal(err)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func ledgerPort() (string, error) {
	port := os.Getenv("LEDGER_PORT")
	if port == "" {
		port = "50051"
	}
	if number, err := strconv.Atoi(port); err != nil || number < 1 || number > 65535 {
		return "", fmt.Errorf("LEDGER_PORT must be an integer from 1 to 65535")
	}
	return port, nil
}

func checkHealth(ctx context.Context) error {
	port, err := ledgerPort()
	if err != nil {
		return err
	}
	transport := insecure.NewCredentials()
	switch os.Getenv("GRPC_TLS_MODE") {
	case "", "plaintext":
	case "tls":
		transport, err = credentials.NewClientTLSFromFile(os.Getenv("GRPC_TLS_CA_FILE"), "ledger")
		if err != nil {
			return fmt.Errorf("load GRPC_TLS_CA_FILE: %w", err)
		}
	default:
		return errors.New("GRPC_TLS_MODE must be plaintext or tls")
	}
	conn, err := grpc.NewClient("127.0.0.1:"+port, grpc.WithTransportCredentials(transport))
	if err != nil {
		return err
	}
	defer conn.Close()
	response, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{
		Service: ledgerv1.LedgerService_ServiceDesc.ServiceName,
	})
	if err != nil {
		return err
	}
	if response.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		return fmt.Errorf("Ledger is not serving: %s", response.GetStatus())
	}
	return nil
}

func run(ctx context.Context) error {
	port, err := ledgerPort()
	if err != nil {
		return err
	}
	transport, err := serverTransport()
	if err != nil {
		return err
	}
	verifier, err := grpcserver.NewTokenVerifier(os.Getenv("JWT_PUBLIC_KEY_B64"))
	if err != nil {
		return fmt.Errorf("initialize Ledger JWT verification: %w", err)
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
	server := grpc.NewServer(grpc.Creds(transport), grpc.MaxRecvMsgSize(math.MaxInt32))
	ledgerv1.RegisterLedgerServiceServer(server, grpcserver.New(svc, verifier))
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

func serverTransport() (credentials.TransportCredentials, error) {
	switch os.Getenv("GRPC_TLS_MODE") {
	case "", "plaintext":
		return nil, nil
	case "tls":
		transport, err := credentials.NewServerTLSFromFile(os.Getenv("GRPC_TLS_CERT_FILE"), os.Getenv("GRPC_TLS_KEY_FILE"))
		if err != nil {
			return nil, fmt.Errorf("load GRPC_TLS_CERT_FILE and GRPC_TLS_KEY_FILE: %w", err)
		}
		return transport, nil
	default:
		return nil, errors.New("GRPC_TLS_MODE must be plaintext or tls")
	}
}
