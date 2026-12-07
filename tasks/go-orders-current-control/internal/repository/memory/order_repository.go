package memory

import (
	"context"
	"sync"

	"example.com/order-service/internal/order"
)

type OrderRepository struct {
	mu     sync.Mutex
	items  []order.Order
	nextID int64
}

func NewOrderRepository() *OrderRepository {
	return &OrderRepository{
		items:  make([]order.Order, 0),
		nextID: 1,
	}
}

func (r *OrderRepository) Create(ctx context.Context, value order.Order) (order.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return order.Order{}, err
	}
	value.ID = r.nextID
	r.nextID++
	r.items = append(r.items, clone(value))
	return clone(value), nil
}

func (r *OrderRepository) GetByID(ctx context.Context, id int64) (order.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return order.Order{}, err
	}
	for _, value := range r.items {
		if value.ID == id {
			return clone(value), nil
		}
	}
	return order.Order{}, order.ErrOrderNotFound
}

func (r *OrderRepository) List(ctx context.Context) ([]order.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result := make([]order.Order, 0, len(r.items))
	for _, value := range r.items {
		result = append(result, clone(value))
	}
	return result, nil
}

func (r *OrderRepository) Update(ctx context.Context, value order.Order) (order.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return order.Order{}, err
	}
	for i, current := range r.items {
		if current.ID == value.ID {
			if len(current.History) == 0 || len(value.History) != len(current.History)+1 || value.History[len(current.History)-1].Status != current.Status {
				return order.Order{}, order.ErrInvalidStatusTransition
			}
			r.items[i] = clone(value)
			return clone(value), nil
		}
	}
	return order.Order{}, order.ErrOrderNotFound
}

func clone(value order.Order) order.Order {
	value.Items = append([]order.Item{}, value.Items...)
	value.History = append([]order.StatusChange{}, value.History...)
	return value
}
