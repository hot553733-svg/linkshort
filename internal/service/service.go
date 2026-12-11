// Package service — бизнес-логика создания коротких ссылок.
package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"

	"github.com/student/linkshort/internal/model"
	"github.com/student/linkshort/internal/shortcode"
)

var ErrInvalid = errors.New("invalid input")

var codeRe = regexp.MustCompile(`^[A-Za-z0-9_-]{3,32}$`)

// Коды, которые заняты служебными маршрутами.
var reserved = map[string]bool{"api": true, "health": true, "swagger": true}

type Store interface {
	Create(ctx context.Context, code, url string) (*model.Link, error)
	GetByCode(ctx context.Context, code string) (*model.Link, error)
	List(ctx context.Context) ([]model.Link, error)
	Delete(ctx context.Context, code string) error
}

type Service struct {
	Store
}

func New(s Store) *Service { return &Service{Store: s} }

// Shorten проверяет URL и создаёт ссылку. Если code пустой — генерирует его.
func (s *Service) Shorten(ctx context.Context, rawURL, code string) (*model.Link, error) {
	u, err := url.ParseRequestURI(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%w: url must be an absolute http(s) address", ErrInvalid)
	}

	if code != "" {
		if !codeRe.MatchString(code) || reserved[code] {
			return nil, fmt.Errorf("%w: code must be 3-32 chars (letters, digits, - _) and not reserved", ErrInvalid)
		}
		return s.Store.Create(ctx, code, rawURL)
	}

	for i := 0; i < 5; i++ {
		c, err := shortcode.Generate(6)
		if err != nil {
			return nil, err
		}
		l, err := s.Store.Create(ctx, c, rawURL)
		if errors.Is(err, model.ErrExists) {
			continue
		}
		return l, err
	}
	return nil, errors.New("could not generate a unique code")
}
