package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// querier is what a database and a transaction have in common.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// each calls visit for every row of a query.
func each(ctx context.Context, q querier, visit func(*sql.Rows) error, query string, args ...any) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := visit(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// collect returns every row of a query, and an empty list when there is none.
func collect[T any](
	ctx context.Context, q querier, scan func(*sql.Rows) (T, error), query string, args ...any,
) ([]T, error) {
	result := []T{}
	err := each(ctx, q, func(rows *sql.Rows) error {
		item, err := scan(rows)
		result = append(result, item)
		return err
	}, query, args...)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// conditions builds a WHERE clause.
type conditions struct {
	clauses []string
	args    []any
}

// Clauses that several queries use.
const (
	ofDevice = "device_id = ?"
	ofTier   = "tier = ?"
	atSince  = "at >= ?"
	atUntil  = "at <= ?"
)

// add requires clause when it applies.
func (c *conditions) add(applies bool, clause string, args ...any) {
	if applies {
		c.clauses = append(c.clauses, clause)
		c.args = append(c.args, args...)
	}
}

func (c *conditions) where() string {
	if len(c.clauses) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(c.clauses, " AND ")
}

// placeholders returns "?, ?, ?" for count values.
func placeholders(count int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", count), ", ")
}

// limitClause limits a query to count rows. Zero or less means all.
func limitClause(count int) string {
	if count <= 0 {
		return ""
	}
	return fmt.Sprintf(" LIMIT %d", count)
}

// requireRow returns ErrNotFound when a statement touched nothing.
func requireRow(result sql.Result, what, id string) error {
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return notFound(what, id)
	}
	return nil
}

func notFound(what, id string) error {
	return fmt.Errorf("%s %q is unknown: %w", what, id, model.ErrNotFound)
}

// aboutDevice says which device of several an error is about.
func aboutDevice(id string, err error) error {
	return fmt.Errorf("%s %q: %w", deviceNoun, id, err)
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", model.ErrInvalid, fmt.Sprintf(format, args...))
}

// nanos encodes a time as Unix nanoseconds, and an unset one as 0.
func nanos(at time.Time) int64 {
	if at.IsZero() {
		return 0
	}
	return at.UnixNano()
}

// timeColumn scans what nanos encoded, as UTC.
type timeColumn struct{ target *time.Time }

func (c timeColumn) Scan(value any) error {
	encoded, ok := value.(int64)
	if !ok {
		return fmt.Errorf("a time is stored as %T", value)
	}
	*c.target = time.Time{}
	if encoded != 0 {
		*c.target = time.Unix(0, encoded).UTC()
	}
	return nil
}

// jsonValue encodes a list or object. An empty one is stored as "".
func jsonValue(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	if text := string(encoded); text != "null" && text != "[]" {
		return text, nil
	}
	return "", nil
}

// jsonColumn scans what jsonValue encoded, leaving the target alone for "".
type jsonColumn struct{ target any }

func (c jsonColumn) Scan(value any) error {
	text, ok := value.(string)
	if !ok {
		return fmt.Errorf("JSON is stored as %T", value)
	}
	if text == "" {
		return nil
	}
	return json.Unmarshal([]byte(text), c.target)
}

// latest drops repeated items with the same key, keeping the newest in the place
// of the first.
func latest[T any, K comparable](items []T, key func(T) K, at func(T) time.Time) []T {
	result := make([]T, 0, len(items))
	positions := make(map[K]int, len(items))
	for _, item := range items {
		position, repeated := positions[key(item)]
		switch {
		case !repeated:
			positions[key(item)] = len(result)
			result = append(result, item)
		case !at(item).Before(at(result[position])):
			result[position] = item
		}
	}
	return result
}
