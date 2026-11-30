package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"github.com/hellohirusha/ownstall/internal/workers"
	"github.com/hellohirusha/ownstall/pkg/database"
	"github.com/hellohirusha/ownstall/pkg/email"
	"github.com/hellohirusha/ownstall/pkg/queue"
	"github.com/hellohirusha/ownstall/pkg/telemetry"
)

func main() {
	if os.Getenv("ENVIRONMENT") != "production" {
		if err := godotenv.Load(); err != nil {
			log.Println("No .env file found — using system environment variables")
		}
	}

	if os.Getenv("SERVICE_NAME") == "" {
		if err := os.Setenv("SERVICE_NAME", "ownstall-worker"); err != nil {
			log.Printf("failed to set SERVICE_NAME: %v", err)
		}
	}

	if err := telemetry.InitLogger(); err != nil {
		log.Fatalf("Failed to initialise logger: %v", err)
	}
	defer telemetry.SyncLogger()

	if err := telemetry.InitSentry(); err != nil {
		telemetry.Log.Warn("Sentry init failed: " + err.Error())
	}
	defer telemetry.FlushSentry()

	shutdownMetrics, err := telemetry.InitMetricsExport(context.Background())
	if err != nil {
		telemetry.Log.Warn("metrics export init failed: " + err.Error())
		shutdownMetrics = func(context.Context) {}
	}
	defer func() {
		flushCtx, cancelFlush := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelFlush()
		shutdownMetrics(flushCtx)
	}()

	db, err := database.Connect(os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatalf("DB connect failed: %v", err)
	}
	defer db.Close()

	queueClient, err := queue.NewClient()
	if err != nil {
		log.Fatalf("Redis connect failed: %v", err)
	}

	defer func() { _ = queueClient.Redis().Close() }()

	emailClient := email.NewResendClient()
	if err := emailClient.ValidateConfiguration(); err != nil {
		log.Fatalf("Email configuration invalid: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	worker := &workers.EmailWorker{
		DB:     db,
		Sender: emailClient,
		APIURL: os.Getenv("API_URL"),
	}
	log.Println("Email worker started")
	queueClient.Subscribe(ctx, queue.QueueEmail, worker.Process)
	log.Println("Email worker stopped")
}
