package ai

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestQuotaWaitHonorsContext(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := waitForQuota(ctx, time.Minute); !errors.Is(err, ErrRateLimited) {
		t.Fatal(err)
	}
	cancel()
	if err := waitForQuota(ctx, time.Minute); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestResetDuration(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want time.Duration
	}{{"2m3s", 123 * time.Second}, {"5", 5 * time.Second}, {"invalid", time.Minute}, {"-1", time.Minute}} {
		if got := resetDuration(tc.raw, time.Minute); got != tc.want {
			t.Fatalf("%s: %s", tc.raw, got)
		}
	}
}

func testRedis(t *testing.T) *redis.Client {
	t.Helper()
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("set TEST_REDIS_URL to run real Redis quota tests")
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	c := redis.NewClient(opts)
	t.Cleanup(func() { _ = c.Close() })
	if err := c.Ping(context.Background()).Err(); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestRedisAtomicQuotaAcrossClients(t *testing.T) {
	c := testRedis(t)
	// Fixed test keys avoid minute-boundary flakes and never touch application keys.
	prefix := fmt.Sprintf("ownstall:ai:test:{%d}", time.Now().UnixNano())
	keys := []string{prefix + ":m", prefix + ":d", prefix + ":cooldown"}
	t.Cleanup(func() { _ = c.Del(context.Background(), keys...).Err() })
	var admitted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			wait, err := reserveQuota.Run(context.Background(), c, keys, 100, 24, 900, 7200, 180000, 60000, 86400000).Int64()
			if err != nil {
				t.Error(err)
				return
			}
			if wait == 0 {
				admitted.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := admitted.Load(); got != 24 {
		t.Fatalf("admitted=%d, want24", got)
	}
	if n := c.HGet(context.Background(), keys[0], "t").Val(); n != "2400" {
		t.Fatalf("tokens=%s", n)
	}
	r := redisReservation{client: c, keys: keys[:2], reserved: 100}
	if err := r.Reconcile(context.Background(), 40); err != nil {
		t.Fatal(err)
	}
	if n := c.HGet(context.Background(), keys[0], "t").Val(); n != "2340" {
		t.Fatalf("reconciled tokens=%s", n)
	}
}

func TestRedisCooldownSharedBetweenReplicas(t *testing.T) {
	c := testRedis(t)
	scope := fmt.Sprintf("test-%d", time.Now().UnixNano())
	first := NewRedisLimiter(c, scope)
	second := NewRedisLimiter(c, scope)
	h := http.Header{}
	h.Set("Retry-After", "600")
	if err := first.Observe(context.Background(), defaultGroqModel, 429, h); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.Del(context.Background(), first.(*redisLimiter).prefix(defaultGroqModel)+":cooldown").Err()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := second.Reserve(ctx, defaultGroqModel, 100); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("shared cooldown: %v", err)
	}
	if NewRedisLimiter(nil, scope) != nil {
		t.Fatal("nil Redis enabled limiter")
	}
}
