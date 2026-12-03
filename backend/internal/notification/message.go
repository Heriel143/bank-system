// Package notification tells users what happened to their money. It reacts
// to the events other services publish: nobody calls it.
package notification

import (
	"encoding/json"
	"fmt"

	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/events"
	"github.com/Heriel143/bank-system/backend/internal/transfer/transferevents"
	"github.com/Heriel143/bank-system/backend/internal/wallet/walletevents"
	"github.com/google/uuid"
)

// A Message is an email to one user, about one event.
type Message struct {
	EventID uuid.UUID
	UserID  uuid.UUID
	To      string // the user's address, from Users
	Subject string
	Body    string
}

// A PermanentError won't go away if we try again, like an event that doesn't
// decode, or a user who doesn't exist. Any other error might.
type PermanentError struct {
	Err error
}

func (e *PermanentError) Error() string { return e.Err.Error() }
func (e *PermanentError) Unwrap() error { return e.Err }

// Permanent marks err as one that retries can't fix.
func Permanent(err error) error {
	return &PermanentError{Err: err}
}

// compose writes the message an event deserves. It returns false for events
// we don't tell anyone about.
func compose(evt events.Event) (Message, bool, error) {
	m := Message{EventID: evt.ID}
	switch evt.Type {
	case transferevents.Completed, transferevents.Failed, transferevents.ReviewRequired:
		var t transferevents.Transfer
		if err := json.Unmarshal(evt.Data, &t); err != nil {
			return m, false, Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		m.UserID = t.UserID
		if evt.Type == transferevents.Completed {
			m.Subject = "You sent " + money(t.Amount, t.Currency)
			m.Body = "Your transfer went through. Transfer ID: " + t.ID.String()
		} else if evt.Type == transferevents.ReviewRequired {
			m.Subject = "Your transfer of " + money(t.Amount, t.Currency) + " is being reviewed"
			m.Body = "The money is set aside while we check it. We'll email you when it's decided."
		} else {
			m.Subject = "Your transfer of " + money(t.Amount, t.Currency) + " didn't go through"
			m.Body = "Reason: " + t.FailureReason + ". Nothing left your wallet."
		}
	case walletevents.TransferCompleted:
		var t walletevents.Transfer
		if err := json.Unmarshal(evt.Data, &t); err != nil {
			return m, false, Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		m.UserID = t.To.OwnerID
		m.Subject = "You received " + money(t.Amount, t.To.Currency)
		m.Body = "It's in your wallet, ready to spend."
	case coreevents.KYCSubmitted, coreevents.KYCApproved, coreevents.KYCRejected, coreevents.KYCMoreInfo:
		var c coreevents.Customer
		if err := json.Unmarshal(evt.Data, &c); err != nil {
			return m, false, Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		m.UserID = c.UserID
		m.Subject, m.Body = kycMessage(evt.Type, c)
	case coreevents.AccountOpened:
		var a coreevents.Account
		if err := json.Unmarshal(evt.Data, &a); err != nil {
			return m, false, Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		m.UserID = a.UserID
		m.Subject = "Your new " + a.ProductName + " is open"
		m.Body = "Hello " + a.FirstName + ",\n\nYour " + a.ProductName + " in " + a.Currency +
			" is ready. Its number is " + a.Number + ": give it to anyone paying you, and quote it at the branch."
	case coreevents.CashDeposited, coreevents.CashWithdrawn:
		var c coreevents.Cash
		if err := json.Unmarshal(evt.Data, &c); err != nil {
			return m, false, Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		m.UserID = c.Account.UserID
		amount := money(c.Amount, c.Account.Currency)
		if evt.Type == coreevents.CashDeposited {
			m.Subject = amount + " deposited to your account"
			m.Body = "Hello " + c.Account.FirstName + ",\n\n" + amount + " in cash went into account " +
				masked(c.Account.Number) + " at " + c.BranchName + "."
		} else {
			m.Subject = amount + " withdrawn from your account"
			m.Body = "Hello " + c.Account.FirstName + ",\n\n" + amount + " in cash came out of account " +
				masked(c.Account.Number) + " at " + c.BranchName + ". If this wasn't you, call your branch at once."
		}
	default:
		return m, false, nil
	}
	return m, true, nil
}

// masked shows only an account number's last four digits, for email.
func masked(number string) string {
	if len(number) <= 4 {
		return number
	}
	return "****" + number[len(number)-4:]
}

// kycMessage tells a customer where their KYC review stands.
func kycMessage(typ string, c coreevents.Customer) (subject, body string) {
	hello := "Hello " + c.FirstName + ",\n\n"
	sign := "\n\nYour customer number is " + c.CustomerNumber + "."
	switch typ {
	case coreevents.KYCSubmitted:
		return "We received your documents",
			hello + "Thank you. Our team is checking your details, and we'll email you when it's done." + sign
	case coreevents.KYCApproved:
		return "Welcome to the bank: your account is ready",
			hello + "Your identity is confirmed. You can now open accounts in the app." + sign
	case coreevents.KYCMoreInfo:
		return "We need a little more from you",
			hello + "Our team needs more before we can confirm your identity: " + c.Reason +
				"\n\nPlease update your details in the app, and submit again." + sign
	default: // rejected
		return "We couldn't confirm your identity",
			hello + "We couldn't approve your application. Reason: " + c.Reason +
				"\n\nYou can correct your details in the app and submit again, or visit your branch." + sign
	}
}

// money formats minor units for people: 1500 USD is 15.00 USD. The yen has no
// minor units.
func money(amount int64, currency string) string {
	if currency == "JPY" {
		return fmt.Sprintf("%d JPY", amount)
	}
	return fmt.Sprintf("%d.%02d %s", amount/100, amount%100, currency)
}
