package cached

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

const cacheTimeout = 100 * time.Millisecond

type cacheVersion struct {
	namespace  string
	generation atomic.Uint64
}

func newCacheVersion() *cacheVersion {
	return &cacheVersion{namespace: rand.Text()}
}

func (v *cacheVersion) key(prefix string) string {
	return fmt.Sprintf("%s:%s:%d", prefix, v.namespace, v.generation.Load())
}

func (v *cacheVersion) invalidate() {
	v.generation.Add(1)
}

func readJSON[T any](ctx context.Context, client *redis.Client, key, name string) (T, bool) {
	var value T
	if client == nil {
		return value, false
	}
	cacheCtx, cancel := context.WithTimeout(ctx, cacheTimeout)
	defer cancel()
	encoded, err := client.Get(cacheCtx, key).Result()
	if errors.Is(err, redis.Nil) {
		return value, false
	}
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("read %s cache: %v", name, err)
		}
		return value, false
	}
	if err := json.Unmarshal([]byte(encoded), &value); err != nil {
		log.Printf("decode %s cache: %v", name, err)
		return value, false
	}
	return value, true
}

func writeJSON[T any](ctx context.Context, client *redis.Client, key, name string, value T, ttl time.Duration) {
	if client == nil {
		return
	}
	data, err := json.Marshal(value)
	if err != nil {
		log.Printf("encode %s cache: %v", name, err)
		return
	}
	cacheCtx, cancel := context.WithTimeout(ctx, cacheTimeout)
	defer cancel()
	if err := client.Set(cacheCtx, key, data, ttl).Err(); err != nil && ctx.Err() == nil {
		log.Printf("write %s cache: %v", name, err)
	}
}
