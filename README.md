# Bank System

A core banking system for a two-branch bank in Tanzania, built as a portfolio project: a Go backend of services around a double-entry ledger, a Flutter app for customers, and a React portal for bank staff.

> **Status:** Phases 1–4 are done: staff identity, branches and KYC; accounts, tellers and cash; transfers, interest, fees, month-end and statements; and loans, with the Flutter app and the React staff portal. Phase 5 is in progress: 5a gave the customer app its new look as **BOT**, with sign-in by a 4-digit PIN on a trusted phone; 5b added confirming payments with the PIN or a fingerprint, and the notification inbox; 5c-1 added paying out of the bank: other banks and phone wallets over TIPS, government bills by GePG control number, billers like LUKU, and the customer's own daily limits; 5c-2 added cash without a card at agents and ATMs, standing orders, Scan QR for merchants, and asking another customer for money; 5d added debit cards, virtual and physical, with their numbers kept in a vault service and shops on a simulated card network; 5e added Help and support: BOT Assistant, a chat answered by an open-source model on this machine, and a person when it can't help.

## Repository layout

| Folder | What's in it |
|---|---|
| [`backend/`](backend) | Go services, database migrations, Docker Compose, Kubernetes and load tests |
| [`mobile/`](mobile) | Flutter customer app |
| [`staff-web/`](staff-web) | React staff portal |

## The backend

Go services in one module, each with its own PostgreSQL database, talking over HTTP, gRPC and NATS JetStream:

| Service | Host port | What it does |
|---|---|---|
| gateway | 8090 | The only public entry point: JWT checks for customers and staff, rate limits, routing |
| wallet | 8081, gRPC 9081 | The double-entry ledger, holds, idempotency, currency conversion |
| auth | 8082 | Customer and staff logins, PINs on trusted phones, fingerprint sign-in, payment confirm tokens, EdDSA access tokens, rotating refresh tokens |
| transfer | 8083 | Transfers as sagas, risk rules and manual review |
| notification | 8084 | Emails and the in-app inbox (English and Swahili) from events, idempotent consumers, a dead-letter queue |
| webhook | 8085 | Signed webhook deliveries with retries and replay |
| core | 8086 | Branches, customers and KYC; accounts, tills and cash; transfers, interest, fees and statements; loans; payments out and daily limits; with an audit trail |
| rails | 8087 | The outside world, simulated: other banks and wallets on TIPS, GePG government bills, billers such as LUKU, agents and ATMs, merchant QR codes, and a card network with shops that take BOT cards. Core calls it over mTLS, and it calls core to pay out cash codes and to authorize, settle, reverse and refund card payments; a dev page at http://localhost:8087/dev/gepg issues bills, pays out codes, takes cards and draws QR codes |
| assistant | 8088 | BOT's support chat: answers from an open-source model on Ollama (qwen3.5), in a tool loop over core's customer API with the customer's own token, read-only; streamed as server-sent events; support cases for staff to answer |
| vault | none (mTLS 9089 inside Docker) | Card numbers, encrypted with AES-256-GCM and looked up by HMAC; CVVs derived from a key, never stored; card PINs hashed with argon2id, blocked after 3 wrong. Only core may call it, and every reveal is logged |

Rules the code never breaks:
- Money is an `int64` count of minor units, never a float.
- Balances are derived from ledger entries, and every transaction balances in every currency.
- Every write that moves money is idempotent, and events leave through a transactional outbox.
- A customer's payment needs a confirm token, from their PIN or fingerprint, valid two minutes and used once.

## Run it

You need Go 1.26, Docker and `make`.

```bash
cd backend
make keys certs                                   # dev signing keys and mTLS certificates, in secrets/
docker compose --profile app up -d --build --wait # infrastructure, migrations and every service
```

The assistant needs [Ollama](https://ollama.com) running on this machine with the model pulled (`ollama pull qwen3.5`; it fits in 8 GB of GPU memory). Nothing leaves the machine: no hosted AI API is called. Set `ASSISTANT_MODEL` to try another model with tool calling, `ASSISTANT_OLLAMA_URL` for an Ollama elsewhere, or `ASSISTANT_PROVIDER=scripted` for canned answers without a model. Without Ollama the stack still comes up, and the chat offers a person instead. On a database made before 5e, run `make assistant-db` once.

The mTLS certificates last a week. To renew them, run `make certs` again, then `docker compose --profile app restart`.

Create the first staff admin, once. Their email and password come from `backend/.env`:

```bash
cp .env.example .env
make admin
```

Then send the requests in [`backend/api/`](backend/api) with the VS Code REST Client extension: `staff.http` (the admin creates staff), then `customers.http` (a customer onboards and a KYC officer approves them). `make seed-demo` adds staff, customers, money and loans, and a GePG bill for each customer to pay; `teller.http`, `transfers-bank.http`, `payments.http`, `cash.http`, `cards.http`, `assistant.http`, `month-end.http` and `loans.http` walk through the rest. The original payments walkthroughs start with `gateway.http`.

| UI | URL |
|---|---|
| Mailpit (emails) | http://localhost:8025 |
| GePG bills (simulated) | http://localhost:8087/dev/gepg |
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
- Account products, tellers, tills and vaults, with maker-checker approvals (Phase 2)
- Transfers between customers, daily interest, withholding tax, fees, month-end, dormancy and statements (Phase 3)
- The Flutter customer app and the React staff portal (Phases 2–3)
- Loans: applications, maker-checker approval, disbursement, collections, penalties, classification, provisioning and write-off (Phase 4)
- The customer app as BOT: a new look, five tabs, light and dark, and sign-in with a PIN on a phone the bank trusts after an SMS code (Phase 5a; the SMS is simulated and lands in Mailpit)
- Payments confirmed with the PIN or a fingerprint, the notification inbox behind the bell, and PIN and trusted-phone settings (Phase 5b; there are no push notifications: the app checks for news)
- Paying out of the bank from the app's Pay hub: other banks and phone wallets over TIPS with the payee's name confirmed first, government bills by GePG control number, LUKU and other billers, a payments history with receipts, and daily limits per channel that the customer sets (Phase 5c-1; TIPS, GePG and the billers are simulated by the rails service, and a refused payment is refunded with its fee)
- Cash without a card: a one-time code, held with its fee for 30 minutes, paid out by an agent or ATM against the customer's phone and the exact amount, or given back when cancelled or expired, and every code cancelled after 5 wrong tries; standing orders, weekly or monthly, to a BOT account, a bank or wallet, or a biller, run each morning once per due date and paused after 3 failures; Scan QR for BOT merchants, with an EMVCo-style payload and its CRC checked; and money requests, paid once by a transfer that claims the request (Phase 5c-2)
- Debit cards: a free virtual card for paying online and a physical one, ordered for TSh 5,000 and collected at a branch, switched on with its last 4 digits and a card PIN; numbers on a BIN no real network uses, with a Luhn check, kept only in the vault service; show details for 30 seconds after the PIN; freeze, and switches for online, tap to pay and use abroad; card payments held, then settled for what the shop takes, reversed or refunded, with holds given back after 7 days; foreign shops in their currency with a 2.5% fee; and a daily card limit (Phase 5d; the card network and its shops are simulated by the rails service)
- Help and support: BOT Assistant, a chat in English and Swahili answered by an open-source model running locally, which looks up the customer's own accounts, transactions, cards, loans, payments, fees and branches with read-only tools, shows them as cards with the bank's own figures, and suggests buttons that open the app's screens (it never moves money); PINs and card numbers hidden before anything keeps them, replies that ask for secrets replaced, 20 messages per 10 minutes; and Person, which opens a support case that a branch manager reads and answers, every read audited, with a note in the inbox (Phase 5e; `scripts/assistant-eval.sh` scores the answers)

## License

[MIT](LICENSE). The original course copyright is kept alongside this project's.
