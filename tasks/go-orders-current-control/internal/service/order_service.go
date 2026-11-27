package service

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"example.com/order-service/internal/order"
)

type OrderService struct {
	mu         sync.Mutex
	repository order.Repository
}

func NewOrderService(repository order.Repository) *OrderService {
	return &OrderService{repository: repository}
}

func (s *OrderService) Create(ctx context.Context, input order.CreateOrderInput) (order.Order, error) {
	if len(input.Items) == 0 {
		return order.Order{}, fmt.Errorf("%w: items are required", order.ErrInvalidOrder)
	}
	var total int64
	for i, item := range input.Items {
		if strings.TrimSpace(item.Name) == "" || item.Quantity <= 0 || item.Price <= 0 {
			return order.Order{}, fmt.Errorf("%w: item %d requires name, positive quantity and price", order.ErrInvalidOrder, i)
		}
		if item.Price > (math.MaxInt64-total)/int64(item.Quantity) {
			return order.Order{}, fmt.Errorf("%w: total price overflows int64", order.ErrInvalidOrder)
		}
		total += item.Price * int64(item.Quantity)
	}
	now := time.Now().UTC()
	value := order.Order{Items: append([]order.Item{}, input.Items...), TotalPrice: total,
		Status: order.StatusNew, CreatedAt: now,
		History: []order.StatusChange{{Status: order.StatusNew, ChangedAt: now}}}
	result, err := s.repository.Create(ctx, value)
	if err != nil {
		return order.Order{}, fmt.Errorf("create order: %w", err)
	}
	return result, nil
}

func (s *OrderService) GetByID(ctx context.Context, id int64) (order.Order, error) {
	if id <= 0 {
		return order.Order{}, fmt.Errorf("%w: ID must be positive", order.ErrInvalidOrder)
	}
	value, err := s.repository.GetByID(ctx, id)
	if err != nil {
		return order.Order{}, fmt.Errorf("get order: %w", err)
	}
	return value, nil
}

func (s *OrderService) List(ctx context.Context) ([]order.Order, error) {
	values, err := s.repository.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list orders: %w", err)
	}
	if values == nil {
		values = []order.Order{}
	}
	return values, nil
}

func (s *OrderService) UpdateStatus(ctx context.Context, id int64, status order.Status) (order.Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	switch status {
	case order.StatusNew, order.StatusProcessing, order.StatusCompleted, order.StatusCancelled:
	default:
		return order.Order{}, order.ErrInvalidStatus
	}
	value, err := s.GetByID(ctx, id)
	if err != nil {
		return order.Order{}, err
	}
	previous := value.Status
	allowed := previous == order.StatusNew && (status == order.StatusProcessing || status == order.StatusCancelled) ||
		previous == order.StatusProcessing && (status == order.StatusCompleted || status == order.StatusCancelled)
	if !allowed {
		return order.Order{}, order.ErrInvalidStatusTransition
	}
	now := time.Now().UTC()
	if len(value.History) > 0 && now.Before(value.History[len(value.History)-1].ChangedAt) {
		now = value.History[len(value.History)-1].ChangedAt
	}
	value.Status = status
	value.History = append(append([]order.StatusChange{}, value.History...), order.StatusChange{Status: status, ChangedAt: now})
	result, err := s.repository.Update(ctx, value)
	if err != nil {
		return order.Order{}, fmt.Errorf("update order: %w", err)
	}
	return result, nil
}

func (s *OrderService) History(ctx context.Context, id int64) ([]order.StatusChange, error) {
	value, err := s.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return append([]order.StatusChange{}, value.History...), nil
}
