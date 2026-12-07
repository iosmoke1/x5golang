package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"example.com/order-service/internal/order"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"
)

type OrderRepository struct {
	db *sqlx.DB
}

func Open(ctx context.Context, dsn string) (*OrderRepository, error) {
	db, err := sqlx.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return &OrderRepository{db: db}, nil
}

func (r *OrderRepository) Close() error { return r.db.Close() }

func (r *OrderRepository) Create(ctx context.Context, value order.Order) (order.Order, error) {
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return order.Order{}, err
	}
	defer tx.Rollback()
	err = tx.QueryRowxContext(ctx,
		`INSERT INTO orders(total_price, status, created_at) VALUES ($1,$2,$3) RETURNING id`,
		value.TotalPrice, value.Status, value.CreatedAt).Scan(&value.ID)
	if err != nil {
		return order.Order{}, err
	}
	for _, item := range value.Items {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO order_items(order_id,name,quantity,price) VALUES ($1,$2,$3,$4)`,
			value.ID, item.Name, item.Quantity, item.Price); err != nil {
			return order.Order{}, err
		}
	}
	for _, change := range value.History {
		if err := insertHistory(ctx, tx, value.ID, change); err != nil {
			return order.Order{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return order.Order{}, err
	}
	return value, nil
}

func (r *OrderRepository) GetByID(ctx context.Context, id int64) (order.Order, error) {
	tx, err := r.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return order.Order{}, err
	}
	defer tx.Rollback()
	var value order.Order
	err = tx.GetContext(ctx, &value, `SELECT id,total_price,status,created_at FROM orders WHERE id=$1`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return order.Order{}, order.ErrOrderNotFound
	}
	if err != nil {
		return order.Order{}, err
	}
	if err := loadDetails(ctx, tx, &value); err != nil {
		return order.Order{}, err
	}
	if err := tx.Commit(); err != nil {
		return order.Order{}, err
	}
	return value, nil
}

func (r *OrderRepository) List(ctx context.Context) ([]order.Order, error) {
	tx, err := r.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	values := make([]order.Order, 0)
	if err := tx.SelectContext(ctx, &values, `SELECT id,total_price,status,created_at FROM orders ORDER BY id`); err != nil {
		return nil, err
	}
	for i := range values {
		if err := loadDetails(ctx, tx, &values[i]); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return values, nil
}

func (r *OrderRepository) Update(ctx context.Context, value order.Order) (order.Order, error) {
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return order.Order{}, err
	}
	defer tx.Rollback()
	var current order.Order
	err = tx.GetContext(ctx, &current, `SELECT id,total_price,status,created_at FROM orders WHERE id=$1 FOR UPDATE`, value.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return order.Order{}, order.ErrOrderNotFound
	}
	if err != nil {
		return order.Order{}, err
	}
	if err := loadDetails(ctx, tx, &current); err != nil {
		return order.Order{}, err
	}
	if len(current.History) == 0 || len(value.History) != len(current.History)+1 || value.History[len(current.History)-1].Status != current.Status {
		return order.Order{}, order.ErrInvalidStatusTransition
	}
	change := value.History[len(value.History)-1]
	if change.ChangedAt.Before(current.History[len(current.History)-1].ChangedAt) {
		change.ChangedAt = current.History[len(current.History)-1].ChangedAt
	}
	if _, err := tx.ExecContext(ctx, `UPDATE orders SET status=$1 WHERE id=$2`, value.Status, value.ID); err != nil {
		return order.Order{}, err
	}
	if err := insertHistory(ctx, tx, value.ID, change); err != nil {
		return order.Order{}, err
	}
	if err := tx.Commit(); err != nil {
		return order.Order{}, err
	}
	current.Status = value.Status
	current.History = append(current.History, change)
	return current, nil
}

func loadDetails(ctx context.Context, tx *sqlx.Tx, value *order.Order) error {
	value.Items = make([]order.Item, 0)
	value.History = make([]order.StatusChange, 0)
	if err := tx.SelectContext(ctx, &value.Items, `SELECT name,quantity,price FROM order_items WHERE order_id=$1 ORDER BY id`, value.ID); err != nil {
		return err
	}
	return tx.SelectContext(ctx, &value.History, `SELECT status,changed_at FROM order_status_history WHERE order_id=$1 ORDER BY id`, value.ID)
}

func insertHistory(ctx context.Context, tx *sqlx.Tx, id int64, change order.StatusChange) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO order_status_history(order_id,status,changed_at) VALUES ($1,$2,$3)`, id, change.Status, change.ChangedAt)
	return err
}
