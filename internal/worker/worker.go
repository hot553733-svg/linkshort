// Package worker — пул горутин, обрабатывающих события из очереди.
package worker

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/student/linkshort/internal/model"
)

type Counter interface {
	IncrementClicks(ctx context.Context, code string) error
}

type VisitLogger interface {
	Append(ev model.VisitEvent) error
}

// Run запускает n воркеров и блокируется, пока они не завершатся
// (по отмене контекста или закрытию канала).
func Run(ctx context.Context, n int, in <-chan amqp.Delivery, c Counter, l VisitLogger) {
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case d, ok := <-in:
					if !ok {
						return
					}
					handle(ctx, d, c, l)
				}
			}
		}()
	}
	wg.Wait()
}

func handle(ctx context.Context, d amqp.Delivery, c Counter, l VisitLogger) {
	var ev model.VisitEvent
	if err := json.Unmarshal(d.Body, &ev); err != nil {
		slog.Error("bad message dropped", "err", err)
		_ = d.Nack(false, false)
		return
	}
	if err := c.IncrementClicks(ctx, ev.Code); err != nil {
		if errors.Is(err, model.ErrNotFound) { // ссылку уже удалили
			_ = d.Ack(false)
			return
		}
		slog.Error("increment failed, requeue", "err", err)
		_ = d.Nack(false, true)
		return
	}
	if err := l.Append(ev); err != nil {
		slog.Error("visit log write failed", "err", err)
	}
	_ = d.Ack(false)
}
