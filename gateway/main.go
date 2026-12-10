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

	authv1 "gateway/auth/v1"
	"gateway/internal/api"
	ledgerv1 "gateway/ledger/v1"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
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
	verifier, err := api.NewTokenVerifier(os.Getenv("JWT_PUBLIC_KEY_B64"))
	if err != nil {
		return fmt.Errorf("initialize Gateway JWT verification: %w", err)
	}
	ledgerAddr := os.Getenv("LEDGER_ADDR")
	if ledgerAddr == "" {
		ledgerAddr = "localhost:50051"
	}
	ledgerTransport, err := grpcTransport("ledger")
	if err != nil {
		return fmt.Errorf("configure Ledger client transport: %w", err)
	}
	conn, err := grpc.NewClient(ledgerAddr,
		grpc.WithTransportCredentials(ledgerTransport),
		// Accept list and import responses up to the default gRPC send limit.
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(math.MaxInt32)),
	)
	if err != nil {
		return fmt.Errorf("initialize Ledger client: %w", err)
	}
	defer conn.Close()
	authAddr := os.Getenv("AUTH_ADDR")
	if authAddr == "" {
		authAddr = "localhost:50052"
	}
	authTransport, err := grpcTransport("auth")
	if err != nil {
		return fmt.Errorf("configure Auth client transport: %w", err)
	}
	authConn, err := grpc.NewClient(authAddr, grpc.WithTransportCredentials(authTransport))
	if err != nil {
		return fmt.Errorf("initialize Auth client: %w", err)
	}
	defer authConn.Close()

	if err := checkDependency(ctx, conn, "Ledger", ledgerAddr, ledgerv1.LedgerService_ServiceDesc.ServiceName); err != nil {
		return err
	}
	if err := checkDependency(ctx, authConn, "Auth", authAddr, authv1.AuthService_ServiceDesc.ServiceName); err != nil {
		return err
	}

	handler := api.NewHandler(ledgerv1.NewLedgerServiceClient(conn), authv1.NewAuthServiceClient(authConn), verifier)
	routes := handler.Routes()
	if os.Getenv("SWAGGER_UI_ENABLED") == "1" {
		mux := http.NewServeMux()
		mux.Handle("GET /docs/", api.SwaggerUI())
		mux.Handle("/", routes)
		routes = mux
	}
	server := &http.Server{
		Addr:    ":" + port,
		Handler: api.LoggingMiddleware(api.TimeoutMiddleware(timeout, routes)),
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

func grpcTransport(serverName string) (credentials.TransportCredentials, error) {
	switch os.Getenv("GRPC_TLS_MODE") {
	case "", "plaintext":
		return insecure.NewCredentials(), nil
	case "tls":
		transport, err := credentials.NewClientTLSFromFile(os.Getenv("GRPC_TLS_CA_FILE"), serverName)
		if err != nil {
			return nil, fmt.Errorf("load GRPC_TLS_CA_FILE: %w", err)
		}
		return transport, nil
	default:
		return nil, errors.New("GRPC_TLS_MODE must be plaintext or tls")
	}
}

func checkDependency(ctx context.Context, conn *grpc.ClientConn, name, addr, service string) error {
	startupCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	readiness, err := healthpb.NewHealthClient(conn).Check(startupCtx, &healthpb.HealthCheckRequest{Service: service}, grpc.WaitForReady(true))
	if err != nil {
		return fmt.Errorf("check %s at %s: %w", name, addr, err)
	}
	if readiness.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		return fmt.Errorf("%s at %s is not serving: %s", name, addr, readiness.GetStatus())
	}
	log.Printf("Gateway connected to %s at %s", name, addr)
	return nil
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
