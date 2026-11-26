package notifications

import (
	"context"
	"errors"

	"github.com/redis/go-redis/v9"
)

// RedisSubscriber adapts Redis Pub/Sub to a channel of raw JSON payloads.
type RedisSubscriber struct {
	client *redis.Client
}

func NewRedisSubscriber(client *redis.Client) *RedisSubscriber {
	return &RedisSubscriber{client: client}
}

func (s *RedisSubscriber) Subscribe(ctx context.Context, channel string) (<-chan []byte, func(), error) {
	if s == nil || s.client == nil {
		return nil, nil, errors.New("notifications: redis is not configured")
	}
	pubsub := s.client.Subscribe(ctx, channel)
	if _, err := pubsub.Receive(ctx); err != nil {
		_ = pubsub.Close()
		return nil, nil, err
	}

	out := make(chan []byte)
	go func() {
		defer close(out)
		for message := range pubsub.Channel() {
			select {
			case out <- []byte(message.Payload):
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, func() { _ = pubsub.Close() }, nil
}
