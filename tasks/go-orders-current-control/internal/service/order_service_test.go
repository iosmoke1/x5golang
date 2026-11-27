package service_test

import (
	"context"
	"errors"
	"example.com/order-service/internal/order"
	"example.com/order-service/internal/service"
	"github.com/stretchr/testify/require"
	"math"
	"testing"
	"time"
)

type fakeRepository struct {
	value            order.Order
	values           []order.Order
	err              error
	creates, updates int
}

func (f *fakeRepository) Create(_ context.Context, v order.Order) (order.Order, error) {
	f.creates++
	if f.err != nil {
		return order.Order{}, f.err
	}
	v.ID = 1
	f.value = v
	return v, nil
}
func (f *fakeRepository) GetByID(_ context.Context, id int64) (order.Order, error) {
	if f.err != nil {
		return order.Order{}, f.err
	}
	if f.value.ID != id {
		return order.Order{}, order.ErrOrderNotFound
	}
	return f.value, nil
}
func (f *fakeRepository) List(context.Context) ([]order.Order, error) { return f.values, f.err }
func (f *fakeRepository) Update(_ context.Context, v order.Order) (order.Order, error) {
	f.updates++
	if f.err != nil {
		return order.Order{}, f.err
	}
	f.value = v
	return v, nil
}

func TestCreate(t *testing.T) {
	tests := []struct {
		name    string
		items   []order.Item
		total   int64
		invalid bool
	}{
		{"valid", []order.Item{{Name: "Keyboard", Quantity: 2, Price: 500}, {Name: "Mouse", Quantity: 3, Price: 100}}, 1300, false},
		{"nil", nil, 0, true}, {"empty", []order.Item{}, 0, true},
		{"empty name", []order.Item{{Name: "", Quantity: 1, Price: 1}}, 0, true},
		{"spaces", []order.Item{{Name: " \t", Quantity: 1, Price: 1}}, 0, true},
		{"zero quantity", []order.Item{{Name: "A", Quantity: 0, Price: 1}}, 0, true},
		{"negative quantity", []order.Item{{Name: "A", Quantity: -1, Price: 1}}, 0, true},
		{"zero price", []order.Item{{Name: "A", Quantity: 1, Price: 0}}, 0, true},
		{"negative price", []order.Item{{Name: "A", Quantity: 1, Price: -1}}, 0, true},
		{"multiply overflow", []order.Item{{Name: "A", Quantity: 2, Price: math.MaxInt64}}, 0, true},
		{"sum overflow", []order.Item{{Name: "A", Quantity: 1, Price: math.MaxInt64}, {Name: "B", Quantity: 1, Price: 1}}, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepository{}
			s := service.NewOrderService(repo)
			value, err := s.Create(context.Background(), order.CreateOrderInput{Items: tt.items})
			if tt.invalid {
				require.ErrorIs(t, err, order.ErrInvalidOrder)
				require.Zero(t, repo.creates)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.total, value.TotalPrice)
			require.Equal(t, int64(1), value.ID)
			require.Equal(t, order.StatusNew, value.Status)
			require.Len(t, value.History, 1)
			require.Equal(t, value.CreatedAt, value.History[0].ChangedAt)
			require.Equal(t, order.StatusNew, value.History[0].Status)
			require.False(t, value.CreatedAt.IsZero())
		})
	}
}

func TestRead(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		name string
		id   int64
		want error
	}{
		{"existing", 1, nil}, {"missing", 2, order.ErrOrderNotFound}, {"zero", 0, order.ErrInvalidOrder}, {"negative", -1, order.ErrInvalidOrder},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeRepository{value: order.Order{ID: 1, History: []order.StatusChange{{Status: order.StatusNew}}}}
			s := service.NewOrderService(repo)
			value, err := s.GetByID(ctx, tt.id)
			require.ErrorIs(t, err, tt.want)
			history, herr := s.History(ctx, tt.id)
			require.ErrorIs(t, herr, tt.want)
			if tt.want == nil {
				require.Equal(t, int64(1), value.ID)
				require.Len(t, history, 1)
			}
		})
	}
	for _, values := range [][]order.Order{nil, {}, {{ID: 1}, {ID: 2}}} {
		got, err := service.NewOrderService(&fakeRepository{values: values}).List(ctx)
		require.NoError(t, err)
		require.NotNil(t, got)
		require.Len(t, got, len(values))
	}
}

func TestTransitions(t *testing.T) {
	statuses := []order.Status{order.StatusNew, order.StatusProcessing, order.StatusCompleted, order.StatusCancelled}
	allowed := map[order.Status]map[order.Status]bool{
		order.StatusNew:        {order.StatusProcessing: true, order.StatusCancelled: true},
		order.StatusProcessing: {order.StatusCompleted: true, order.StatusCancelled: true},
	}
	for _, from := range statuses {
		for _, to := range statuses {
			t.Run(string(from)+"/"+string(to), func(t *testing.T) {
				stamp := time.Now().Add(-time.Hour).UTC()
				repo := &fakeRepository{value: order.Order{ID: 1, Status: from, History: []order.StatusChange{{Status: from, ChangedAt: stamp}}}}
				s := service.NewOrderService(repo)
				value, err := s.UpdateStatus(context.Background(), 1, to)
				if !allowed[from][to] {
					require.ErrorIs(t, err, order.ErrInvalidStatusTransition)
					require.Zero(t, repo.updates)
					require.Len(t, repo.value.History, 1)
					return
				}
				require.NoError(t, err)
				require.Equal(t, to, value.Status)
				require.Len(t, value.History, 2)
				require.Equal(t, to, value.History[1].Status)
				require.False(t, value.History[1].ChangedAt.Before(stamp))
			})
		}
	}
	s := service.NewOrderService(&fakeRepository{})
	_, err := s.UpdateStatus(context.Background(), 1, "unknown")
	require.ErrorIs(t, err, order.ErrInvalidStatus)
	_, err = s.UpdateStatus(context.Background(), 1, order.StatusProcessing)
	require.ErrorIs(t, err, order.ErrOrderNotFound)
}

func TestHistorySequence(t *testing.T) {
	ctx := context.Background()
	repo := &fakeRepository{}
	s := service.NewOrderService(repo)
	_, err := s.Create(ctx, order.CreateOrderInput{Items: []order.Item{{Name: "A", Price: 1, Quantity: 1}}})
	require.NoError(t, err)
	for _, status := range []order.Status{order.StatusProcessing, order.StatusCompleted} {
		_, err = s.UpdateStatus(ctx, 1, status)
		require.NoError(t, err)
	}
	history, err := s.History(ctx, 1)
	require.NoError(t, err)
	require.Len(t, history, 3)
	for i, status := range []order.Status{order.StatusNew, order.StatusProcessing, order.StatusCompleted} {
		require.Equal(t, status, history[i].Status)
		if i > 0 {
			require.False(t, history[i].ChangedAt.Before(history[i-1].ChangedAt))
		}
	}
	history[0].Status = order.StatusCancelled
	require.Equal(t, order.StatusNew, repo.value.History[0].Status)
}

type updateFailure struct {
	*fakeRepository
	failure error
}

func (f updateFailure) Update(context.Context, order.Order) (order.Order, error) {
	return order.Order{}, f.failure
}

func TestRepositoryErrors(t *testing.T) {
	failure := errors.New("storage failure")
	ctx := context.Background()
	s := service.NewOrderService(&fakeRepository{err: failure})
	_, err := s.Create(ctx, order.CreateOrderInput{Items: []order.Item{{Name: "A", Price: 1, Quantity: 1}}})
	require.ErrorIs(t, err, failure)
	_, err = s.GetByID(ctx, 1)
	require.ErrorIs(t, err, failure)
	_, err = s.List(ctx)
	require.ErrorIs(t, err, failure)
	_, err = s.History(ctx, 1)
	require.ErrorIs(t, err, failure)
	for _, cause := range []error{failure, order.ErrInvalidStatusTransition} {
		s = service.NewOrderService(updateFailure{&fakeRepository{value: order.Order{ID: 1, Status: order.StatusNew}}, cause})
		_, err = s.UpdateStatus(ctx, 1, order.StatusProcessing)
		require.ErrorIs(t, err, cause)
	}
}
