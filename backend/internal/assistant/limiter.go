package assistant

import (
	"context"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
)

// RedisLimiter is a Limiter in Redis, shared by every replica.
type RedisLimiter struct{ Client *goredis.Client }

// Allow counts in a fixed window: simple, and close enough for a chat.
func (l RedisLimiter) Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
	pipe := l.Client.TxPipeline()
	n := pipe.Incr(ctx, key)
	pipe.ExpireNX(ctx, key, window)
	if _, err := pipe.Exec(ctx); err != nil {
		return false, err
	}
	return n.Val() <= int64(limit), nil
}

// unlockScript deletes the lock only if it's still ours.
var unlockScript = goredis.NewScript(`if redis.call("get", KEYS[1]) == ARGV[1] then return redis.call("del", KEYS[1]) end return 0`)

func (l RedisLimiter) Lock(ctx context.Context, key string, ttl time.Duration) (func(), bool, error) {
	val := uuid.NewString()
	ok, err := l.Client.SetNX(ctx, key, val, ttl).Result()
	if err != nil || !ok {
		return nil, false, err
	}
	return func() { unlockScript.Run(context.WithoutCancel(ctx), l.Client, []string{key}, val) }, true, nil
}
