package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/UsernameAL/antiCheat-backend/internal/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	pool    *pgxpool.Pool
	Queries *db.Queries
}

func New(pool *pgxpool.Pool) Store {
	return Store{pool: pool, Queries: db.New(pool)}
}

func (s Store) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

func NewID(prefix string) string {
	return prefix + "_" + strings.ReplaceAll(uuid.NewString(), "-", "")
}

func JSON(value any) []byte {
	if value == nil {
		return []byte("{}")
	}
	bytes, err := json.Marshal(value)
	if err != nil {
		return []byte("{}")
	}
	return bytes
}

func JSONArray(value any) []byte {
	if value == nil {
		return []byte("[]")
	}
	bytes, err := json.Marshal(value)
	if err != nil {
		return []byte("[]")
	}
	return bytes
}

func (s Store) Exec(ctx context.Context, sql string, args ...any) error {
	_, err := s.pool.Exec(ctx, sql, args...)
	return err
}

func (s Store) QueryOne(ctx context.Context, sql string, args ...any) (map[string]any, error) {
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		if rows.Err() != nil {
			return nil, rows.Err()
		}
		return nil, pgx.ErrNoRows
	}
	item, err := scanRow(rows)
	if err != nil {
		return nil, err
	}
	return item, rows.Err()
}

func (s Store) QueryMany(ctx context.Context, sql string, args ...any) ([]map[string]any, error) {
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		item, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s Store) WithTx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func scanRow(rows pgx.Rows) (map[string]any, error) {
	values, err := rows.Values()
	if err != nil {
		return nil, err
	}
	fields := rows.FieldDescriptions()
	item := map[string]any{}
	for i, field := range fields {
		item[string(field.Name)] = normalize(values[i])
	}
	return item, nil
}

func normalize(value any) any {
	switch v := value.(type) {
	case []byte:
		if len(v) == 0 {
			return ""
		}
		var decoded any
		if json.Unmarshal(v, &decoded) == nil {
			return decoded
		}
		return string(v)
	case time.Time:
		return v.UTC().Format(time.RFC3339Nano)
	default:
		return v
	}
}

func IsNotFound(err error) bool {
	return errors.Is(err, pgx.ErrNoRows)
}

func IsConflict(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return false
}

func ErrStateConflict(resource string) error {
	return fmt.Errorf("%s state conflict", resource)
}
