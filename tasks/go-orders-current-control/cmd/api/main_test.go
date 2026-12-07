package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"syscall"
	"testing"
	"time"

	"example.com/order-service/testutil"
	"github.com/stretchr/testify/require"
)

func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := listener.Addr().String()
	require.NoError(t, listener.Close())
	return address
}

func TestServeDrainsRequests(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	server := &http.Server{Addr: freeAddress(t), Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		_, _ = w.Write([]byte("done"))
	})}
	done := make(chan error, 1)
	go func() { done <- serve(ctx, server, slog.New(slog.NewTextHandler(io.Discard, nil))) }()
	response := make(chan error, 1)
	go func() {
		client := &http.Client{Timeout: 5 * time.Second}
		var err error
		for i := 0; i < 100; i++ {
			var resp *http.Response
			resp, err = client.Get("http://" + server.Addr)
			if err == nil {
				_ = resp.Body.Close()
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		response <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("request did not start")
	}
	cancel()
	select {
	case err := <-done:
		t.Fatalf("server exited before request completed: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	once.Do(func() { close(release) })
	require.NoError(t, <-response)
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown timed out")
	}
}

func TestRunConfiguration(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	err := run(context.Background(), slog.Default())
	require.ErrorContains(t, err, "DATABASE_URL")
	t.Setenv("HTTP_ADDR", ":8088")
	require.Equal(t, ":8088", envOrDefault("HTTP_ADDR", ":8080"))
	require.Equal(t, "fallback", envOrDefault("UNUSED_ORDER_SETTING", "fallback"))
}

func TestSignalShutdown(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix signals are tested in the Linux Docker test container")
	}
	dsn := testutil.Database(t)
	t.Setenv("JWT_SECRET", "test-signing-key-with-at-least-32-bytes")
	t.Setenv("AUTH_MANAGER_USER", "manager")
	t.Setenv("AUTH_MANAGER_PASSWORD", "test-manager-password")
	t.Setenv("AUTH_VIEWER_USER", "viewer")
	t.Setenv("AUTH_VIEWER_PASSWORD", "test-viewer-password")
	for _, signal := range []os.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(signal.String(), func(t *testing.T) {
			binary := t.TempDir() + "/api"
			build := exec.Command("go", "build", "-o", binary, ".")
			output, err := build.CombinedOutput()
			require.NoError(t, err, string(output))
			address := freeAddress(t)
			command := exec.Command(binary)
			command.Env = append(os.Environ(), "DATABASE_URL="+dsn, "HTTP_ADDR="+address)
			require.NoError(t, command.Start())
			t.Cleanup(func() { _ = command.Process.Kill() })
			client := &http.Client{Timeout: time.Second}
			require.Eventually(t, func() bool {
				response, err := client.Get("http://" + address + "/health")
				if err != nil {
					return false
				}
				defer response.Body.Close()
				return response.StatusCode == 200
			}, 10*time.Second, 50*time.Millisecond)
			require.NoError(t, command.Process.Signal(signal))
			finished := make(chan error, 1)
			go func() { finished <- command.Wait() }()
			select {
			case err := <-finished:
				require.NoError(t, err)
			case <-time.After(15 * time.Second):
				t.Fatal("process did not shut down")
			}
		})
	}
}
