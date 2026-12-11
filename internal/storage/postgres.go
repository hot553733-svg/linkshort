// Package storage — работа с базой данных PostgreSQL.
package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"

	"github.com/student/linkshort/internal/model"
)

type Postgres struct {
	db *sql.DB
}

// NewPostgres подключается к БД, при необходимости ожидая её запуска.
func NewPostgres(ctx context.Context, dsn string) (*Postgres, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}
	for i := 0; i < 30; i++ {
		pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		err = db.PingContext(pctx)
		cancel()
		if err == nil {
			return &Postgres{db: db}, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return nil, fmt.Errorf("database unavailable: %w", err)
}

func (p *Postgres) Close() error { return p.db.Close() }

// Migrate создаёт таблицу, если её ещё нет.
func (p *Postgres) Migrate(ctx context.Context) error {
	_, err := p.db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS links (
			id         BIGSERIAL PRIMARY KEY,
			code       TEXT UNIQUE NOT NULL,
			url        TEXT NOT NULL,
			clicks     BIGINT NOT NULL DEFAULT 0,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`)
	return err
}

func (p *Postgres) Create(ctx context.Context, code, url string) (*model.Link, error) {
	var l model.Link
	err := p.db.QueryRowContext(ctx,
		`INSERT INTO links (code, url) VALUES ($1, $2)
		 RETURNING id, code, url, clicks, created_at`, code, url,
	).Scan(&l.ID, &l.Code, &l.URL, &l.Clicks, &l.CreatedAt)
	if err != nil {
		var pe *pq.Error
		if errors.As(err, &pe) && pe.Code == "23505" {
			return nil, model.ErrExists
		}
		return nil, err
	}
	return &l, nil
}

func (p *Postgres) GetByCode(ctx context.Context, code string) (*model.Link, error) {
	var l model.Link
	err := p.db.QueryRowContext(ctx,
		`SELECT id, code, url, clicks, created_at FROM links WHERE code = $1`, code,
	).Scan(&l.ID, &l.Code, &l.URL, &l.Clicks, &l.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, model.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &l, nil
}

func (p *Postgres) List(ctx context.Context) ([]model.Link, error) {
	rows, err := p.db.QueryContext(ctx,
		`SELECT id, code, url, clicks, created_at FROM links ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	links := []model.Link{}
	for rows.Next() {
		var l model.Link
		if err := rows.Scan(&l.ID, &l.Code, &l.URL, &l.Clicks, &l.CreatedAt); err != nil {
			return nil, err
		}
		links = append(links, l)
	}
	return links, rows.Err()
}

func (p *Postgres) Delete(ctx context.Context, code string) error {
	res, err := p.db.ExecContext(ctx, `DELETE FROM links WHERE code = $1`, code)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}

// IncrementClicks увеличивает счётчик переходов (вызывается воркерами).
func (p *Postgres) IncrementClicks(ctx context.Context, code string) error {
	res, err := p.db.ExecContext(ctx, `UPDATE links SET clicks = clicks + 1 WHERE code = $1`, code)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.ErrNotFound
	}
	return nil
}
