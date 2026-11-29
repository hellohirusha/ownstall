package ai

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

type Reservation interface {
	Reconcile(context.Context, int) error
}

type Limiter interface {
	Reserve(context.Context, string, int) (Reservation, error)
	Observe(context.Context, string, int, http.Header) error
}

type redisLimiter struct {
	client *redis.Client
	scope  string
}

type redisReservation struct {
	client   *redis.Client
	keys     []string
	reserved int
}

func NewRedisLimiter(client *redis.Client, scope string) Limiter {
	if client == nil {
		return nil
	}
	if strings.TrimSpace(scope) == "" {
		scope = "ownstall-groq"
	}
	return &redisLimiter{client: client, scope: scope}
}

// All processes using the same Groq organization must share scope and Redis.
func (l *redisLimiter) prefix(model string) string {
	sum := sha256.Sum256([]byte(l.scope + "\x00" + model))
	return fmt.Sprintf("ownstall:ai:{%x}", sum[:16])
}

var reserveQuota = redis.NewScript(`
local tokens = tonumber(ARGV[1])
local rpm = tonumber(ARGV[2])
local rpd = tonumber(ARGV[3])
local tpm = tonumber(ARGV[4])
local tpd = tonumber(ARGV[5])
local minuteWait = tonumber(ARGV[6])
local dayWait = tonumber(ARGV[7])

local wait = math.max(0, redis.call("PTTL", KEYS[3]))

local mr = tonumber(redis.call("HGET", KEYS[1], "r") or "0")
local mt = tonumber(redis.call("HGET", KEYS[1], "t") or "0")
local dr = tonumber(redis.call("HGET", KEYS[2], "r") or "0")
local dt = tonumber(redis.call("HGET", KEYS[2], "t") or "0")

if mr + 1 > rpm or mt + tokens > tpm then
    wait = math.max(wait, minuteWait)
end
if dr + 1 > rpd or dt + tokens > tpd then
    wait = math.max(wait, dayWait)
end

if wait > 0 then
    return wait
end

redis.call("HINCRBY", KEYS[1], "r", 1)
redis.call("HINCRBY", KEYS[1], "t", tokens)
redis.call("HINCRBY", KEYS[2], "r", 1)
redis.call("HINCRBY", KEYS[2], "t", tokens)

-- Retain completed windows briefly for late usage reconciliation.
redis.call("PEXPIRE", KEYS[1], minuteWait + 60000)
redis.call("PEXPIRE", KEYS[2], dayWait + 60000)

return 0
`)

var reconcileQuota = redis.NewScript(`
local delta = tonumber(ARGV[1])
for _, key in ipairs(KEYS) do
    if redis.call("EXISTS", key) == 1 then
        local current = tonumber(redis.call("HGET", key, "t") or "0")
        redis.call("HSET", key, "t", math.max(0, current + delta))
    end
end
return 1
`)

var extendCooldown = redis.NewScript(`
local delay = tonumber(ARGV[1])
if redis.call("PTTL", KEYS[1]) < delay then
    redis.call("SET", KEYS[1], "1", "PX", delay)
end
return 1
`)

func (l *redisLimiter) Reserve(
	ctx context.Context,
	model string,
	tokens int,
) (Reservation, error) {
	const (
		requestsPerMinute = 24
		requestsPerDay    = 900
		tokensPerMinute   = 7200
		tokensPerDay      = 180000
	)

	if tokens <= 0 || tokens > tokensPerMinute {
		return nil, fmt.Errorf(
			"ai: request exceeds the local token allowance; shorten the input",
		)
	}

	prefix := l.prefix(model)

	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		now := time.Now().UTC()
		ms := now.UnixMilli()

		minuteWait := int64(60000) - ms%60000
		dayWait := int64(86400000) - ms%86400000

		keys := []string{
			fmt.Sprintf("%s:m:%d", prefix, now.Unix()/60),
			fmt.Sprintf("%s:d:%d", prefix, now.Unix()/86400),
			prefix + ":cooldown",
		}

		waitMS, err := reserveQuota.Run(
			ctx,
			l.client,
			keys,
			tokens,
			requestsPerMinute,
			requestsPerDay,
			tokensPerMinute,
			tokensPerDay,
			minuteWait,
			dayWait,
		).Int64()
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrLimiterUnavailable, err)
		}

		if waitMS == 0 {
			return &redisReservation{
				client:   l.client,
				keys:     keys[:2],
				reserved: tokens,
			}, nil
		}

		if err := waitForQuota(ctx, time.Duration(waitMS)*time.Millisecond); err != nil {
			return nil, err
		}
	}
}

func (r *redisReservation) Reconcile(ctx context.Context, used int) error {
	// Missing usage is ambiguous. Keep the reservation rather than
	// assuming the failed attempt used no tokens.
	if used <= 0 {
		return nil
	}

	return reconcileQuota.Run(
		ctx,
		r.client,
		r.keys,
		used-r.reserved,
	).Err()
}

func (l *redisLimiter) Observe(
	ctx context.Context,
	model string,
	status int,
	headers http.Header,
) error {
	delay := parseRetryAfter(headers)

	if status == http.StatusTooManyRequests && delay <= 0 {
		delay = time.Minute
	}

	if strings.TrimSpace(headers.Get("X-Ratelimit-Remaining-Tokens")) == "0" {
		delay = max(delay, resetDuration(
			headers.Get("X-Ratelimit-Reset-Tokens"),
			time.Minute,
		))
	}

	if strings.TrimSpace(headers.Get("X-Ratelimit-Remaining-Requests")) == "0" {
		delay = max(delay, resetDuration(
			headers.Get("X-Ratelimit-Reset-Requests"),
			24*time.Hour,
		))
	}

	if delay <= 0 {
		return nil
	}

	return extendCooldown.Run(
		ctx,
		l.client,
		[]string{l.prefix(model) + ":cooldown"},
		max(int64(1), delay.Milliseconds()),
	).Err()
}

func resetDuration(raw string, fallback time.Duration) time.Duration {
	raw = strings.TrimSpace(raw)
	if d, err := time.ParseDuration(raw); err == nil && d > 0 {
		return d
	}
	if seconds, err := strconv.ParseInt(raw, 10, 32); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	return fallback
}

func waitForQuota(ctx context.Context, delay time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= delay {
		return fmt.Errorf(
			"%w; retry in about %.0f seconds",
			ErrRateLimited,
			delay.Seconds(),
		)
	}

	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
