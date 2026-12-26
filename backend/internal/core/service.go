// Package core is the bank's core service: branches, customers, and the KYC
// checks a customer passes before they may hold money. Account products,
// tellers and loans grow here in later phases.
package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/core/coredb"
	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/Heriel143/bank-system/backend/internal/core/docstore"
	"github.com/Heriel143/bank-system/backend/internal/fx"
	"github.com/Heriel143/bank-system/backend/internal/platform/events"
	"github.com/Heriel143/bank-system/backend/internal/platform/telemetry"
	"github.com/Heriel143/bank-system/backend/internal/transfer/risk"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Service is the core service's business logic.
type Service struct {
	pool   *pgxpool.Pool
	q      *coredb.Queries
	docs   docstore.Store
	ledger Ledger
	cash   cashAccounts
	// The risk rules every transfer passes, and what they need to know.
	risk      *risk.Engine
	velocity  *risk.Velocity // nil: unknown, so transfers that need it go to review
	rates     fx.Provider    // for measuring every currency in the rules' US cents
	rails     Rails          // the outside world: TIPS, GePG and billers; nil, payments wait
	cardVault CardVault      // card numbers; nil, no cards
	// cardlessKey hashes cash codes: they are kept nowhere in the clear.
	cardlessKey []byte
	// TimeTravel lets an admin run jobs as of another moment: development only.
	TimeTravel bool
	// Now is the clock, for ages and retries: tests set it.
	Now func() time.Time
}

// DefaultRiskLimits are the transfer rules' thresholds, in US cents.
var DefaultRiskLimits = risk.Limits{
	MaxCount:       10,
	CountWindow:    10 * time.Minute,
	MaxAmount:      1_000_000, // USD 10,000 a day, then a review
	AmountWindow:   24 * time.Hour,
	ReviewAbove:    200_000, // one transfer of USD 2,000 or more
	FirstTimeAbove: 50_000,  // USD 500 to a new recipient, or a new account
	NewWalletAge:   24 * time.Hour,
}

// NewService returns a Service on pool's database, keeping uploaded files in
// docs, and every account's money in ledger. Transfers pass the default
// risk rules, without velocity, until WithRisk says otherwise.
func NewService(pool *pgxpool.Pool, docs docstore.Store, ledger Ledger) *Service {
	rates, _ := fx.DevRates("development") // built in: only fails on a broken binary
	return &Service{
		pool: pool, q: coredb.New(pool), docs: docs, ledger: ledger, Now: time.Now,
		risk: risk.NewEngine(risk.Rules(DefaultRiskLimits)...), rates: rates,
	}
}

// WithRisk sets the transfer rules' limits, the velocity counters behind
// them, and the rates that measure every currency in US cents.
func (s *Service) WithRisk(limits risk.Limits, velocity *risk.Velocity, rates fx.Provider) *Service {
	s.risk, s.velocity, s.rates = risk.NewEngine(risk.Rules(limits)...), velocity, rates
	return s
}

// inTx runs fn in a transaction, and commits if it returns nil.
func (s *Service) inTx(ctx context.Context, fn func(pgx.Tx, *coredb.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := fn(tx, s.q.WithTx(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// enqueue writes an event to the outbox with q, which must be bound to the
// transaction that made it happen. The outbox relay publishes it later.
func enqueue(ctx context.Context, q *coredb.Queries, typ string, aggregate uuid.UUID, data any) error {
	evt, err := events.New(typ, aggregate, data)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(evt)
	if err != nil {
		return fmt.Errorf("encode event %s: %w", typ, err)
	}
	err = q.InsertOutboxEvent(ctx, coredb.InsertOutboxEventParams{
		EventID:      evt.ID,
		Subject:      coreevents.Subject(typ),
		Payload:      payload,
		TraceContext: telemetry.Carry(ctx),
	})
	if err != nil {
		return fmt.Errorf("enqueue event %s: %w", typ, err)
	}
	return nil
}

// uniqueViolation returns the name of the unique constraint err broke, or "".
func uniqueViolation(err error) string {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23505" {
		return pgErr.ConstraintName
	}
	return ""
}
