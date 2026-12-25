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

	TransferSent     = "core.transfer.sent.v1"     // money left a customer's account, to the sender
	TransferReceived = "core.transfer.received.v1" // the same transfer, to the recipient
	TransferHeld     = "core.transfer.held.v1"     // held for a reviewer
	TransferRejected = "core.transfer.rejected.v1" // a reviewer refused it

	InterestPaid = "core.interest.paid.v1" // month-end interest, with tax withheld
	FeeCharged   = "core.fee.charged.v1"   // a monthly fee, or one an account couldn't pay

	LoanApplied   = "core.loan.applied.v1"   // an application, received
	LoanApproved  = "core.loan.approved.v1"  // approved, to be disbursed
	LoanDeclined  = "core.loan.declined.v1"  // declined or rejected, with a reason
	LoanDisbursed = "core.loan.disbursed.v1" // the money is in the customer's account
	LoanDueSoon   = "core.loan.due_soon.v1"  // an instalment is due in a few days
	LoanRepaid    = "core.loan.repaid.v1"    // a payment, collected or made
	LoanOverdue   = "core.loan.overdue.v1"   // an instalment wasn't paid in full
	LoanPenalty   = "core.loan.penalty.v1"   // a late penalty, charged
	LoanPaidOff   = "core.loan.paid_off.v1"  // nothing more is owed

	PaymentSent     = "core.payment.sent.v1"     // a TIPS payment or a bill, taken by the rail
	PaymentRefunded = "core.payment.refunded.v1" // the rail said no: the money is back

	WithdrawalUsed        = "core.withdrawal.used.v1"         // a cash code paid out at an agent or ATM
	WithdrawalReturned    = "core.withdrawal.returned.v1"     // a code cancelled or expired: the money is back
	WithdrawalCodesLocked = "core.withdrawal.codes_locked.v1" // too many wrong codes: the phone's codes were given back

	StandingOrderRan    = "core.standing_order.ran.v1"    // a standing order paid
	StandingOrderFailed = "core.standing_order.failed.v1" // a standing order couldn't pay this time
	StandingOrderPaused = "core.standing_order.paused.v1" // failed three times in a row: paused

	RequestMade     = "core.request.made.v1"     // someone asks a customer for money
	RequestPaid     = "core.request.paid.v1"     // the payer paid it
	RequestDeclined = "core.request.declined.v1" // the payer said no

	CardReady      = "core.card.ready.v1"       // a physical card reached its branch
	CardPINBlocked = "core.card.pin_blocked.v1" // three wrong card PINs in a row
	CardAuthorized = "core.card.authorized.v1"  // a shop's payment approved: the money is held
	CardDeclined   = "core.card.declined.v1"    // a shop's payment refused
	CardReleased   = "core.card.released.v1"    // a hold given back: reversed, or never settled
	CardRefunded   = "core.card.refunded.v1"    // a shop gave money back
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

// Party is one side of a transfer.
type Party struct {
	AccountID     uuid.UUID `json:"account_id"`
	AccountNumber string    `json:"account_number"`
	UserID        uuid.UUID `json:"user_id"`
	FirstName     string    `json:"first_name"`
	MaskedName    string    `json:"masked_name"` // what the other side sees: Amina J.
}

// Transfer is the data of every transfer event.
type Transfer struct {
	ID       uuid.UUID `json:"id"`
	From     Party     `json:"from"`
	To       Party     `json:"to"`
	Amount   int64     `json:"amount"`
	Fee      int64     `json:"fee"`
	Currency string    `json:"currency"`
	Note     string    `json:"note,omitempty"`
	Status   string    `json:"status"`
}

// Payment is the data of every payment event: money out of the bank, over
// TIPS to another bank or a phone wallet, or to pay a bill.
type Payment struct {
	ID         uuid.UUID `json:"id"`
	Account    Account   `json:"account"`
	Kind       string    `json:"kind"`        // tips, gepg or biller
	Target     string    `json:"target"`      // institution, control number, or biller code
	TargetName string    `json:"target_name"` // M-Pesa; TRA; TANESCO LUKU
	Reference  string    `json:"reference,omitempty"`
	PayeeName  string    `json:"payee_name,omitempty"`
	Amount     int64     `json:"amount"`
	Fee        int64     `json:"fee"`
	Currency   string    `json:"currency"`
	Receipt    string    `json:"receipt,omitempty"`
	Token      string    `json:"token,omitempty"`  // LUKU's
	Reason     string    `json:"reason,omitempty"` // why it came back
}

// Charge is the data of an interest.paid or fee.charged event.
type Charge struct {
	ID      uuid.UUID `json:"id"`
	Account Account   `json:"account"`
	Period  string    `json:"period"` // YYYY-MM
	Gross   int64     `json:"gross"`
	Tax     int64     `json:"tax"`
	Net     int64     `json:"net"`
	Unpaid  bool      `json:"unpaid,omitempty"` // a fee the account couldn't pay
}

// Loan is the data of every loan event: whose, and what happened.
type Loan struct {
	ID          uuid.UUID `json:"id"` // the loan's, or the application's before disbursement
	Number      string    `json:"number"`
	UserID      uuid.UUID `json:"user_id"` // the auth service's user, for their email
	FirstName   string    `json:"first_name"`
	ProductName string    `json:"product_name"`
	Currency    string    `json:"currency"`
	Amount      int64     `json:"amount"`                // what the event is about: the loan, a payment, a penalty
	Instalment  int64     `json:"instalment,omitempty"`  // the monthly payment
	DueDate     string    `json:"due_date,omitempty"`    // YYYY-MM-DD
	Outstanding int64     `json:"outstanding,omitempty"` // still owed after it
	Reason      string    `json:"reason,omitempty"`      // a decline's
}

// Withdrawal is the data of a withdrawal.used or withdrawal.returned event:
// a cash code without a card.
type Withdrawal struct {
	ID       uuid.UUID `json:"id"`
	Account  Account   `json:"account"`
	Place    string    `json:"place"` // agent or atm
	Amount   int64     `json:"amount"`
	Fee      int64     `json:"fee"`
	Currency string    `json:"currency"`
	UsedBy   string    `json:"used_by,omitempty"` // the agent or ATM's name
	Status   string    `json:"status"`            // used, cancelled or expired
	Reason   string    `json:"reason,omitempty"`  // cancelled, too_many_tries
}

// CodesLocked is the data of a withdrawal.codes_locked event.
type CodesLocked struct {
	CustomerID uuid.UUID `json:"customer_id"`
	UserID     uuid.UUID `json:"user_id"`
	FirstName  string    `json:"first_name"`
	Cancelled  int       `json:"cancelled"`
}

// StandingOrder is the data of a standing_order event: one date it was due.
type StandingOrder struct {
	ID            uuid.UUID `json:"id"`
	UserID        uuid.UUID `json:"user_id"`
	AccountID     uuid.UUID `json:"account_id"`
	AccountNumber string    `json:"account_number"`
	Kind          string    `json:"kind"` // transfer, tips or biller
	PayeeName     string    `json:"payee_name"`
	TargetName    string    `json:"target_name,omitempty"`
	Amount        int64     `json:"amount"`
	Currency      string    `json:"currency"`
	RunDate       string    `json:"run_date"`
	Result        string    `json:"result"`           // paid, held or failed
	Reason        string    `json:"reason,omitempty"` // why it failed: insufficient_funds, own_limit
	NextRun       string    `json:"next_run"`
	Status        string    `json:"status"` // active, paused or ended, after this run
}

// Person is someone in an event, to write to.
type Person struct {
	UserID     uuid.UUID `json:"user_id"`
	FirstName  string    `json:"first_name"`
	MaskedName string    `json:"masked_name"` // Amina J.
}

// MoneyRequest is the data of a request event.
type MoneyRequest struct {
	ID        uuid.UUID `json:"id"`
	Requester Person    `json:"requester"`
	Payer     Person    `json:"payer"`
	Amount    int64     `json:"amount"`
	Currency  string    `json:"currency"`
	Note      string    `json:"note,omitempty"`
	Status    string    `json:"status"`
}

// Card is the data of a card.ready or card.pin_blocked event.
type Card struct {
	ID      uuid.UUID `json:"id"`
	Account Account   `json:"account"`
	Kind    string    `json:"kind"` // virtual or physical
	Last4   string    `json:"last4"`
	Branch  string    `json:"branch,omitempty"` // where a physical card waits
}

// CardPayment is the data of a card payment event: a hold, its release, a
// refund, or a decline.
type CardPayment struct {
	ID       uuid.UUID `json:"id"`
	CardID   uuid.UUID `json:"card_id"`
	Account  Account   `json:"account"`
	Last4    string    `json:"last4"`
	Merchant string    `json:"merchant"`
	Country  string    `json:"country"`
	Amount   int64     `json:"amount"` // in the account's currency
	Currency string    `json:"currency"`
	// What the shop asked, when it isn't the account's currency.
	ShopAmount   int64  `json:"shop_amount,omitempty"`
	ShopCurrency string `json:"shop_currency,omitempty"`
	Entry        string `json:"entry"`            // online, contactless, chip or atm
	Reason       string `json:"reason,omitempty"` // a decline's: online_off, insufficient_funds
}
