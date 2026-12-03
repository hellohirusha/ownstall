# Ownstall

Ownstall is a marketplace for independent sellers. Sellers manage their own stalls, products, orders, and customer conversations; shoppers discover approved stalls and buy from them in one place.

## Marketplace

| Role | Access | Capabilities |
| --- | --- | --- |
| Seller | `/login` | Manage a stall, products, orders, support, and bookings |
| Buyer | `/account/login` | Browse stalls, shop as a guest or signed-in buyer, and view order history |
| Platform administrator | `/platform/login` | Review stalls, manage restrictions, and monitor the marketplace |

New stalls require platform approval before they appear in the directory or accept orders. Sellers can update their stall profile and submit it for review. Buyers can check out without an account; orders can be associated with an account created using the same email address.

The web application is available at [ownstall.hirusha.space](https://ownstall.hirusha.space). A stall's storefront is available at `https://ownstall.hirusha.space/store/<store-name>`.

## Features

- Stall directory with search, categories, and moderation.
- Product catalogs, image uploads, carts, Stripe Checkout, and order management.
- Email templates and campaigns, customer support tickets, and SLA metrics.
- Creator profiles, services, bookings, and Stripe Connect onboarding.
- Manufacturing queues and production status simulation.
- AI-assisted product copy, image analysis, support drafts, and local product recommendations.
- Expo mobile app with seller screens, offline caching, and supported-device push notifications.
- Tenant isolation, scoped authentication, audit logging, rate limiting, and operational telemetry.

## Technology

| Area | Technology |
| --- | --- |
| API | Go, Chi, gqlgen, GraphQL |
| Data and jobs | PostgreSQL, Redis |
| Web | React, TypeScript, Tailwind CSS, Apollo Client, Zustand |
| Mobile | Expo, React Native, Apollo Client |
| Integrations | Stripe, Cloudinary, transactional email, Groq |
| Observability | OpenTelemetry, Prometheus, Sentry |

PostgreSQL row-level security uses a tenant-scoped database setting to isolate tenant data. Seller, buyer, and administrator access tokens have separate scopes.

## Project structure

```text
backend/          Go API, GraphQL schema, services, worker, and migrations
frontend/         React web application and Playwright tests
mobile/           Expo application
scripts/          Load-test utilities
docs/             Architecture decisions, observability, and incident runbooks
docker-compose.yml  Local PostgreSQL, Redis, Redis Commander, and worker
```

## Local development

Requirements: Go 1.25 or later, Node.js 20 or later, and Docker. Stripe and Cloudinary credentials are needed for their respective integrations. The backend configuration supports transactional email and Groq.

Create `backend/.env` and `frontend/.env` from their respective `.env.example` files and replace the example values with valid configuration. Set a strong `JWT_SECRET`. To initialize the first platform administrator, set `PLATFORM_ADMIN_EMAIL` and `PLATFORM_ADMIN_PASSWORD` before starting the API; the password must be at least 12 characters. The bootstrap account is created only when no platform administrator exists.

Start the local data services from the repository root:

```bash
docker compose up -d postgres redis
```

Start the API from `backend/`:

```bash
go run cmd/api/main.go
```

The API listens on port 8080 by default and applies database migrations at startup. Its health endpoint is `/health`; the GraphQL endpoint is `/query`.

Start the web application from `frontend/`:

```bash
npm install
npm start
```

The web application runs at `http://localhost:3000`. For local Stripe webhook handling, run `stripe listen --forward-to localhost:8080/webhooks/stripe` and set the resulting signing secret as `STRIPE_WEBHOOK_SECRET`.

For the mobile app, set `EXPO_PUBLIC_API_URL` in `mobile/.env` to an API address reachable from the device, then run `npm install` and `npm start` from `mobile/`. See the [mobile README](mobile/README.md) for platform details.

## Configuration

| Environment variables | Purpose |
| --- | --- |
| `DATABASE_URL`, `REDIS_URL` | PostgreSQL connection and Redis queue and AI quota coordination |
| `PORT`, `ENVIRONMENT`, `FRONTEND_URL` | API listener, environment, and frontend origin |
| `JWT_SECRET`, `JWT_ACCESS_EXPIRY_MINUTES`, `JWT_REFRESH_EXPIRY_DAYS` | Token signing and expiration |
| `PLATFORM_ADMIN_EMAIL`, `PLATFORM_ADMIN_PASSWORD`, `PLATFORM_ADMIN_NAME` | Initial platform administrator |
| `STRIPE_SECRET_KEY`, `STRIPE_PUBLISHABLE_KEY`, `STRIPE_WEBHOOK_SECRET` | Payments and webhook verification |
| `CLOUDINARY_CLOUD_NAME`, `CLOUDINARY_API_KEY`, `CLOUDINARY_API_SECRET` | Image uploads |
| Email delivery | Provider credentials, sending domains, and webhook settings are maintained in private operational documentation |
| `GROQ_API_KEY`, `GROQ_MODEL`, `GROQ_VISION_MODEL` | Remote AI provider and models |
| `AI_QUOTA_SCOPE`, `AI_MONTHLY_COST_LIMIT_USD` | Shared quota scope and estimated usage guard |
| `METRICS_TOKEN`, `SENTRY_DSN` | Metrics access and error reporting |
| `REACT_APP_API_URL`, `REACT_APP_GRAPHQL_URL` | Web application's API endpoints |
| `EXPO_PUBLIC_API_URL` | Mobile application's API endpoint |

Frontend `REACT_APP_*` values are embedded at build time. See the example environment files for the available settings.

## Email

Paid Stripe checkout events queue order confirmations in Redis. The email consumer renders the tenant's template, checks recipient suppressions, sends through the configured email provider, and updates the email log. Production email provider and deployment settings are maintained in private operational documentation.

| Workflow | Current behavior |
| --- | --- |
| Order confirmation | Queued after a paid checkout event and sent by the worker |
| Notify campaigns | Queued for active tenant users, which are seller and staff accounts |
| Support replies | Saved in the support conversation; outgoing email is not implemented |
| Welcome, password reset, and shipping | Templates exist; automatic sending is not connected |
| Contact form | Opens the visitor's email app through `mailto:` |
| Incoming email | Legacy payload handler; native mailbox receiving is not integrated |

## AI behavior

Groq is the remote AI provider. The default text model is `openai/gpt-oss-120b`, and image analysis uses `qwen/qwen3.8-27b`. Redis coordinates per-model quota reservations across processes sharing the same `AI_QUOTA_SCOPE`; remote AI requests fail closed when coordination is unavailable.

Generated product copy and support replies are drafts for human review. Product recommendations use local matching. The monthly usage guard and usage metrics represent an estimated list-price value, not a provider invoice or a strict distributed billing limit. Provider account settings and limits remain authoritative.

## Testing

Run backend tests from `backend/`:

```bash
go test ./...
```

Run frontend type checking and the production build from `frontend/`:

```bash
npx tsc --noEmit
npm run build
```

The mocked AI browser suite uses `npx playwright test --config=playwright.ai.config.ts`. The marketplace end-to-end suite uses `npm run test:e2e` and requires a running API and database. See the [end-to-end guide](frontend/e2e/README.md) for credentials and setup.

## Deployment and operations

GitHub Actions runs backend and frontend checks for changes to their respective directories. On `main`, successful workflows deploy the API and web app using configured repository secrets and environments.

- [Architecture decisions](docs/decisions/)
- [Observability](docs/observability.md)
- [Incident runbook](docs/runbooks/INCIDENTS.md)
- [Grafana dashboard](docs/grafana-dashboard.json)

## License

See [LICENSE](LICENSE).
