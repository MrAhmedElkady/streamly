package realtime

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

const redisChannel = "streamly:realtime"

// RedisBroker uses Redis pub/sub so several API instances share events.
type RedisBroker struct {
	client *redis.Client
}

func NewRedisBroker(client *redis.Client) *RedisBroker { return &RedisBroker{client: client} }

func (b *RedisBroker) Publish(ctx context.Context, payload []byte) error {
	return b.client.Publish(ctx, redisChannel, payload).Err()
}

func (b *RedisBroker) Run(ctx context.Context, fn func([]byte)) error {
	for ctx.Err() == nil {
		sub := b.client.Subscribe(ctx, redisChannel)
		ch := sub.Channel(redis.WithChannelSize(1024))
	loop:
		for {
			select {
			case msg, ok := <-ch:
				if !ok {
					break loop
				}
				fn([]byte(msg.Payload))
			case <-ctx.Done():
				break loop
			}
		}
		_ = sub.Close()
		if ctx.Err() == nil {
			time.Sleep(time.Second) // reconnect after Redis hiccups
		}
	}
	return nil
}
