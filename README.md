# Bank System

A core banking system for a two-branch bank in Tanzania, built as a portfolio project: a Go backend of services around a double-entry ledger, a Flutter app for customers, and a React portal for bank staff.

> **Status:** Phase 1 (foundation) is in progress: staff identity, branches, and customer onboarding with KYC. The mobile app and the staff portal come in later phases.

## Repository layout

| Folder | What's in it |
|---|---|
| [`backend/`](backend) | Go services, database migrations, Docker Compose, Kubernetes and load tests |
| `mobile/` | Flutter customer app (planned) |
| `staff-web/` | React staff portal (planned) |

## The backend

Go services in one module, each with its own PostgreSQL database, talking over HTTP, gRPC and NATS JetStream:

| Service | Host port | What it does |
|---|---|---|
| gateway | 8090 | The only public entry point: JWT checks for customers and staff, rate limits, routing |
| wallet | 8081, gRPC 9081 | The double-entry ledger, holds, idempotency, currency conversion |
| auth | 8082 | Customer and staff logins, argon2id passwords, EdDSA access tokens, rotating refresh tokens |
| transfer | 8083 | Transfers as sagas, risk rules and manual review |
| notification | 8084 | Emails from events, idempotent consumers, a dead-letter queue |
| webhook | 8085 | Signed webhook deliveries with retries and replay |
| core | 8086 | Branches, customer profiles, KYC documents and review, with an audit trail |

Rules the code never breaks:
- Money is an `int64` count of minor units, never a float.
- Balances are derived from ledger entries, and every transaction balances in every currency.
- Every write that moves money is idempotent, and events leave through a transactional outbox.

## Run it

You need Go 1.26, Docker and `make`.

```bash
cd backend
make keys certs                                   # dev signing keys and mTLS certificates, in secrets/
docker compose --profile app up -d --build --wait # infrastructure, migrations and every service
```

The mTLS certificates last a week. To renew them, run `make certs` again, then `docker compose --profile app restart`.

Create the first staff admin, once. Their email and password come from `backend/.env`:

```bash
cp .env.example .env
make admin
```

Then send the requests in [`backend/api/`](backend/api) with the VS Code REST Client extension: `staff.http` (the admin creates staff), then `customers.http` (a customer onboards and a KYC officer approves them). The original payments walkthroughs start with `gateway.http`.

| UI | URL |
|---|---|
| Mailpit (emails) | http://localhost:8025 |
| Jaeger (traces) | http://localhost:16686 |
| Prometheus | http://localhost:9090 |
| Grafana | http://localhost:3000 |

PostgreSQL is published on host port **5433**.

### Tests

```bash
cd backend
make test             # unit tests
make test-integration # against real PostgreSQL, Redis and NATS in throwaway containers
```

## Built on

The backend started from the MIT-licensed course code in [dev-marker/payments](https://github.com/dev-marker/payments), *Build a Production-Grade Payments Backend with Go Microservices*. That code provided the payments core: the ledger, wallets, transfers and sagas, FX, risk checks, webhooks, notifications, observability, mTLS, and the Docker and Kubernetes setup.

Built in this project, on top of it:
- The repository layout, local port changes and module rename
- Staff identity: separate staff logins, roles and branches (Phase 1)
- Branches, customer onboarding and KYC review (Phase 1)
- Account products, tellers, loans, the Flutter app and the React staff portal (later phases)

## License

[MIT](LICENSE). The original course copyright is kept alongside this project's.
