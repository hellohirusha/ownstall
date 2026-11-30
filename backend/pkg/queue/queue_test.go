package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

type fakeConsumerStore struct {
	pop  func(context.Context) *redis.StringSliceCmd
	add  func(context.Context, string, ...redis.Z) *redis.IntCmd
	push func(context.Context, string, ...interface{}) *redis.IntCmd
}

func (s *fakeConsumerStore) BRPop(ctx context.Context, _ time.Duration, _ ...string) *redis.StringSliceCmd {
	return s.pop(ctx)
}

func (s *fakeConsumerStore) ZAdd(ctx context.Context, key string, values ...redis.Z) *redis.IntCmd {
	return s.add(ctx, key, values...)
}

func (s *fakeConsumerStore) LPush(ctx context.Context, key string, values ...interface{}) *redis.IntCmd {
	return s.push(ctx, key, values...)
}

func (s *fakeConsumerStore) ZRangeArgs(context.Context, redis.ZRangeArgs) *redis.StringSliceCmd {
	panic("unexpected scheduled queue read")
}

func (s *fakeConsumerStore) Eval(context.Context, string, []string, ...interface{}) *redis.Cmd {
	panic("unexpected scheduled queue promotion")
}

func TestSubscribeDrainsPoppedJobBeforeStopping(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store := &fakeConsumerStore{}
	popCount := 0
	store.pop = func(context.Context) *redis.StringSliceCmd {
		popCount++
		return redis.NewStringSliceResult([]string{QueueEmail, `{"id":"job-1","max_retries":3}`}, nil)
	}
	started := make(chan context.Context, 1)
	release := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		subscribe(ctx, store, QueueEmail, func(jobCtx context.Context, _ *Job) error {
			started <- jobCtx
			<-release
			return nil
		})
	}()
	jobCtx := <-started
	cancel()
	if jobCtx.Err() != nil {
		t.Errorf("shutdown canceled the active job: %v", jobCtx.Err())
	}
	deadline, ok := jobCtx.Deadline()
	if !ok || time.Until(deadline) > jobProcessingTimeout {
		t.Error("active job does not have a bounded processing deadline")
	}
	select {
	case <-done:
		t.Error("consumer stopped before its active job completed")
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("consumer did not stop after draining its active job")
	}
	if popCount != 1 {
		t.Fatalf("dequeued %d jobs after shutdown, want exactly one", popCount)
	}
}

func TestSubscribePersistsFailureAfterShutdown(t *testing.T) {
	for _, tc := range []struct {
		name     string
		attempts int
		wantKey  string
	}{
		{name: "retry", wantKey: QueueEmail + ":scheduled"},
		{name: "dead letter", attempts: 2, wantKey: QueueEmail + ":dead"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			store := &fakeConsumerStore{}
			job := Job{ID: "job-1", Attempts: tc.attempts, MaxRetries: 3}
			encoded, err := json.Marshal(job)
			if err != nil {
				t.Fatal(err)
			}
			popCount := 0
			store.pop = func(context.Context) *redis.StringSliceCmd {
				popCount++
				cancel()
				return redis.NewStringSliceResult([]string{QueueEmail, string(encoded)}, nil)
			}
			persisted := false
			checkPersist := func(persistCtx context.Context, key, raw string) {
				persisted = true
				if persistCtx.Err() != nil {
					t.Fatalf("retry persistence inherited cancellation: %v", persistCtx.Err())
				}
				deadline, ok := persistCtx.Deadline()
				if !ok || time.Until(deadline) > jobPersistenceTimeout {
					t.Fatal("retry persistence is not bounded")
				}
				if key != tc.wantKey {
					t.Fatalf("persisted to %q, want %q", key, tc.wantKey)
				}
				var saved Job
				if err := json.Unmarshal([]byte(raw), &saved); err != nil {
					t.Fatal(err)
				}
				if saved.ID != job.ID || saved.Attempts != tc.attempts+1 {
					t.Fatalf("unexpected persisted job: %+v", saved)
				}
				if tc.attempts == 0 && time.Until(saved.RunAt) < 29*time.Second {
					t.Fatal("failed job did not retain its retry backoff")
				}
			}
			store.add = func(persistCtx context.Context, key string, values ...redis.Z) *redis.IntCmd {
				checkPersist(persistCtx, key, values[0].Member.(string))
				return redis.NewIntResult(1, nil)
			}
			store.push = func(persistCtx context.Context, key string, values ...interface{}) *redis.IntCmd {
				checkPersist(persistCtx, key, values[0].(string))
				return redis.NewIntResult(1, nil)
			}
			subscribe(ctx, store, QueueEmail, func(jobCtx context.Context, _ *Job) error {
				if jobCtx.Err() != nil {
					t.Fatal("popped job inherited shutdown cancellation")
				}
				return errors.New("provider unavailable")
			})
			if !persisted || popCount != 1 {
				t.Fatalf("persisted = %v, dequeued jobs = %d", persisted, popCount)
			}
		})
	}
}

func TestSubscribeDoesNotDequeueAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	store := &fakeConsumerStore{pop: func(context.Context) *redis.StringSliceCmd {
		t.Fatal("consumer dequeued after shutdown")
		return nil
	}}
	subscribe(ctx, store, QueueEmail, func(context.Context, *Job) error {
		t.Fatal("consumer processed a job after shutdown")
		return nil
	})
}

func TestConcurrentScheduledPromotionDoesNotDuplicateJobs(t *testing.T) {
	redisURL := os.Getenv("TEST_REDIS_URL")
	if redisURL == "" {
		t.Skip("set TEST_REDIS_URL to run real Redis promotion tests")
	}
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(opts)
	t.Cleanup(func() { _ = client.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	queueName := fmt.Sprintf("queue:test:promotion:%d", time.Now().UnixNano())
	t.Cleanup(func() {
		cleanupCtx, cancelCleanup := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelCleanup()
		_ = client.Del(cleanupCtx, queueName, queueName+":scheduled").Err()
	})
	const rawJob = `{"id":"job-1","max_retries":3}`
	if err := client.ZAdd(ctx, queueName+":scheduled", redis.Z{Score: float64(time.Now().Add(-time.Second).Unix()), Member: rawJob}).Err(); err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for i := 0; i < 8; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			promoteScheduledJobs(ctx, client, queueName)
		}()
	}
	workers.Wait()
	jobs, err := client.LRange(ctx, queueName, 0, -1).Result()
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0] != rawJob {
		t.Fatalf("promoted jobs = %v, want one copy", jobs)
	}
}
