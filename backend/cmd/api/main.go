package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/playground"
	"github.com/go-chi/chi/v5"
	chiMiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/joho/godotenv"
	"go.uber.org/zap"

	"github.com/hellohirusha/ownstall/graph"
	"github.com/hellohirusha/ownstall/internal/handlers"
	appMiddleware "github.com/hellohirusha/ownstall/internal/middleware"
	"github.com/hellohirusha/ownstall/internal/services"
	"github.com/hellohirusha/ownstall/internal/workers"
	"github.com/hellohirusha/ownstall/pkg/ai"
	"github.com/hellohirusha/ownstall/pkg/database"
	"github.com/hellohirusha/ownstall/pkg/email"
	"github.com/hellohirusha/ownstall/pkg/queue"
	"github.com/hellohirusha/ownstall/pkg/storage"
	"github.com/hellohirusha/ownstall/pkg/telemetry"
)

const (
	defaultRateLimitRequests = 300
	defaultRateLimitWindow   = time.Minute
)

func rateLimitSettings() (int, time.Duration) {
	requests := defaultRateLimitRequests
	if raw := os.Getenv("RATE_LIMIT_REQUESTS"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			requests = parsed
		}
	}

	window := defaultRateLimitWindow
	if raw := os.Getenv("RATE_LIMIT_WINDOW_SECONDS"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			window = time.Duration(parsed) * time.Second
		}
	}

	return requests, window
}

func emailWorkerEnabled(value string) (bool, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return false, nil
	}
	enabled, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("EMAIL_WORKER_ENABLED must be true or false: %w", err)
	}
	return enabled, nil
}

func main() {
	if os.Getenv("ENVIRONMENT") != "production" {
		if err := godotenv.Load(); err != nil {
			log.Println("No .env file found — using system environment variables")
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

	shutdownTracing, err := telemetry.InitTracing(context.Background())
	if err != nil {
		telemetry.Log.Warn("tracing init failed: " + err.Error())
		shutdownTracing = func(context.Context) {}
	}

	shutdownMetrics, err := telemetry.InitMetricsExport(context.Background())
	if err != nil {
		telemetry.Log.Warn("metrics export init failed: " + err.Error())
		shutdownMetrics = func(context.Context) {}
	}

	db, err := database.Connect(os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}
	defer db.Close()

	if err := database.RunMigrations(db); err != nil {
		log.Fatalf("Failed to run migrations: %v", err)
	}

	queueClient, err := queue.NewClient()
	if err != nil {
		telemetry.Log.Warn("Redis unavailable — order emails and rate limiting disabled: " + err.Error())
	}

	workerEnabled, err := emailWorkerEnabled(os.Getenv("EMAIL_WORKER_ENABLED"))
	if err != nil {
		log.Fatal(err)
	}
	var stopEmailWorker context.CancelFunc
	var emailWorkerDone <-chan struct{}
	if workerEnabled {
		if queueClient == nil {
			log.Fatal("EMAIL_WORKER_ENABLED requires a working REDIS_URL")
		}
		emailClient := email.NewResendClient()
		if err := emailClient.ValidateConfiguration(); err != nil {
			log.Fatalf("Embedded email worker configuration: %v", err)
		}
		worker := &workers.EmailWorker{DB: db, Sender: emailClient, APIURL: os.Getenv("API_URL")}
		workerCtx, cancelWorker := context.WithCancel(context.Background())
		stopEmailWorker = cancelWorker
		done := make(chan struct{})
		emailWorkerDone = done
		go func() {
			defer close(done)
			log.Println("Embedded email worker started")
			queueClient.Subscribe(workerCtx, queue.QueueEmail, worker.Process)
		}()
	}

	r := chi.NewRouter()

	r.Use(chiMiddleware.RequestID)
	r.Use(chiMiddleware.Recoverer)

	r.Use(telemetry.RequestLogger)
	r.Use(telemetry.SentryMiddleware)
	r.Use(telemetry.MetricsMiddleware)
	r.Use(appMiddleware.SecurityHeaders)
	r.Use(appMiddleware.RequestSanitizer)
	r.Use(chiMiddleware.Timeout(30 * time.Second))

	limitRequests, limitWindow := rateLimitSettings()
	rateLimiter := appMiddleware.NewRateLimiter(
		queueClient.Redis(), limitRequests, limitWindow,
	)
	r.Use(rateLimiter.RateLimit)

	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"http://localhost:3000", os.Getenv("FRONTEND_URL")},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
		AllowCredentials: true,
	}))

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","version":"0.1.0"}`))
	})

	r.Get("/metrics", func(w http.ResponseWriter, r *http.Request) {
		token := os.Getenv("METRICS_TOKEN")
		if token == "" || r.Header.Get("X-Metrics-Token") != token {
			http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
			return
		}
		telemetry.MetricsHandler().ServeHTTP(w, r)
	})
	emailService := &services.EmailService{DB: db, Queue: queueClient}
	manufacturingService := &services.ManufacturingService{DB: db}
	pushService := &services.PushService{DB: db}
	authHandler := &handlers.AuthHandler{DB: db, Email: emailService}
	buyerAuthHandler := &handlers.BuyerAuthHandler{DB: db}
	adminAuthHandler := &handlers.AdminAuthHandler{DB: db}

	if err := handlers.EnsureBootstrapAdmin(context.Background(), db); err != nil {
		telemetry.Log.Warn("bootstrap platform admin: " + err.Error())
	}
	checkoutHandler := &handlers.CheckoutHandler{
		DB:            db,
		Email:         emailService,
		Manufacturing: manufacturingService,
		Push:          pushService,
	}
	orderTrackingHandler := &handlers.OrderTrackingHandler{DB: db}
	uploadHandler := &handlers.UploadHandler{Storage: storage.NewCloudinaryService()}

	campaignService := &services.CampaignService{DB: db, Queue: queueClient}
	go func() {
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if err := campaignService.ProcessDueCampaigns(context.Background()); err != nil {
				log.Printf("campaign scheduler: %v", err)
			}
		}
	}()

	if queueClient != nil {
		go func() {
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for range ticker.C {
				for _, name := range []string{"emails"} {
					for state, depth := range queueClient.Stats(context.Background(), name) {
						telemetry.QueueDepth.WithLabelValues(name, state).Set(float64(depth))
					}
				}
			}
		}()
	}

	slaService := &services.SLAService{DB: db}
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			if err := slaService.CheckSLABreaches(context.Background()); err != nil {
				log.Printf("SLA check: %v", err)
			}
		}
	}()

	r.Route("/api", func(r chi.Router) {

		r.Post("/signup", authHandler.Signup)
		r.Post("/login", authHandler.Login)
		r.Post("/refresh", authHandler.Refresh)
		r.Post("/logout", authHandler.Logout)

		r.Route("/buyer", func(r chi.Router) {
			r.Post("/signup", buyerAuthHandler.Signup)
			r.Post("/login", buyerAuthHandler.Login)
			r.Post("/refresh", buyerAuthHandler.Refresh)
			r.Post("/logout", buyerAuthHandler.Logout)
			r.With(appMiddleware.BuyerRequired).Get("/me", buyerAuthHandler.Me)
		})

		r.Route("/admin", func(r chi.Router) {
			r.Post("/login", adminAuthHandler.Login)
			r.Post("/refresh", adminAuthHandler.Refresh)
			r.Post("/logout", adminAuthHandler.Logout)
		})

		r.Group(func(r chi.Router) {
			r.Use(appMiddleware.AuthRequired)
			r.Post("/upload/product-image", uploadHandler.UploadProductImage)
		})

		r.With(appMiddleware.AuthOptional).
			Post("/checkout/session", checkoutHandler.CreateCheckoutSession)
		r.Post("/orders/track", orderTrackingHandler.Track)
		r.Get("/", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"message":"Ownstall API"}`))
		})
	})

	r.Post("/webhooks/stripe", checkoutHandler.HandleStripeWebhook)

	trackingHandler := &handlers.EmailTrackingHandler{DB: db}
	r.Get("/webhooks/email/open", trackingHandler.HandleOpen)
	r.With(appMiddleware.ResendWebhook(os.Getenv("RESEND_WEBHOOK_SECRET"))).
		Post("/webhooks/resend", trackingHandler.HandleResendWebhook)

	ticketService := &services.TicketService{DB: db}
	inboundEmailHandler := &handlers.InboundEmailHandler{DB: db, TicketService: ticketService}
	r.With(appMiddleware.ResendWebhook(os.Getenv("RESEND_INBOUND_WEBHOOK_SECRET"))).
		Post("/webhooks/email/inbound", inboundEmailHandler.HandleInboundEmail)

	aiLimiter := ai.NewRedisLimiter(queueClient.Redis(), os.Getenv("AI_QUOTA_SCOPE"))
	aiClient := ai.NewClient(db, aiLimiter)
	if err := aiClient.ConfigurationError(); err != nil {
		log.Printf("WARNING: AI disabled: %v", err)
	} else if aiClient.Enabled() {
		log.Printf("AI enabled (text: %s, vision: %s; drafts require review)", aiClient.Model(), aiClient.VisionModel())
	} else {
		log.Println("WARNING: AI disabled; GROQ_API_KEY and Redis quota coordination are required")
	}

	recommendationService := &services.RecommendationService{DB: db, Embedder: ai.LexicalEmbedder{}}
	copyGenerator := &services.CopyGeneratorService{
		DB:                 db,
		AI:                 aiClient,
		Recommendations:    recommendationService,
		AutoPublishEnabled: false,
	}
	autoReplyService := &services.AutoReplyService{
		DB:            db,
		AI:            aiClient,
		TicketService: ticketService,
	}
	imageQAService := &services.ImageQAService{DB: db, AI: aiClient}

	if aiClient.Enabled() {
		go func() {
			ticker := time.NewTicker(2 * time.Minute)
			defer ticker.Stop()
			for range ticker.C {
				ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
				drafted, err := autoReplyService.ProcessNewTickets(
					ctx, services.DefaultAutoReplyConfig,
				)
				cancel()
				if err != nil {
					log.Printf("auto-reply drafter: %v", err)
					continue
				}
				if drafted > 0 {
					log.Printf("auto-reply drafter: drafted %d ticket(s)", drafted)
				}
			}
		}()
	}

	stripeConnect := &services.StripeConnectService{DB: db}
	bookingService := &services.BookingService{
		DB:            db,
		StripeConnect: stripeConnect,
		EmailService:  emailService,
	}

	graphqlHandler := handler.NewDefaultServer(
		graph.NewExecutableSchema(graph.Config{
			Resolvers: &graph.Resolver{
				DB:             db,
				ProductService: &services.ProductService{DB: db},
				TicketService:  ticketService,
				BookingService: bookingService,
				StripeConnect:  stripeConnect,

				ManufacturingService: manufacturingService,

				AI:              aiClient,
				CopyGenerator:   copyGenerator,
				Recommendations: recommendationService,
				AutoReply:       autoReplyService,
				ImageQA:         imageQAService,
			},
		}),
	)

	graphqlHandler.SetRecoverFunc(func(ctx context.Context, err any) error {
		wrapped, ok := err.(error)
		if !ok {
			wrapped = fmt.Errorf("graphql panic: %v", err)
		}

		telemetry.Log.Error("graphql resolver panic",
			zap.String("error", wrapped.Error()),
			zap.String("trace_id", telemetry.TraceIDFromContext(ctx)),
		)
		telemetry.CaptureError(ctx, wrapped, map[string]string{"component": "graphql"})

		return errors.New("internal system error")
	})

	if os.Getenv("ENVIRONMENT") != "production" {
		r.Handle("/playground", playground.Handler("GraphQL", "/query"))
	}

	auditLogger := &appMiddleware.AuditLogger{DB: db}
	r.With(
		appMiddleware.AuthOptional,
		rateLimiter.TenantRateLimit,
		auditLogger.AuditMutations,
	).Handle("/query", graphqlHandler)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	server := &http.Server{
		Addr:         fmt.Sprintf(":%s", port),
		Handler:      r,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	go func() {
		log.Printf("Server starting on :%s", port)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server error: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	telemetry.Log.Info("shutting down gracefully")
	if stopEmailWorker != nil {
		stopEmailWorker()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		log.Printf("HTTP shutdown: %v", err)
		if err := server.Close(); err != nil {
			log.Printf("HTTP close: %v", err)
		}
	}

	if emailWorkerDone != nil {
		select {
		case <-emailWorkerDone:
		case <-ctx.Done():
			telemetry.Log.Warn("Email worker exceeded the shutdown deadline")
		}
	}

	shutdownTracing(ctx)
	shutdownMetrics(ctx)

	telemetry.Log.Info("shutdown complete")
}
