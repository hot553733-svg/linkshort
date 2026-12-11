// Package broker — обмен сообщениями через RabbitMQ.
package broker

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/student/linkshort/internal/model"
)

const QueueName = "visits"

type Rabbit struct {
	conn *amqp.Connection
	pub  *amqp.Channel
	mu   sync.Mutex // канал публикации используется из многих горутин
}

// Connect подключается к RabbitMQ (с повторными попытками) и объявляет очередь.
func Connect(ctx context.Context, url string) (*Rabbit, error) {
	var (
		conn *amqp.Connection
		err  error
	)
	for i := 0; i < 30; i++ {
		conn, err = amqp.Dial(url)
		if err == nil {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	if err != nil {
		return nil, fmt.Errorf("rabbitmq unavailable: %w", err)
	}

	pub, err := conn.Channel()
	if err != nil {
		conn.Close()
		return nil, err
	}
	if _, err := pub.QueueDeclare(QueueName, true, false, false, false, nil); err != nil {
		conn.Close()
		return nil, err
	}
	return &Rabbit{conn: conn, pub: pub}, nil
}

// Publish отправляет событие перехода в очередь.
func (r *Rabbit) Publish(ctx context.Context, ev model.VisitEvent) error {
	body, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pub.PublishWithContext(ctx, "", QueueName, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		Body:         body,
	})
}

// Consume возвращает канал входящих сообщений.
func (r *Rabbit) Consume() (<-chan amqp.Delivery, error) {
	ch, err := r.conn.Channel()
	if err != nil {
		return nil, err
	}
	if err := ch.Qos(10, 0, false); err != nil {
		return nil, err
	}
	return ch.Consume(QueueName, "", false, false, false, false, nil)
}

func (r *Rabbit) Close() error {
	r.pub.Close()
	return r.conn.Close()
}
