package postgres

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"example.com/order-service/internal/order"
	"example.com/order-service/internal/service"
	"example.com/order-service/testutil"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
)

func openTest(t *testing.T) (*OrderRepository, string) {
	t.Helper()
	dsn := testutil.Database(t)
	r, err := Open(context.Background(), dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = r.Close() })
	return r, dsn
}

func input() order.CreateOrderInput {
	return order.CreateOrderInput{Items: []order.Item{{Name: "Keyboard", Price: 500, Quantity: 2}, {Name: "Mouse", Price: 100, Quantity: 3}}}
}

func TestPersistence(t *testing.T) {
	r, dsn := openTest(t)
	ctx := context.Background()
	s := service.NewOrderService(r)
	values, err := s.List(ctx)
	require.NoError(t, err)
	require.NotNil(t, values)
	require.Empty(t, values)
	created, err := s.Create(ctx, input())
	require.NoError(t, err)
	require.Equal(t, int64(1300), created.TotalPrice)
	require.NoError(t, r.Close())
	r, err = Open(ctx, dsn)
	require.NoError(t, err)
	defer r.Close()
	s = service.NewOrderService(r)
	got, err := s.GetByID(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, created.Items, got.Items)
	require.Equal(t, created.Status, got.Status)
	require.WithinDuration(t, created.CreatedAt, got.CreatedAt, time.Microsecond)
	for _, status := range []order.Status{order.StatusProcessing, order.StatusCompleted} {
		_, err = s.UpdateStatus(ctx, got.ID, status)
		require.NoError(t, err)
	}
	history, err := s.History(ctx, got.ID)
	require.NoError(t, err)
	require.Len(t, history, 3)
	for i, change := range history {
		if i > 0 {
			require.False(t, change.ChangedAt.Before(history[i-1].ChangedAt))
		}
	}
	_, err = s.UpdateStatus(ctx, got.ID, order.StatusCancelled)
	require.ErrorIs(t, err, order.ErrInvalidStatusTransition)
	_, err = s.GetByID(ctx, 9999)
	require.ErrorIs(t, err, order.ErrOrderNotFound)
	_, err = r.Update(ctx, order.Order{ID: 9999})
	require.ErrorIs(t, err, order.ErrOrderNotFound)
	values, err = s.List(ctx)
	require.NoError(t, err)
	require.Len(t, values, 1)
	require.Equal(t, history, values[0].History)
}

func TestTransactionRollback(t *testing.T) {
	r, _ := openTest(t)
	ctx := context.Background()
	s := service.NewOrderService(r)
	valid, err := s.Create(ctx, input())
	require.NoError(t, err)
	for _, test := range []struct {
		name   string
		change func(*order.Order)
	}{
		{"item", func(v *order.Order) { v.Items[1].Price = -1 }},
		{"history", func(v *order.Order) { v.History[0].Status = "bad" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			value, err := s.GetByID(ctx, valid.ID)
			require.NoError(t, err)
			test.change(&value)
			_, err = r.Create(ctx, value)
			require.Error(t, err)
			for _, table := range []string{"orders", "order_items", "order_status_history"} {
				var count int
				require.NoError(t, r.db.GetContext(ctx, &count, "SELECT count(*) FROM "+table))
				want := 1
				if table == "order_items" {
					want = 2
				}
				require.Equal(t, want, count)
			}
		})
	}
	updated := valid
	updated.Status = order.StatusProcessing
	updated.History = append(append([]order.StatusChange{}, valid.History...), order.StatusChange{Status: "bad", ChangedAt: time.Now()})
	_, err = r.Update(ctx, updated)
	require.Error(t, err)
	got, err := s.GetByID(ctx, valid.ID)
	require.NoError(t, err)
	require.Equal(t, order.StatusNew, got.Status)
	require.Len(t, got.History, 1)
	updated.History[1].Status = order.StatusProcessing
	updated.History[1].ChangedAt = time.Time{}
	got, err = r.Update(ctx, updated)
	require.NoError(t, err)
	require.False(t, got.History[1].ChangedAt.Before(got.History[0].ChangedAt))
	_, err = r.Update(ctx, updated)
	require.ErrorIs(t, err, order.ErrInvalidStatusTransition)
}

func TestConcurrentRepositories(t *testing.T) {
	r, dsn := openTest(t)
	second, err := Open(context.Background(), dsn)
	require.NoError(t, err)
	defer second.Close()
	ctx := context.Background()
	services := []*service.OrderService{service.NewOrderService(r), service.NewOrderService(second)}
	created, err := services[0].Create(ctx, input())
	require.NoError(t, err)
	const clients = 20
	errorsCh := make(chan error, clients)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < clients; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := services[i%2].UpdateStatus(ctx, created.ID, order.StatusProcessing)
			errorsCh <- err
		}(i)
	}
	close(start)
	wg.Wait()
	close(errorsCh)
	success := 0
	for err := range errorsCh {
		if err == nil {
			success++
		} else {
			require.ErrorIs(t, err, order.ErrInvalidStatusTransition)
		}
	}
	require.Equal(t, 1, success)
	history, err := services[0].History(ctx, created.ID)
	require.NoError(t, err)
	require.Len(t, history, 2)
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	_, err = services[0].GetByID(ctx, created.ID)
	require.ErrorIs(t, err, context.Canceled)
}

func TestMigrationsAndErrors(t *testing.T) {
	r, dsn := openTest(t)
	ctx := context.Background()
	require.NoError(t, goose.DownContext(ctx, r.db.DB, "."))
	_, err := r.List(ctx)
	require.Error(t, err)
	require.NoError(t, goose.UpContext(ctx, r.db.DB, "."))
	_, err = Open(ctx, "://invalid")
	require.Error(t, err)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = Open(cancelled, dsn)
	require.Error(t, err)
	require.NoError(t, r.Close())
	_, err = r.Create(ctx, order.Order{})
	require.Error(t, err)
	_, err = r.GetByID(ctx, 1)
	require.Error(t, err)
	_, err = r.List(ctx)
	require.Error(t, err)
	_, err = r.Update(ctx, order.Order{})
	require.Error(t, err)
	require.False(t, errors.Is(err, order.ErrOrderNotFound))
}

func TestCancelWhileWaitingForLock(t *testing.T) {
	r, _ := openTest(t)
	ctx := context.Background()
	s := service.NewOrderService(r)
	created, err := s.Create(ctx, input())
	require.NoError(t, err)
	tx, err := r.db.BeginTxx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `SELECT id FROM orders WHERE id=$1 FOR UPDATE`, created.ID)
	require.NoError(t, err)
	timeout, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	_, err = s.UpdateStatus(timeout, created.ID, order.StatusProcessing)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NoError(t, tx.Rollback())
	got, err := s.GetByID(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, order.StatusNew, got.Status)
	require.Len(t, got.History, 1)
}
