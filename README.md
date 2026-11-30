# Ownstall

Ownstall is a marketplace for independent sellers. Sellers manage their own stalls, products, orders, and customer conversations; shoppers discover approved stalls and buy from them in one place.

## Marketplace

| Role | Access | Capabilities |
| --- | --- | --- |
| Seller | `/login` | Manage a stall, products, orders, support, and bookings |
| Buyer | `/account/login` | Browse stalls, shop as a guest or signed-in buyer, and view order history |
| Platform administrator | `/platform/login` | Review stalls, manage restrictions, and monitor the marketplace |

New stalls require platform approval before they appear in the directory or accept orders. Sellers can update their stall profile and submit it for review. Buyers can check out without an account; orders can be associated with an account created using the same email address.

The web application is available at [ownstall.hirusha.space](https://ownstall.hirusha.space). A stall's current address follows `https://ownstall.hirusha.space/store?store=<store-name>`. Automatic seller subdomains are planned for a future production release.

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
| Integrations | Stripe, Cloudinary, Resend, Groq |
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

Requirements: Go 1.25 or later, Node.js 20 or later, and Docker. Stripe and Cloudinary credentials are needed for their respective integrations. The backend configuration supports additional services such as Resend and Groq.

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
| `RESEND_API_KEY`, `EMAIL_FROM`, `EMAIL_FROM_NAME`, `EMAIL_REPLY_TO` | Email sending identity and optional reply mailbox |
| `EMAIL_WORKER_ENABLED` | Run the email consumer inside the API process; defaults to `false` |
| `API_URL` | Public API origin for email open tracking |
| `RESEND_WEBHOOK_SECRET`, `RESEND_INBOUND_WEBHOOK_SECRET` | Separate signing secrets for delivery events and the legacy inbound endpoint |
| `GROQ_API_KEY`, `GROQ_MODEL`, `GROQ_VISION_MODEL` | Remote AI provider and models |
| `AI_QUOTA_SCOPE`, `AI_MONTHLY_COST_LIMIT_USD` | Shared quota scope and estimated usage guard |
| `METRICS_TOKEN`, `SENTRY_DSN` | Metrics access and error reporting |
| `REACT_APP_API_URL`, `REACT_APP_GRAPHQL_URL` | Web application's API endpoints |
| `EXPO_PUBLIC_API_URL` | Mobile application's API endpoint |

Frontend `REACT_APP_*` values are embedded at build time. See the example environment files for the available settings.

## Email

Paid Stripe checkout events queue order confirmations in Redis. The email consumer renders the tenant's template, checks recipient suppressions, sends it through Resend, and updates the email log. Set `EMAIL_WORKER_ENABLED=true` to run this consumer inside the existing API service using its database and Redis connections. This deployment needs no additional Railway service. All stalls share the configured sending identity.

| Workflow | Current behavior |
| --- | --- |
| Order confirmation | Queued after a paid checkout event and sent by the worker |
| Notify campaigns | Queued for active tenant users, which are seller and staff accounts |
| Support replies | Saved in the support conversation; outgoing email is not implemented |
| Welcome, password reset, and shipping | Templates exist; automatic sending is not connected |
| Contact form | Opens the visitor's email app through `mailto:` |
| Incoming email | Legacy payload handler; native Resend receiving is not integrated |

### Sending from ownstall.hirusha.space

1. In [Resend Domains](https://resend.com/domains), add `ownstall.hirusha.space` as a sending domain. Add the generated DKIM and sending SPF records to the DNS zone for `hirusha.space`, then verify the domain. Use the exact names and values shown by Resend. Sending verification uses records beneath the domain and does not require replacing the website's DNS record. See [Resend's domain guide](https://resend.com/docs/dashboard/domains/introduction).
2. Create a Resend API key with sending access restricted to this domain.
3. Open the existing Railway API service's Variables page and set:

   ```dotenv
   ENVIRONMENT=production
   EMAIL_WORKER_ENABLED=true
   RAILWAY_DEPLOYMENT_DRAINING_SECONDS=45
   RESEND_API_KEY=<domain-restricted Resend API key>
   EMAIL_FROM=noreply@ownstall.hirusha.space
   EMAIL_FROM_NAME=Ownstall
   API_URL=https://your-api-service.up.railway.app
   FRONTEND_URL=https://ownstall.hirusha.space
   ```

   Keep the API's existing `DATABASE_URL`, `REDIS_URL`, build configuration, and `./server` start command. The [draining interval](https://docs.railway.com/deployments/deployment-teardown) lets an in-flight email finish during a deployment. `EMAIL_REPLY_TO` is optional; it must point to an existing monitored mailbox. Domain verification authorizes sending and does not create a mailbox.
4. In [Resend Webhooks](https://resend.com/webhooks), add `https://your-api-service.up.railway.app/webhooks/resend` for `email.delivered`, `email.opened`, `email.clicked`, `email.bounced`, and `email.complained`. Replace `your-api-service.up.railway.app` with the public domain shown in the existing Railway API service. Copy that endpoint's signing secret into the API's `RESEND_WEBHOOK_SECRET` variable. The application verifies the raw request body and signature before processing events. Enable open or click tracking in Resend if those events are required.
5. Deploy the updated API and check for `Embedded email worker started` in its logs. Complete a Stripe test checkout at an approved stall using an inbox you control. Confirm receipt, the Resend delivery event, and the API's successful send log. A campaign test targets tenant users rather than the buyer mailing list.

This setup shares the API's existing resources and creates no additional Railway service. The consumer polls Redis to deliver queued email promptly, which can keep the API service awake and use more than Railway Free's $1 monthly resource allowance. Check the service usage in Railway after deployment; this avoids the service creation limit but cannot guarantee zero cost or uninterrupted operation after the allowance is exhausted. Resend's [free sending quota](https://resend.com/docs/knowledge-base/account-quotas-and-limits) is 100 emails per day and 3,000 per month.

The standalone `backend/cmd/worker` command and `backend/Dockerfile.worker` remain available for a separate deployment. In that mode, set `EMAIL_WORKER_ENABLED=false` on the API. The standalone Dockerfile uses the repository root as its build context.

Do not direct Resend `email.received` events to the legacy inbound endpoint. Resend sends metadata and requires a separate API request for the message body; mailbox routing and support email delivery need additional integration. Public contact addresses also require real receiving mailboxes or forwarding before they can accept mail.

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

GitHub Actions runs backend and frontend checks for changes to their respective directories. On `main`, successful workflows deploy the API to Railway and the web app to Vercel using the configured repository secrets and environments.

- [Architecture decisions](docs/decisions/)
- [Observability](docs/observability.md)
- [Incident runbook](docs/runbooks/INCIDENTS.md)
- [Grafana dashboard](docs/grafana-dashboard.json)

## License

See [LICENSE](LICENSE).
