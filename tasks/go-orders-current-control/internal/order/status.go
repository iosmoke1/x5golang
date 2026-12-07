package order

import "context"

type StatusValidator interface {
	Validate(context.Context, Status, Status) error
}

type LocalStatusValidator struct{}

func (LocalStatusValidator) Validate(ctx context.Context, from, to Status) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	switch to {
	case StatusNew, StatusProcessing, StatusCompleted, StatusCancelled:
	default:
		return ErrInvalidStatus
	}
	if from == StatusNew && (to == StatusProcessing || to == StatusCancelled) || from == StatusProcessing && (to == StatusCompleted || to == StatusCancelled) {
		return nil
	}
	return ErrInvalidStatusTransition
}
