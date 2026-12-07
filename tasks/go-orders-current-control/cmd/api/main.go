package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/order-service/internal/auth"
	"example.com/order-service/internal/handler"
	"example.com/order-service/internal/repository/postgres"
	"example.com/order-service/internal/service"
	"example.com/order-service/internal/statusrpc"
)

// @title Orders API
// @version 1.0
// @description Backend-сервис заказов с PostgreSQL. Денежные суммы в копейках.
// @BasePath /
// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description Введите Bearer и JWT через пробел. Получите токен через POST /api/v1/auth/token.
func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	healthcheck := flag.Bool("healthcheck", false, "check HTTP health endpoint")
	flag.Parse()
	if *healthcheck {
		client := &http.Client{Timeout: 2 * time.Second}
		response, err := client.Get("http://127.0.0.1" + envOrDefault("HTTP_ADDR", ":8080") + "/health")
		if err != nil {
			os.Exit(1)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, logger); err != nil {
		logger.Error("application stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	authenticator, err := auth.New(os.Getenv("JWT_SECRET"), os.Getenv("AUTH_MANAGER_USER"), os.Getenv("AUTH_MANAGER_PASSWORD"), os.Getenv("AUTH_VIEWER_USER"), os.Getenv("AUTH_VIEWER_PASSWORD"))
	if err != nil {
		return err
	}
	repository, err := postgres.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer repository.Close()
	validator, err := statusrpc.Dial(envOrDefault("STATUS_GRPC_ADDR", "localhost:50051"))
	if err != nil {
		return err
	}
	defer validator.Close()
	orderService := service.NewOrderService(repository, validator)
	router := handler.NewRouter(orderService, logger, authenticator)

	address := envOrDefault("HTTP_ADDR", ":8080")
	logger.Info("starting HTTP server", slog.String("address", address))

	server := &http.Server{
		Addr:    address,
		Handler: router,
	}

	return serve(ctx, server, logger)
}

func serve(ctx context.Context, server *http.Server, logger *slog.Logger) error {
	finished := make(chan error, 1)
	go func() { finished <- server.ListenAndServe() }()
	select {
	case err := <-finished:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		_ = server.Close()
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-finished; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	logger.Info("HTTP server stopped gracefully")
	return nil
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
