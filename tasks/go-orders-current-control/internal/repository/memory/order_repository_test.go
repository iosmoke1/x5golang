package memory_test

import (
	"context"
	"example.com/order-service/internal/order"
	"example.com/order-service/internal/repository/memory"
	"example.com/order-service/internal/service"
	"github.com/stretchr/testify/require"
	"sync"
	"testing"
)

func TestStorage(t *testing.T) {
	ctx := context.Background()
	r := memory.NewOrderRepository()
	s := service.NewOrderService(r)
	list, err := r.List(ctx)
	require.NoError(t, err)
	require.NotNil(t, list)
	require.Empty(t, list)
	_, err = r.GetByID(ctx, 99)
	require.ErrorIs(t, err, order.ErrOrderNotFound)
	_, err = r.Update(ctx, order.Order{ID: 99})
	require.ErrorIs(t, err, order.ErrOrderNotFound)
	input := order.CreateOrderInput{Items: []order.Item{{Name: "A", Quantity: 1, Price: 100}}}
	value, err := s.Create(ctx, input)
	require.NoError(t, err)
	input.Items[0].Name = "mutated"
	value.Items[0].Name = "mutated"
	value.History[0].Status = order.StatusCancelled
	got, err := r.GetByID(ctx, value.ID)
	require.NoError(t, err)
	require.Equal(t, "A", got.Items[0].Name)
	require.Equal(t, order.StatusNew, got.History[0].Status)
	list, err = r.List(ctx)
	require.NoError(t, err)
	list[0].Items[0].Name = "mutated list"
	got.Items[0].Name = "mutated get"
	got, err = s.UpdateStatus(ctx, value.ID, order.StatusProcessing)
	require.NoError(t, err)
	got.Items[0].Name = "mutated update"
	got.History[0].Status = order.StatusCancelled
	got, err = r.GetByID(ctx, value.ID)
	require.NoError(t, err)
	require.Equal(t, "A", got.Items[0].Name)
	require.Equal(t, order.StatusNew, got.History[0].Status)
	_, err = r.Update(ctx, value)
	require.ErrorIs(t, err, order.ErrInvalidStatusTransition)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = r.Create(cancelled, order.Order{})
	require.ErrorIs(t, err, context.Canceled)
	_, err = r.GetByID(cancelled, 1)
	require.ErrorIs(t, err, context.Canceled)
	_, err = r.List(cancelled)
	require.ErrorIs(t, err, context.Canceled)
	_, err = r.Update(cancelled, order.Order{})
	require.ErrorIs(t, err, context.Canceled)
}

func TestConcurrentClients(t *testing.T) {
	r := memory.NewOrderRepository()
	ctx := context.Background()
	services := []*service.OrderService{service.NewOrderService(r), service.NewOrderService(r)}
	const clients = 20
	var wg sync.WaitGroup
	for i := 0; i < clients; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := services[i%2].Create(ctx, order.CreateOrderInput{Items: []order.Item{{Name: "A", Quantity: 1, Price: 1}}})
			if err != nil {
				t.Error(err)
			}
			if _, err = r.List(ctx); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	values, err := r.List(ctx)
	require.NoError(t, err)
	require.Len(t, values, clients)
	for i, v := range values {
		require.Equal(t, int64(i+1), v.ID)
	}
	results := make(chan error, clients)
	for i := 0; i < clients; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := services[i%2].UpdateStatus(ctx, 1, order.StatusProcessing)
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else {
			require.ErrorIs(t, err, order.ErrInvalidStatusTransition)
		}
	}
	require.Equal(t, 1, successes)
}
