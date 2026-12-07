package statusrpc

import (
	"context"
	"net"
	"testing"
	"time"

	pb "example.com/order-service/api/statuspb"
	"example.com/order-service/internal/order"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

func TestRPC(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := grpc.NewServer()
	pb.RegisterStatusServiceServer(server, Server{})
	go func() { _ = server.Serve(listener) }()
	defer server.Stop()
	client, err := Dial(listener.Addr().String())
	require.NoError(t, err)
	defer client.Close()
	for _, test := range []struct {
		from, to order.Status
		want     error
	}{
		{order.StatusNew, order.StatusProcessing, nil},
		{order.StatusProcessing, order.StatusCompleted, nil},
		{order.StatusNew, order.StatusCancelled, nil},
		{order.StatusProcessing, order.StatusCancelled, nil},
		{order.StatusNew, order.StatusCompleted, order.ErrInvalidStatusTransition},
		{order.StatusCompleted, order.StatusProcessing, order.ErrInvalidStatusTransition},
		{order.StatusNew, "unknown", order.ErrInvalidStatus},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		err := client.Validate(ctx, test.from, test.to)
		cancel()
		require.ErrorIs(t, err, test.want)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, client.Validate(ctx, order.StatusNew, order.StatusProcessing), context.Canceled)
	ctx, cancel = context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	require.ErrorIs(t, client.Validate(ctx, order.StatusNew, order.StatusProcessing), context.DeadlineExceeded)
	require.NoError(t, client.Close())
	require.Error(t, client.Validate(context.Background(), order.StatusNew, order.StatusProcessing))
}
