package cached

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"ledger/internal/domain"

	"github.com/redis/go-redis/v9"
)

const cacheTimeout = 100 * time.Millisecond

type Store struct {
	domain.Repository
	client *redis.Client
}

func New(repo domain.Repository, client *redis.Client) *Store {
	return &Store{Repository: repo, client: client}
}

var _ domain.Repository = (*Store)(nil)

func revisionKey(version, name, owner string, revision int64, suffix string) string {
	return fmt.Sprintf("ledger:%s:%s:%s:%d%s", version, name, owner, revision, suffix)
}

func loadSnapshot[T any](ctx context.Context, s *Store, owner, name, suffix string, ttl time.Duration, load func(context.Context) (domain.Snapshot[T], error)) (domain.Snapshot[T], error) {
	if s.client == nil {
		return load(ctx)
	}
	revision, err := s.Repository.Revision(ctx, owner)
	if err != nil {
		return domain.Snapshot[T]{}, err
	}
	key := func(rev int64) string { return revisionKey("v1", name, owner, rev, suffix) }
	if items, ok := readJSON[[]T](ctx, s.client, key(revision), name); ok && items != nil {
		return domain.Snapshot[T]{Revision: revision, Items: items}, nil
	}
	snapshot, err := load(ctx)
	if err == nil {
		writeJSON(ctx, s.client, key(snapshot.Revision), name, snapshot.Items, ttl)
	}
	return snapshot, err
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
