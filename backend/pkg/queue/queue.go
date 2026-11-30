package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	QueueEmail         = "queue:email"
	QueueEmailCampaign = "queue:email:campaign"
	QueueNotify        = "queue:notify"
	QueueAI            = "queue:ai"
)

type Job struct {
	ID         string          `json:"id"`
	Queue      string          `json:"queue"`
	Payload    json.RawMessage `json:"payload"`
	Attempts   int             `json:"attempts"`
	MaxRetries int             `json:"max_retries"`
	CreatedAt  time.Time       `json:"created_at"`
	RunAt      time.Time       `json:"run_at"`
}

type EmailJobPayload struct {
	TenantID   string            `json:"tenant_id"`
	TemplateID string            `json:"template_id"`
	ToEmail    string            `json:"to_email"`
	ToName     string            `json:"to_name"`
	Variables  map[string]string `json:"variables"`
	OrderID    string            `json:"order_id,omitempty"`
	CampaignID string            `json:"campaign_id,omitempty"`
	LogID      string            `json:"log_id,omitempty"`
}

type Client struct {
	redis *redis.Client
}

type consumerStore interface {
	BRPop(context.Context, time.Duration, ...string) *redis.StringSliceCmd
	ZAdd(context.Context, string, ...redis.Z) *redis.IntCmd
	LPush(context.Context, string, ...interface{}) *redis.IntCmd
	ZRangeArgs(context.Context, redis.ZRangeArgs) *redis.StringSliceCmd
	Eval(context.Context, string, []string, ...interface{}) *redis.Cmd
}

const jobProcessingTimeout = 25 * time.Second
const jobPersistenceTimeout = 5 * time.Second

const promoteScheduledJobScript = `
if redis.call("ZREM", KEYS[1], ARGV[1]) == 1 then
    redis.call("LPUSH", KEYS[2], ARGV[1])
    return 1
end
return 0
`

func NewClient() (*Client, error) {
	redisURL := os.Getenv("REDIS_URL")
	if redisURL == "" {
		redisURL = "redis://localhost:6379"
	}

	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse REDIS_URL: %w", err)
	}

	client := redis.NewClient(opts)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("failed to connect to Redis: %w", err)
	}

	return &Client{redis: client}, nil
}

func (c *Client) Publish(ctx context.Context, queueName string, payload interface{}, opts ...PublishOption) error {
	options := &publishOptions{
		maxRetries: 3,
		runAt:      time.Now(),
	}
	for _, o := range opts {
		o(options)
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to marshal payload: %w", err)
	}

	job := Job{
		ID:         fmt.Sprintf("%s-%d", queueName, time.Now().UnixNano()),
		Queue:      queueName,
		Payload:    json.RawMessage(payloadBytes),
		Attempts:   0,
		MaxRetries: options.maxRetries,
		CreatedAt:  time.Now(),
		RunAt:      options.runAt,
	}

	jobBytes, err := json.Marshal(job)
	if err != nil {
		return fmt.Errorf("failed to marshal job: %w", err)
	}

	if options.runAt.After(time.Now().Add(1 * time.Second)) {
		return c.redis.ZAdd(ctx, queueName+":scheduled", redis.Z{
			Score:  float64(options.runAt.Unix()),
			Member: string(jobBytes),
		}).Err()
	}

	return c.redis.LPush(ctx, queueName, string(jobBytes)).Err()
}

func (c *Client) Subscribe(ctx context.Context, queueName string, processFunc func(ctx context.Context, job *Job) error) {
	subscribe(ctx, c.redis, queueName, processFunc)
}

func subscribe(ctx context.Context, store consumerStore, queueName string, processFunc func(context.Context, *Job) error) {
	fmt.Printf("Worker listening on queue: %s\n", queueName)

	for {
		if ctx.Err() != nil {
			return
		}

		result, err := store.BRPop(ctx, 5*time.Second, queueName).Result()
		if err == redis.Nil {

			promoteScheduledJobs(ctx, store, queueName)
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			fmt.Printf("Queue error on %s: %v\n", queueName, err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			continue
		}
		if len(result) != 2 {
			fmt.Printf("Invalid queue result on %s\n", queueName)
			continue
		}

		var job Job
		if err := json.Unmarshal([]byte(result[1]), &job); err != nil {
			fmt.Printf("Failed to unmarshal job: %v\n", err)
			continue
		}

		job.Attempts++

		processCtx, cancelProcess := context.WithTimeout(context.WithoutCancel(ctx), jobProcessingTimeout)
		processErr := processFunc(processCtx, &job)
		cancelProcess()
		if processErr != nil {
			fmt.Printf("Job %s failed (attempt %d/%d): %v\n",
				job.ID, job.Attempts, job.MaxRetries, processErr)
			persistCtx, cancelPersist := context.WithTimeout(context.WithoutCancel(ctx), jobPersistenceTimeout)
			persistFailedJob(persistCtx, store, queueName, &job)
			cancelPersist()
		}
	}
}

func persistFailedJob(ctx context.Context, store consumerStore, queueName string, job *Job) {
	retry := job.Attempts < job.MaxRetries
	if retry {
		backoff := time.Duration(job.Attempts*job.Attempts) * 30 * time.Second
		job.RunAt = time.Now().Add(backoff)
	}

	jobBytes, err := json.Marshal(job)
	if err != nil {
		fmt.Printf("Failed to marshal failed job %s: %v\n", job.ID, err)
		return
	}
	if retry {
		if err := store.ZAdd(ctx, queueName+":scheduled", redis.Z{
			Score:  float64(job.RunAt.Unix()),
			Member: string(jobBytes),
		}).Err(); err != nil {
			fmt.Printf("Failed to re-enqueue job %s for retry: %v\n", job.ID, err)
		}
	} else {
		if err := store.LPush(ctx, queueName+":dead", string(jobBytes)).Err(); err != nil {
			fmt.Printf("Failed to move job %s to dead letter queue: %v\n", job.ID, err)
		} else {
			fmt.Printf("Job %s moved to dead letter queue\n", job.ID)
		}
	}
}

func promoteScheduledJobs(ctx context.Context, store consumerStore, queueName string) {
	now := float64(time.Now().Unix())

	jobs, err := store.ZRangeArgs(ctx, redis.ZRangeArgs{
		Key:     queueName + ":scheduled",
		Start:   "-inf",
		Stop:    fmt.Sprintf("%f", now),
		ByScore: true,
	}).Result()
	if err != nil || len(jobs) == 0 {
		return
	}

	for _, jobData := range jobs {

		if err := store.Eval(ctx, promoteScheduledJobScript,
			[]string{queueName + ":scheduled", queueName}, jobData).Err(); err != nil {
			fmt.Printf("Failed to promote scheduled job on %s: %v\n", queueName, err)
		}
	}
}

func (c *Client) Redis() *redis.Client {
	if c == nil {
		return nil
	}
	return c.redis
}

func (c *Client) Stats(ctx context.Context, queueName string) map[string]int64 {
	pending, _ := c.redis.LLen(ctx, queueName).Result()
	scheduled, _ := c.redis.ZCard(ctx, queueName+":scheduled").Result()
	dead, _ := c.redis.LLen(ctx, queueName+":dead").Result()

	return map[string]int64{
		"pending":   pending,
		"scheduled": scheduled,
		"dead":      dead,
	}
}

type PublishOption func(*publishOptions)

type publishOptions struct {
	maxRetries int
	runAt      time.Time
}

func WithDelay(d time.Duration) PublishOption {
	return func(o *publishOptions) { o.runAt = time.Now().Add(d) }
}

func WithMaxRetries(n int) PublishOption {
	return func(o *publishOptions) { o.maxRetries = n }
}

func WithScheduleAt(t time.Time) PublishOption {
	return func(o *publishOptions) { o.runAt = t }
}
