package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	authv1 "auth/auth/v1"
	"auth/internal/grpcserver"
	"auth/internal/repository/pg"
	"auth/internal/security"
	"auth/internal/service"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	address := os.Getenv("AUTH_LISTEN_ADDR")
	if address == "" {
		address = ":50052"
	}
	var err error
	switch {
	case len(os.Args) == 1:
		err = run(ctx, address)
	case len(os.Args) == 2 && os.Args[1] == "healthcheck":
		err = checkHealth(ctx, address)
	default:
		err = errors.New("usage: auth [healthcheck]")
	}
	if err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, address string) error {
	transport, err := serverTransport()
	if err != nil {
		return err
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	issuer, err := security.NewTokenIssuer(os.Getenv("JWT_PRIVATE_KEY_B64"))
	if err != nil {
		return err
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return errors.New("invalid DATABASE_URL")
	}
	defer pool.Close()
	startupCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	// Check the migrated table with Auth's own credentials before serving requests.
	_, err = pool.Exec(startupCtx, `SELECT id, username, password_hash, created_at FROM auth.accounts LIMIT 0`)
	cancel()
	if err != nil {
		return errors.New("cannot access auth.accounts in PostgreSQL; check the database connection, migrations and permissions")
	}
	auth, err := service.NewAuth(pg.NewAccounts(pool), issuer)
	if err != nil {
		return fmt.Errorf("initialize password verification: %w", err)
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return fmt.Errorf("listen for gRPC: %w", err)
	}
	defer listener.Close()

	server := grpc.NewServer(grpc.Creds(transport), grpc.MaxRecvMsgSize(2048))
	authv1.RegisterAuthServiceServer(server, grpcserver.New(auth))
	healthServer := health.NewServer()
	healthServer.SetServingStatus(authv1.AuthService_ServiceDesc.ServiceName, healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(server, healthServer)

	serverErr := make(chan error, 1)
	log.Printf("Auth gRPC server listening on %s", listener.Addr())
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
		timer := time.NewTimer(6 * time.Second)
		defer timer.Stop()
		select {
		case <-stopped:
		case <-timer.C:
			server.Stop()
		}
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

func checkHealth(ctx context.Context, address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return errors.New("AUTH_LISTEN_ADDR must be of the form host:port")
	}
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	transport := insecure.NewCredentials()
	switch os.Getenv("GRPC_TLS_MODE") {
	case "", "plaintext":
	case "tls":
		transport, err = credentials.NewClientTLSFromFile(os.Getenv("GRPC_TLS_CA_FILE"), "auth")
		if err != nil {
			return fmt.Errorf("load GRPC_TLS_CA_FILE: %w", err)
		}
	default:
		return errors.New("GRPC_TLS_MODE must be plaintext or tls")
	}
	conn, err := grpc.NewClient("passthrough:///"+net.JoinHostPort(host, port), grpc.WithTransportCredentials(transport))
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	response, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{
		Service: authv1.AuthService_ServiceDesc.ServiceName,
	})
	if err != nil {
		return err
	}
	if response.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		return errors.New("Auth is not serving")
	}
	return nil
}
