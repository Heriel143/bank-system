// Package notification tells users what happened to their money. It reacts
// to the events other services publish: nobody calls it.
package notification

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/assistant/assistantevents"
	"github.com/Heriel143/bank-system/backend/internal/auth/authevents"
	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/events"
	"github.com/Heriel143/bank-system/backend/internal/transfer/transferevents"
	"github.com/Heriel143/bank-system/backend/internal/wallet/walletevents"
	"github.com/google/uuid"
)

// A Message is what one user hears about one event: an email, a note in the
// app's inbox, or both. No Subject means no email.
type Message struct {
	EventID uuid.UUID
	UserID  uuid.UUID
	To      string // the user's address, from Users
	Subject string
	Body    string
	Note    *Note     // for the app's inbox; nil for none
	At      time.Time // when it happened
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
	m := Message{EventID: evt.ID, At: evt.OccurredAt}
	note, err := note(evt)
	if err != nil {
		return m, false, err
	}
	m.Note = note
	switch evt.Type {
	case authevents.PhoneTrusted, authevents.PhoneUntrusted, authevents.PINReset, authevents.PINChanged, authevents.BiometricOn:
		var p authevents.Phone
		if err := json.Unmarshal(evt.Data, &p); err != nil {
			return m, false, Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		m.UserID = p.UserID
		m.Subject, m.Body = phoneMessage(evt.Type, p)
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
	case coreevents.PaymentSent, coreevents.PaymentRefunded:
		var p coreevents.Payment
		if err := json.Unmarshal(evt.Data, &p); err != nil {
			return m, false, Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		m.UserID = p.Account.UserID
		amount := money(p.Amount, p.Currency)
		if evt.Type == coreevents.PaymentSent {
			m.Subject = "You paid " + amount + " to " + p.TargetName
			m.Body = "Hello " + p.Account.FirstName + ",\n\n" + amount + " left account " + masked(p.Account.Number) +
				" for " + p.TargetName + ". Receipt: " + p.Receipt + "."
			if p.Token != "" {
				m.Body += "\n\nYour token for the meter: " + groups(p.Token)
			}
		} else {
			m.Subject = "Your payment of " + amount + " didn't go through"
			m.Body = "Hello " + p.Account.FirstName + ",\n\n" + p.TargetName + " didn't take your payment. The " +
				amount + ", and its fee, are back in account " + masked(p.Account.Number) + "."
		}
	case coreevents.WithdrawalUsed, coreevents.WithdrawalReturned:
		var w coreevents.Withdrawal
		if err := json.Unmarshal(evt.Data, &w); err != nil {
			return m, false, Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		m.UserID = w.Account.UserID
		// Cash out is emailed, like at the counter; a code given back is
		// only in the inbox.
		if evt.Type == coreevents.WithdrawalUsed {
			amount := money(w.Amount, w.Currency)
			m.Subject = amount + " withdrawn with a cash code"
			m.Body = "Hello " + w.Account.FirstName + ",\n\n" + amount + " in cash came out of account " +
				masked(w.Account.Number) + " at " + w.UsedBy + ", with a code from the app. If this wasn't you, call us at once."
		}
	case coreevents.StandingOrderRan, coreevents.StandingOrderFailed, coreevents.StandingOrderPaused:
		var o coreevents.StandingOrder
		if err := json.Unmarshal(evt.Data, &o); err != nil {
			return m, false, Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		m.UserID = o.UserID // the inbox only: the payment itself has its own email
	case coreevents.RequestMade, coreevents.RequestPaid, coreevents.RequestDeclined:
		var r coreevents.MoneyRequest
		if err := json.Unmarshal(evt.Data, &r); err != nil {
			return m, false, Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		// The inbox only: asked of the payer, answered to the requester.
		m.UserID = r.Requester.UserID
		if evt.Type == coreevents.RequestMade {
			m.UserID = r.Payer.UserID
		}
	case coreevents.CardReady, coreevents.CardPINBlocked:
		var c coreevents.Card
		if err := json.Unmarshal(evt.Data, &c); err != nil {
			return m, false, Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		m.UserID = c.Account.UserID
		// A blocked PIN is worth an email: someone may have the card.
		if evt.Type == coreevents.CardPINBlocked {
			m.Subject = "Your card PIN is blocked"
			m.Body = "Hello " + c.Account.FirstName + ",\n\nThe PIN on card •••• " + c.Last4 + " was entered wrong three " +
				"times in a row, so it's blocked. If this wasn't you, freeze the card in the app at once. " +
				"Otherwise, set a new PIN in Cards."
		}
	case coreevents.CardAuthorized, coreevents.CardDeclined, coreevents.CardReleased, coreevents.CardRefunded:
		var p coreevents.CardPayment
		if err := json.Unmarshal(evt.Data, &p); err != nil {
			return m, false, Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		m.UserID = p.Account.UserID // the inbox and a push: card payments are many
	case assistantevents.CaseOpened, assistantevents.Replied:
		var c assistantevents.Case
		if err := json.Unmarshal(evt.Data, &c); err != nil {
			return m, false, Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		m.UserID = c.CustomerID // the inbox and a push: the answer is in the chat
	case coreevents.WithdrawalCodesLocked:
		var c coreevents.CodesLocked
		if err := json.Unmarshal(evt.Data, &c); err != nil {
			return m, false, Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		m.UserID = c.UserID
		m.Subject = "We cancelled your cash codes"
		m.Body = "Hello " + c.FirstName + ",\n\nSomeone tried wrong cash codes with your phone number at an agent " +
			"or ATM, so we cancelled the codes you had waiting. The money is back in your account. " +
			"Make a new code when you're at the agent, and never share it with anyone else."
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
	case coreevents.TransferSent, coreevents.TransferReceived, coreevents.TransferHeld, coreevents.TransferRejected:
		var t coreevents.Transfer
		if err := json.Unmarshal(evt.Data, &t); err != nil {
			return m, false, Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		own := t.From.UserID == t.To.UserID
		amount := money(t.Amount, t.Currency)
		switch evt.Type {
		case coreevents.TransferSent:
			m.UserID = t.From.UserID
			m.Subject = "You sent " + amount
			to := t.To.MaskedName + ", account " + masked(t.To.AccountNumber)
			if own {
				to = "your account " + masked(t.To.AccountNumber)
			}
			m.Body = "Hello " + t.From.FirstName + ",\n\n" + amount + " went to " + to + "."
			if t.Fee > 0 {
				m.Body += " The transfer fee was " + money(t.Fee, t.Currency) + "."
			}
		case coreevents.TransferReceived:
			if own {
				return m, false, nil // the sent email says it all
			}
			m.UserID = t.To.UserID
			m.Subject = "You received " + amount
			m.Body = "Hello " + t.To.FirstName + ",\n\n" + amount + " from " + t.From.MaskedName +
				" is in your account " + masked(t.To.AccountNumber) + "."
		case coreevents.TransferHeld:
			m.UserID = t.From.UserID
			m.Subject = "Your transfer of " + amount + " is being checked"
			m.Body = "Hello " + t.From.FirstName + ",\n\nWe're checking your transfer to " + t.To.MaskedName +
				" before it goes. Nothing has left your account yet; we'll email you when it's decided."
		default: // rejected
			m.UserID = t.From.UserID
			m.Subject = "Your transfer of " + amount + " didn't go"
			m.Body = "Hello " + t.From.FirstName + ",\n\nWe couldn't send your transfer to " + t.To.MaskedName +
				". Nothing left your account. Questions? Visit your branch."
		}
	case coreevents.InterestPaid, coreevents.FeeCharged:
		var c coreevents.Charge
		if err := json.Unmarshal(evt.Data, &c); err != nil {
			return m, false, Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		m.UserID = c.Account.UserID
		ccy := c.Account.Currency
		hello := "Hello " + c.Account.FirstName + ",\n\n"
		switch {
		case evt.Type == coreevents.InterestPaid:
			m.Subject = money(c.Net, ccy) + " interest paid"
			m.Body = hello + "Your " + c.Account.ProductName + " " + masked(c.Account.Number) + " earned " +
				money(c.Gross, ccy) + " interest in " + c.Period + ". After " + money(c.Tax, ccy) +
				" withholding tax, " + money(c.Net, ccy) + " is in your account."
		case c.Unpaid:
			m.Subject = "Your monthly fee couldn't be paid"
			m.Body = hello + "Your " + c.Account.ProductName + " " + masked(c.Account.Number) +
				" didn't have " + money(c.Gross, ccy) + " for its fee for " + c.Period + ". Nothing was taken."
		default:
			m.Subject = "Monthly fee: " + money(c.Gross, ccy)
			m.Body = hello + "The monthly fee of " + money(c.Gross, ccy) + " for " + c.Period +
				" was taken from your " + c.Account.ProductName + " " + masked(c.Account.Number) + "."
		}
	case coreevents.LoanApplied, coreevents.LoanApproved, coreevents.LoanDeclined, coreevents.LoanDisbursed,
		coreevents.LoanDueSoon, coreevents.LoanRepaid, coreevents.LoanOverdue, coreevents.LoanPenalty, coreevents.LoanPaidOff:
		var l coreevents.Loan
		if err := json.Unmarshal(evt.Data, &l); err != nil {
			return m, false, Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		m.UserID = l.UserID
		m.Subject, m.Body = loanMessage(evt.Type, l)
	default:
		return m, false, nil
	}
	return m, true, nil
}

// phoneMessage emails a customer about a phone trusted, or a PIN reset. The
// rest only go to the app's inbox: no subject.
func phoneMessage(typ string, p authevents.Phone) (subject, body string) {
	name := p.DeviceName
	if name == "" {
		name = "a phone"
	}
	switch typ {
	case authevents.PhoneTrusted:
		return "A new phone can use your BOT account",
			"You can now sign in to BOT on " + name + " with your PIN.\n\nNot you? Call your branch at once."
	case authevents.PINReset:
		return "Your BOT PIN was changed",
			"Your PIN was reset on " + name + ", and your other phones were signed out.\n\nNot you? Call your branch at once."
	}
	return "", ""
}

// loanMessage tells a borrower what happened to their loan.
func loanMessage(typ string, l coreevents.Loan) (subject, body string) {
	hello := "Hello " + l.FirstName + ",\n\n"
	amount := money(l.Amount, l.Currency)
	left := ""
	if l.Outstanding > 0 {
		left = " You now owe " + money(l.Outstanding, l.Currency) + "."
	}
	switch typ {
	case coreevents.LoanApplied:
		return "We received your loan application",
			hello + "Thank you for applying for a " + l.ProductName + " of " + amount + ", with instalments of " +
				money(l.Instalment, l.Currency) + " a month. A loan officer will review it, and we'll email you when it's decided." +
				"\n\nYour application number is " + l.Number + "."
	case coreevents.LoanApproved:
		return "Your loan is approved",
			hello + "Your " + l.ProductName + " of " + amount + " (" + l.Number + ") is approved. The money will be in your account shortly."
	case coreevents.LoanDeclined:
		return "Your loan application wasn't approved",
			hello + "We couldn't approve your " + l.ProductName + " of " + amount + " (" + l.Number + "). Reason: " + l.Reason +
				"\n\nYou're welcome to talk it through at your branch."
	case coreevents.LoanDisbursed:
		return amount + " from your loan is in your account",
			hello + "Your loan " + l.Number + " is paid out: " + amount + " after the processing fee. Your instalment is " +
				money(l.Instalment, l.Currency) + " a month, collected from your account on each due date."
	case coreevents.LoanDueSoon:
		return "Your loan instalment is due on " + l.DueDate,
			hello + amount + " for loan " + l.Number + " is due on " + l.DueDate +
				". We'll collect it from your account that morning: please make sure the money is there."
	case coreevents.LoanRepaid:
		return "We received " + amount + " for your loan",
			hello + amount + " went toward your loan " + l.Number + "." + left
	case coreevents.LoanOverdue:
		return "Your loan instalment wasn't paid",
			hello + amount + " for loan " + l.Number + ", due on " + l.DueDate + ", is still unpaid. " +
				"Please pay it in the app or at a branch soon: after a few days, a late penalty is charged."
	case coreevents.LoanPenalty:
		return "A late penalty on your loan",
			hello + "A late penalty of " + amount + " was charged on loan " + l.Number + ", for an instalment past due." + left
	default: // paid off
		return "Your loan is paid off",
			hello + "Congratulations: loan " + l.Number + " is fully repaid. Thank you for banking with us."
	}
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
