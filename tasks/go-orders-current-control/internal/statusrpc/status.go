package statusrpc

import (
	"context"
	"errors"
	"log/slog"

	pb "example.com/order-service/api/statuspb"
	"example.com/order-service/internal/order"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

type Server struct {
	pb.UnimplementedStatusServiceServer
}

func (Server) Validate(ctx context.Context, in *pb.Transition) (*pb.Validation, error) {
	err := (order.LocalStatusValidator{}).Validate(ctx, order.Status(in.GetFrom()), order.Status(in.GetTo()))
	slog.Info("validate transition", "from", in.GetFrom(), "to", in.GetTo(), "allowed", err == nil)
	switch {
	case err == nil:
		return &pb.Validation{}, nil
	case errors.Is(err, order.ErrInvalidStatus):
		return nil, status.Error(codes.InvalidArgument, "invalid status")
	case errors.Is(err, order.ErrInvalidStatusTransition):
		return nil, status.Error(codes.FailedPrecondition, "invalid transition")
	default:
		return nil, status.FromContextError(err).Err()
	}
}

type Client struct {
	connection *grpc.ClientConn
	client     pb.StatusServiceClient
}

func Dial(address string) (*Client, error) {
	conn, err := grpc.NewClient("passthrough:///"+address, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithNoProxy())
	if err != nil {
		return nil, err
	}
	return &Client{connection: conn, client: pb.NewStatusServiceClient(conn)}, nil
}

func (c *Client) Close() error { return c.connection.Close() }

func (c *Client) Validate(ctx context.Context, from, to order.Status) error {
	_, err := c.client.Validate(ctx, &pb.Transition{From: string(from), To: string(to)})
	switch status.Code(err) {
	case codes.OK:
		return nil
	case codes.InvalidArgument:
		return order.ErrInvalidStatus
	case codes.FailedPrecondition:
		return order.ErrInvalidStatusTransition
	case codes.Canceled:
		return context.Canceled
	case codes.DeadlineExceeded:
		return context.DeadlineExceeded
	default:
		return err
	}
}
