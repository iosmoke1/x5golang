package service

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"example.com/order-service/internal/order"
)

type OrderService struct {
	repository order.Repository
	validator  order.StatusValidator
}

func NewOrderService(repository order.Repository, validators ...order.StatusValidator) *OrderService {
	var validator order.StatusValidator = order.LocalStatusValidator{}
	if len(validators) > 0 {
		validator = validators[0]
	}
	return &OrderService{repository: repository, validator: validator}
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
	switch status {
	case order.StatusNew, order.StatusProcessing, order.StatusCompleted, order.StatusCancelled:
	default:
		return order.Order{}, order.ErrInvalidStatus
	}
	value, err := s.GetByID(ctx, id)
	if err != nil {
		return order.Order{}, err
	}
	if err := s.validator.Validate(ctx, value.Status, status); err != nil {
		return order.Order{}, err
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
