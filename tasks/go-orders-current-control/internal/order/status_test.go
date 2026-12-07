package order

import (
	"context"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestStatusRules(t *testing.T) {
	for _, test := range []struct {
		from, to Status
		want     error
	}{
		{StatusNew, StatusProcessing, nil}, {StatusNew, StatusCancelled, nil},
		{StatusProcessing, StatusCompleted, nil}, {StatusProcessing, StatusCancelled, nil},
		{StatusCompleted, StatusNew, ErrInvalidStatusTransition},
		{StatusNew, "unknown", ErrInvalidStatus},
	} {
		require.ErrorIs(t, (LocalStatusValidator{}).Validate(context.Background(), test.from, test.to), test.want)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, (LocalStatusValidator{}).Validate(ctx, StatusNew, StatusProcessing), context.Canceled)
}
