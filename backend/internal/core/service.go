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
	"github.com/Heriel143/bank-system/backend/internal/platform/events"
	"github.com/Heriel143/bank-system/backend/internal/platform/telemetry"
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
	// Now is the clock, for ages and retries: tests set it.
	Now func() time.Time
}

// NewService returns a Service on pool's database, keeping uploaded files in
// docs, and every account's money in ledger.
func NewService(pool *pgxpool.Pool, docs docstore.Store, ledger Ledger) *Service {
	return &Service{pool: pool, q: coredb.New(pool), docs: docs, ledger: ledger, Now: time.Now}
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
