// Package coreevents is the core service's event contract: the stream other
// services read, the events in it, and what each event's data holds.
package coreevents

import (
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go/jetstream"
)

// Stream is the JetStream stream with every event the core service publishes.
const Stream = "CORE"

// Event types: the service, what happened, and the version of its data.
const (
	KYCSubmitted = "core.customer.kyc_submitted.v1" // documents are waiting for a KYC officer
	KYCApproved  = "core.customer.kyc_approved.v1"  // the customer is active
	KYCRejected  = "core.customer.kyc_rejected.v1"  // not approved, with a reason
	KYCMoreInfo  = "core.customer.kyc_more_info.v1" // the officer needs something else

	AccountOpened = "core.account.opened.v1" // a customer has a new account
	CashDeposited = "core.cash.deposited.v1" // cash went into an account at a till
	CashWithdrawn = "core.cash.withdrawn.v1" // cash came out of an account at a till
)

// Subject is the subject events of type t are published on, like
// core.events.customer.kyc_approved.v1.
func Subject(t string) string {
	return "core.events." + strings.TrimPrefix(t, "core.")
}

// StreamConfig is the CORE stream, kept on replicas servers. Like the
// wallet's: thirty days of history, and duplicates dropped by message ID.
func StreamConfig(replicas int) jetstream.StreamConfig {
	return jetstream.StreamConfig{
		Name:        Stream,
		Description: "Everything that happens to customers and branches",
		Subjects:    []string{"core.events.>"},
		Storage:     jetstream.FileStorage,
		Replicas:    replicas,
		Retention:   jetstream.LimitsPolicy,
		MaxAge:      30 * 24 * time.Hour,
		MaxBytes:    1 << 30,
		Discard:     jetstream.DiscardOld,
		Duplicates:  10 * time.Minute,
	}
}

// Customer is the data of every KYC event: who, and where they stand now.
type Customer struct {
	ID             uuid.UUID `json:"id"`
	UserID         uuid.UUID `json:"user_id"` // the auth service's user, for their email
	CustomerNumber string    `json:"customer_number"`
	FirstName      string    `json:"first_name"`
	Status         string    `json:"status"`
	Reason         string    `json:"reason,omitempty"` // the officer's, for a rejection or a request
}

// Account is the data of an account.opened event.
type Account struct {
	ID          uuid.UUID `json:"id"`
	Number      string    `json:"number"`
	CustomerID  uuid.UUID `json:"customer_id"`
	UserID      uuid.UUID `json:"user_id"` // the auth service's user, for their email
	FirstName   string    `json:"first_name"`
	ProductName string    `json:"product_name"`
	Currency    string    `json:"currency"`
}

// Cash is the data of a cash.deposited or cash.withdrawn event.
type Cash struct {
	TransactionID uuid.UUID `json:"transaction_id"`
	Account       Account   `json:"account"`
	Amount        int64     `json:"amount"` // minor units of the account's currency
	BranchName    string    `json:"branch_name"`
}
