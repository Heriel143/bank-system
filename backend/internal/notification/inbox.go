package notification

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/assistant/assistantevents"
	"github.com/Heriel143/bank-system/backend/internal/auth/authevents"
	"github.com/Heriel143/bank-system/backend/internal/core/coreevents"
	"github.com/Heriel143/bank-system/backend/internal/platform/events"
)

// Kinds of note: the filters in the app's inbox.
const (
	KindMoney    = "money"
	KindLoans    = "loans"
	KindSecurity = "security"
	KindSupport  = "support"
)

// A Note is what the app's inbox shows about an event: short, in English and
// Swahili, where an email would say it at length.
type Note struct {
	Kind    string
	Title   string
	Body    string
	TitleSw string
	BodySw  string
	Link    string // loan:<id> or account:<id>: where tapping it goes
}

// note writes the inbox note an event deserves, or nil for events the app's
// inbox doesn't show, like the wallet product's.
func note(evt events.Event) (*Note, error) {
	decode := func(v any) error {
		if err := json.Unmarshal(evt.Data, v); err != nil {
			return Permanent(fmt.Errorf("decode %s: %w", evt.Type, err))
		}
		return nil
	}
	switch evt.Type {
	case coreevents.TransferSent, coreevents.TransferReceived, coreevents.TransferHeld, coreevents.TransferRejected:
		var t coreevents.Transfer
		if err := decode(&t); err != nil {
			return nil, err
		}
		return transferNote(evt.Type, t), nil
	case coreevents.CashDeposited, coreevents.CashWithdrawn:
		var c coreevents.Cash
		if err := decode(&c); err != nil {
			return nil, err
		}
		amount, acc := tsh(c.Amount, c.Account.Currency), masked(c.Account.Number)
		n := &Note{Kind: KindMoney, Link: "account:" + c.Account.ID.String()}
		if evt.Type == coreevents.CashDeposited {
			n.Title, n.TitleSw = "Cash in", "Pesa taslimu imeingia"
			n.Body = amount + " to " + acc + " at " + c.BranchName + "."
			n.BodySw = amount + " kwenye " + acc + ", tawi la " + c.BranchName + "."
		} else {
			n.Title, n.TitleSw = "Cash out", "Pesa taslimu imetolewa"
			n.Body = amount + " from " + acc + " at " + c.BranchName + ". Not you? Call your branch."
			n.BodySw = amount + " kutoka " + acc + ", tawi la " + c.BranchName + ". Si wewe? Piga simu tawi lako."
		}
		return n, nil
	case coreevents.InterestPaid, coreevents.FeeCharged:
		var c coreevents.Charge
		if err := decode(&c); err != nil {
			return nil, err
		}
		acc, ccy := masked(c.Account.Number), c.Account.Currency
		n := &Note{Kind: KindMoney, Link: "account:" + c.Account.ID.String()}
		switch {
		case evt.Type == coreevents.InterestPaid:
			n.Title, n.TitleSw = "Interest paid", "Riba imelipwa"
			n.Body = tsh(c.Net, ccy) + " added to " + acc + ", after tax."
			n.BodySw = tsh(c.Net, ccy) + " imeongezwa kwenye " + acc + ", baada ya kodi."
		case c.Unpaid:
			n.Title, n.TitleSw = "Monthly fee not paid", "Ada ya mwezi haikulipwa"
			n.Body = acc + " didn't have " + tsh(c.Gross, ccy) + ". Nothing was taken."
			n.BodySw = acc + " haikuwa na " + tsh(c.Gross, ccy) + ". Hakuna kilichotolewa."
		default:
			n.Title, n.TitleSw = "Monthly fee", "Ada ya mwezi"
			n.Body = tsh(c.Gross, ccy) + " taken from " + acc + "."
			n.BodySw = tsh(c.Gross, ccy) + " imetolewa kwenye " + acc + "."
		}
		return n, nil
	case coreevents.AccountOpened:
		var a coreevents.Account
		if err := decode(&a); err != nil {
			return nil, err
		}
		return &Note{Kind: KindMoney, Link: "account:" + a.ID.String(),
			Title: "New account open", TitleSw: "Akaunti mpya imefunguliwa",
			Body:   a.ProductName + " in " + a.Currency + ", number " + a.Number + ".",
			BodySw: a.ProductName + " kwa " + a.Currency + ", namba " + a.Number + ".",
		}, nil
	case coreevents.KYCSubmitted, coreevents.KYCApproved, coreevents.KYCRejected, coreevents.KYCMoreInfo:
		var c coreevents.Customer
		if err := decode(&c); err != nil {
			return nil, err
		}
		return kycNote(evt.Type, c), nil
	case coreevents.LoanApplied, coreevents.LoanApproved, coreevents.LoanDeclined, coreevents.LoanDisbursed,
		coreevents.LoanDueSoon, coreevents.LoanRepaid, coreevents.LoanOverdue, coreevents.LoanPenalty, coreevents.LoanPaidOff:
		var l coreevents.Loan
		if err := decode(&l); err != nil {
			return nil, err
		}
		return loanNote(evt.Type, l, evt.OccurredAt), nil
	case authevents.PhoneTrusted, authevents.PhoneUntrusted, authevents.PINReset, authevents.PINChanged, authevents.BiometricOn:
		var p authevents.Phone
		if err := decode(&p); err != nil {
			return nil, err
		}
		return phoneNote(evt.Type, p), nil
	case assistantevents.CaseOpened, assistantevents.Replied:
		var c assistantevents.Case
		if err := decode(&c); err != nil {
			return nil, err
		}
		return supportNote(evt.Type, c), nil
	case coreevents.PaymentSent, coreevents.PaymentRefunded:
		var p coreevents.Payment
		if err := decode(&p); err != nil {
			return nil, err
		}
		return paymentNote(evt.Type, p), nil
	case coreevents.WithdrawalUsed, coreevents.WithdrawalReturned:
		var w coreevents.Withdrawal
		if err := decode(&w); err != nil {
			return nil, err
		}
		return withdrawalNote(evt.Type, w), nil
	case coreevents.StandingOrderRan, coreevents.StandingOrderFailed, coreevents.StandingOrderPaused:
		var o coreevents.StandingOrder
		if err := decode(&o); err != nil {
			return nil, err
		}
		return orderNote(evt.Type, o), nil
	case coreevents.RequestMade, coreevents.RequestPaid, coreevents.RequestDeclined:
		var m coreevents.MoneyRequest
		if err := decode(&m); err != nil {
			return nil, err
		}
		return requestNote(evt.Type, m), nil
	case coreevents.CardReady, coreevents.CardPINBlocked:
		var c coreevents.Card
		if err := decode(&c); err != nil {
			return nil, err
		}
		return cardNote(evt.Type, c), nil
	case coreevents.CardAuthorized, coreevents.CardDeclined, coreevents.CardReleased, coreevents.CardRefunded:
		var p coreevents.CardPayment
		if err := decode(&p); err != nil {
			return nil, err
		}
		return cardPaymentNote(evt.Type, p), nil
	case coreevents.WithdrawalCodesLocked:
		var c coreevents.CodesLocked
		if err := decode(&c); err != nil {
			return nil, err
		}
		return &Note{Kind: KindSecurity, Link: "withdraw",
			Title: "Cash codes cancelled", TitleSw: "Namba za kutoa pesa zimefutwa",
			Body:   "Someone tried wrong codes with your phone number. Your waiting codes were cancelled and the money is back.",
			BodySw: "Mtu amejaribu namba zisizo sahihi kwa namba yako ya simu. Namba zako zimefutwa na pesa zimerudi.",
		}, nil
	}
	return nil, nil
}

// cardNote is a physical card at its branch, or its PIN blocked. Tapping
// it opens the card.
func cardNote(typ string, c coreevents.Card) *Note {
	n := &Note{Kind: KindMoney, Link: "card:" + c.ID.String()}
	if typ == coreevents.CardPINBlocked {
		n.Kind = KindSecurity
		n.Title, n.TitleSw = "Card PIN blocked", "PIN ya kadi imefungwa"
		n.Body = "Three wrong PINs in a row on card •••• " + c.Last4 + ". Online payments still work: set a new PIN in Cards."
		n.BodySw = "PIN zisizo sahihi mara tatu mfululizo kwenye kadi •••• " + c.Last4 +
			". Malipo ya mtandaoni bado yanafanya kazi: weka PIN mpya kwenye Kadi."
		return n
	}
	n.Title, n.TitleSw = "Your card is ready", "Kadi yako iko tayari"
	n.Body = "Collect card •••• " + c.Last4 + " at " + c.Branch + ", then switch it on in Cards."
	n.BodySw = "Chukua kadi •••• " + c.Last4 + " katika " + c.Branch + ", kisha iwashe kwenye Kadi."
	return n
}

// cardPaymentNote is a card payment: approved, declined with why, given
// back, or refunded. Tapping it opens the card.
func cardPaymentNote(typ string, p coreevents.CardPayment) *Note {
	n := &Note{Kind: KindMoney, Link: "card:" + p.CardID.String()}
	amount := tsh(p.Amount, p.Currency)
	if p.ShopCurrency != "" {
		amount += " (" + tsh(p.ShopAmount, p.ShopCurrency) + ")"
	}
	card := "card •••• " + p.Last4
	acc := masked(p.Account.Number)
	switch typ {
	case coreevents.CardAuthorized:
		if p.Entry == "atm" {
			n.Title, n.TitleSw = "Cash out by card", "Pesa taslimu kwa kadi"
			n.Body = amount + " at " + p.Merchant + ", " + card + ". Not you? Freeze the card in Cards."
			n.BodySw = amount + " katika " + p.Merchant + ", kadi •••• " + p.Last4 + ". Si wewe? Zuia kadi kwenye Kadi."
			return n
		}
		n.Title, n.TitleSw = "Card payment", "Malipo kwa kadi"
		n.Body = amount + " at " + p.Merchant + ", " + card + ". Not you? Freeze the card in Cards."
		n.BodySw = amount + " kwa " + p.Merchant + ", kadi •••• " + p.Last4 + ". Si wewe? Zuia kadi kwenye Kadi."
	case coreevents.CardDeclined:
		why, whySw := declineWords(p.Reason)
		n.Title, n.TitleSw = "Card declined", "Kadi imekataliwa"
		n.Body = amount + " at " + p.Merchant + ": " + why + "."
		n.BodySw = amount + " kwa " + p.Merchant + ": " + whySw + "."
	case coreevents.CardReleased:
		n.Title, n.TitleSw = "Card hold released", "Pesa za kadi zimeachiliwa"
		n.Body = amount + " held for " + p.Merchant + " is back in " + acc + "."
		n.BodySw = amount + " zilizozuiwa kwa " + p.Merchant + " zimerudi kwenye " + acc + "."
	default:
		n.Title, n.TitleSw = "Card refund", "Marejesho kwa kadi"
		n.Body = p.Merchant + " gave back " + amount + ", to " + acc + "."
		n.BodySw = p.Merchant + " amerudisha " + amount + ", kwenye " + acc + "."
	}
	return n
}

// declineWords say why a card was declined, in English and Swahili.
func declineWords(reason string) (string, string) {
	if w, ok := map[string][2]string{
		"card_closed":            {"the card is cancelled", "kadi imefutwa"},
		"card_expired":           {"the card has expired", "kadi imeisha muda"},
		"card_not_active":        {"the card isn't switched on yet", "kadi bado haijawashwa"},
		"card_frozen":            {"the card is frozen", "kadi imezuiwa"},
		"online_off":             {"online payments are off", "malipo ya mtandaoni yamezimwa"},
		"contactless_off":        {"tap to pay is off", "kugusa kulipa kumezimwa"},
		"abroad_off":             {"use abroad is off", "matumizi nje ya nchi yamezimwa"},
		"virtual_online_only":    {"a virtual card pays online only", "kadi pepe hulipa mtandaoni tu"},
		"cvv_wrong":              {"the security code was wrong", "namba ya usalama si sahihi"},
		"expiry_wrong":           {"the expiry date was wrong", "tarehe ya mwisho si sahihi"},
		"pin_required":           {"the card PIN is needed", "PIN ya kadi inahitajika"},
		"pin_wrong":              {"the PIN was wrong", "PIN si sahihi"},
		"pin_blocked":            {"the card PIN is blocked", "PIN ya kadi imefungwa"},
		"insufficient_funds":     {"not enough money", "pesa hazitoshi"},
		"limit_exceeded":         {"over the card's daily limit", "zaidi ya kikomo cha kadi cha siku"},
		"risk_declined":          {"stopped by our checks, to keep you safe", "imezuiwa na ukaguzi wetu, kwa usalama wako"},
		"currency_not_supported": {"this currency isn't taken", "sarafu hii haipokelewi"},
		"account_not_active":     {"the account can't pay", "akaunti haiwezi kulipa"},
	}[reason]; ok {
		return w[0], w[1]
	}
	return "the bank declined it", "benki imeikataa"
}

// orderNote is a standing order's payment, or why it didn't go. Tapping it
// opens the order.
func orderNote(typ string, o coreevents.StandingOrder) *Note {
	amount := tsh(o.Amount, o.Currency)
	next, nextSw := longDate(o.NextRun)
	n := &Note{Kind: KindMoney, Link: "standing-order:" + o.ID.String()}
	why, whySw := orderReason(o.Reason)
	switch typ {
	case coreevents.StandingOrderRan:
		n.Title, n.TitleSw = "Standing order paid", "Agizo la kudumu limelipwa"
		n.Body = stop(amount+" to "+o.PayeeName) + " Next on " + next + "."
		n.BodySw = stop(amount+" kwa "+o.PayeeName) + " Tena tarehe " + nextSw + "."
		if o.Result == "held" {
			n.Body = amount + " to " + o.PayeeName + " is with the bank for a check."
			n.BodySw = amount + " kwa " + o.PayeeName + " zinakaguliwa na benki."
		}
		if o.Status == "ended" {
			n.Body = stop(amount+" to "+o.PayeeName) + " That was the last one."
			n.BodySw = stop(amount+" kwa "+o.PayeeName) + " Hilo lilikuwa la mwisho."
		}
	case coreevents.StandingOrderFailed:
		n.Title, n.TitleSw = "Standing order didn't go", "Agizo la kudumu halikwenda"
		n.Body = amount + " to " + o.PayeeName + ": " + why + ". We'll try again on " + next + "."
		n.BodySw = amount + " kwa " + o.PayeeName + ": " + whySw + ". Tutajaribu tena tarehe " + nextSw + "."
	default:
		n.Kind = KindSecurity
		n.Title, n.TitleSw = "Standing order paused", "Agizo la kudumu limesimamishwa"
		n.Body = amount + " to " + o.PayeeName + " failed 3 times: " + why + ". Resume it when it can go."
		n.BodySw = amount + " kwa " + o.PayeeName + " limeshindwa mara 3: " + whySw + ". Lirudishe likiweza kwenda."
	}
	return n
}

// requestNote is a money request: asked of the customer, or their own
// paid or declined. Tapping it opens the request.
func requestNote(typ string, m coreevents.MoneyRequest) *Note {
	amount := tsh(m.Amount, m.Currency)
	n := &Note{Kind: KindMoney, Link: "request:" + m.ID.String()}
	switch typ {
	case coreevents.RequestMade:
		n.Title, n.TitleSw = "Money request", "Ombi la pesa"
		n.Body = m.Requester.MaskedName + " asks you for " + amount
		n.BodySw = m.Requester.MaskedName + " anakuomba " + amount
		if m.Note != "" {
			n.Body += ": " + m.Note
			n.BodySw += ": " + m.Note
		}
		n.Body, n.BodySw = stop(n.Body), stop(n.BodySw)
	case coreevents.RequestPaid:
		n.Title, n.TitleSw = "Request paid", "Ombi limelipwa"
		n.Body = m.Payer.MaskedName + " paid your request for " + amount + "."
		n.BodySw = m.Payer.MaskedName + " amelipa ombi lako la " + amount + "."
	default:
		n.Title, n.TitleSw = "Request declined", "Ombi limekataliwa"
		n.Body = m.Payer.MaskedName + " declined your request for " + amount + "."
		n.BodySw = m.Payer.MaskedName + " amekataa ombi lako la " + amount + "."
	}
	return n
}

// longDate is 2027-01-25 as people write it: 25 Jan 2027, and 25 Januari
// 2027 in Kiswahili. Anything else stays as it came.
func longDate(iso string) (string, string) {
	d, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return iso, iso
	}
	sw := [...]string{"Januari", "Februari", "Machi", "Aprili", "Mei", "Juni", "Julai", "Agosti",
		"Septemba", "Oktoba", "Novemba", "Desemba"}[d.Month()-1]
	return d.Format("2 Jan 2006"), fmt.Sprintf("%d %s %d", d.Day(), sw, d.Year())
}

// stop ends a sentence, once: Grace M. already has its full stop.
func stop(s string) string {
	if strings.HasSuffix(s, ".") {
		return s
	}
	return s + "."
}

// orderReason is why a standing order didn't go, in a few words.
func orderReason(code string) (string, string) {
	switch code {
	case "insufficient_funds", "min_balance":
		return "not enough money", "pesa haitoshi"
	case "own_limit", "transfer_limit":
		return "over the daily limit", "imezidi kikomo cha siku"
	case "payee_gone", "recipient_not_found", "payee_not_found", "recipient_unavailable":
		return "the payee can't be paid", "mpokeaji hawezi kulipwa"
	case "account_not_active", "account_dormant":
		return "the account can't pay", "akaunti haiwezi kulipa"
	}
	return "the bank couldn't pay it", "benki haikuweza kulipa"
}

// withdrawalNote is a cash code: paid out at an agent or ATM, or its money
// back. Tapping it opens the account.
func withdrawalNote(typ string, w coreevents.Withdrawal) *Note {
	n := &Note{Kind: KindMoney, Link: "account:" + w.Account.ID.String()}
	acc := masked(w.Account.Number)
	if typ == coreevents.WithdrawalUsed {
		n.Title, n.TitleSw = "Cash out", "Pesa taslimu imetolewa"
		n.Body = tsh(w.Amount, w.Currency) + " from " + acc + " at " + w.UsedBy + ". Not you? Call us."
		n.BodySw = tsh(w.Amount, w.Currency) + " kutoka " + acc + " kwa " + w.UsedBy + ". Si wewe? Tupigie simu."
		return n
	}
	back := tsh(w.Amount+w.Fee, w.Currency)
	if w.Status == "expired" {
		n.Title, n.TitleSw = "Cash code expired", "Namba ya kutoa pesa imeisha muda"
		n.Body = "It wasn't used in 30 minutes. " + back + " is back in " + acc + "."
		n.BodySw = "Haikutumika ndani ya dakika 30. " + back + " zimerudi kwenye " + acc + "."
	} else {
		n.Title, n.TitleSw = "Cash code cancelled", "Namba ya kutoa pesa imefutwa"
		n.Body = back + " is back in " + acc + "."
		n.BodySw = back + " zimerudi kwenye " + acc + "."
	}
	return n
}

// paymentNote is a payment out of the bank: over TIPS, or a bill. Tapping
// it opens the receipt; LUKU's token is in the note itself, for the meter.
func paymentNote(typ string, p coreevents.Payment) *Note {
	amount := tsh(p.Amount, p.Currency)
	n := &Note{Kind: KindMoney, Link: "payment:" + p.ID.String()}
	if typ == coreevents.PaymentRefunded {
		n.Title, n.TitleSw = "Payment returned", "Malipo yamerudishwa"
		n.Body = amount + " to " + p.TargetName + " didn't go through. The money and the fee are back in " +
			masked(p.Account.Number) + "."
		n.BodySw = amount + " kwenda " + p.TargetName + " hayakufanikiwa. Pesa na ada zimerudi kwenye " +
			masked(p.Account.Number) + "."
		return n
	}
	switch {
	case p.Kind == "tips":
		who := p.PayeeName
		if who == "" {
			who = p.Reference
		}
		n.Title, n.TitleSw = "Sent to "+who, "Umetuma kwa "+who
		n.Body = amount + " to " + p.TargetName + ". TIPS reference " + p.Receipt + "."
		n.BodySw = amount + " kwenda " + p.TargetName + ". Kumbukumbu ya TIPS " + p.Receipt + "."
	case p.Kind == "gepg":
		n.Title, n.TitleSw = "Government bill paid", "Bili ya serikali imelipwa"
		n.Body = amount + " to " + p.TargetName + ", control number " + p.Target + ". Receipt " + p.Receipt + "."
		n.BodySw = amount + " kwa " + p.TargetName + ", namba ya malipo " + p.Target + ". Risiti " + p.Receipt + "."
	case p.Token != "":
		n.Title, n.TitleSw = "Paid "+p.TargetName, "Umelipa "+p.TargetName
		n.Body = amount + " for meter " + p.Reference + ". Token " + groups(p.Token) + "."
		n.BodySw = amount + " kwa mita " + p.Reference + ". Tokeni " + groups(p.Token) + "."
	default:
		n.Title, n.TitleSw = "Paid "+p.TargetName, "Umelipa "+p.TargetName
		n.Body = amount + " for " + p.Reference + ". Receipt " + p.Receipt + "."
		n.BodySw = amount + " kwa " + p.Reference + ". Risiti " + p.Receipt + "."
	}
	return n
}

// groups writes a token in fours, as meters show it: 1234 5678 9012 3456 7890.
func groups(s string) string {
	var b strings.Builder
	for i, r := range s {
		if i > 0 && i%4 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func transferNote(typ string, t coreevents.Transfer) *Note {
	amount := tsh(t.Amount, t.Currency)
	own := t.From.UserID == t.To.UserID
	n := &Note{Kind: KindMoney, Link: "account:" + t.From.AccountID.String()}
	switch typ {
	case coreevents.TransferSent:
		if own {
			n.Title, n.TitleSw = "Moved between your accounts", "Umehamisha kati ya akaunti zako"
			n.Body = amount + " from " + masked(t.From.AccountNumber) + " to " + masked(t.To.AccountNumber) + "."
			n.BodySw = amount + " kutoka " + masked(t.From.AccountNumber) + " kwenda " + masked(t.To.AccountNumber) + "."
		} else {
			n.Title, n.TitleSw = "Sent to "+t.To.MaskedName, "Umetuma kwa "+t.To.MaskedName
			n.Body = amount + " from " + masked(t.From.AccountNumber) + "."
			n.BodySw = amount + " kutoka " + masked(t.From.AccountNumber) + "."
		}
		if t.Fee > 0 {
			n.Body += " Fee " + tsh(t.Fee, t.Currency) + "."
			n.BodySw += " Ada " + tsh(t.Fee, t.Currency) + "."
		}
	case coreevents.TransferReceived:
		if own {
			return nil // the sent note says it all
		}
		n.Link = "account:" + t.To.AccountID.String()
		n.Title, n.TitleSw = "Money in from "+t.From.MaskedName, "Pesa kutoka kwa "+t.From.MaskedName
		n.Body = amount + " to " + masked(t.To.AccountNumber) + "."
		n.BodySw = amount + " kwenye " + masked(t.To.AccountNumber) + "."
	case coreevents.TransferHeld:
		n.Title, n.TitleSw = "Transfer being checked", "Uhamisho unakaguliwa"
		n.Body = amount + " to " + t.To.MaskedName + " waits for a check. Nothing has left yet."
		n.BodySw = amount + " kwa " + t.To.MaskedName + " inasubiri ukaguzi. Hakuna kilichotoka bado."
	default: // rejected
		n.Title, n.TitleSw = "Transfer didn't go", "Uhamisho haukufanyika"
		n.Body = amount + " to " + t.To.MaskedName + ". Nothing left your account."
		n.BodySw = amount + " kwa " + t.To.MaskedName + ". Hakuna kilichotoka kwenye akaunti yako."
	}
	return n
}

func kycNote(typ string, c coreevents.Customer) *Note {
	n := &Note{Kind: KindSecurity}
	switch typ {
	case coreevents.KYCSubmitted:
		n.Title, n.TitleSw = "Documents received", "Nyaraka zimepokelewa"
		n.Body, n.BodySw = "We're checking your details.", "Tunakagua taarifa zako."
	case coreevents.KYCApproved:
		n.Title, n.TitleSw = "You're verified", "Umethibitishwa"
		n.Body, n.BodySw = "You can open accounts now.", "Sasa unaweza kufungua akaunti."
	case coreevents.KYCMoreInfo:
		n.Title, n.TitleSw = "We need a little more", "Tunahitaji zaidi kidogo"
		n.Body, n.BodySw = c.Reason, c.Reason
	default:
		n.Title, n.TitleSw = "Identity not confirmed", "Utambulisho haujathibitishwa"
		n.Body, n.BodySw = c.Reason, c.Reason
	}
	return n
}

func loanNote(typ string, l coreevents.Loan, at time.Time) *Note {
	amount := tsh(l.Amount, l.Currency)
	n := &Note{Kind: KindLoans, Link: "loan:" + l.ID.String()}
	owe, oweSw := "", ""
	if l.Outstanding > 0 {
		owe, oweSw = " You owe "+tsh(l.Outstanding, l.Currency)+".", " Unadaiwa "+tsh(l.Outstanding, l.Currency)+"."
	}
	due, dueSw := dayMonth(l.DueDate, false), dayMonth(l.DueDate, true)
	switch typ {
	case coreevents.LoanApplied:
		n.Link = "" // an application isn't a loan yet
		n.Title, n.TitleSw = "Application received", "Ombi limepokelewa"
		n.Body = l.ProductName + " of " + amount + ". A loan officer will review it."
		n.BodySw = l.ProductName + " ya " + amount + ". Afisa wa mikopo atalikagua."
	case coreevents.LoanApproved:
		n.Link = ""
		n.Title, n.TitleSw = "Loan approved", "Mkopo umeidhinishwa"
		n.Body = l.ProductName + " of " + amount + ". The money comes shortly."
		n.BodySw = l.ProductName + " ya " + amount + ". Pesa zitaingia hivi karibuni."
	case coreevents.LoanDeclined:
		n.Link = ""
		n.Title, n.TitleSw = "Application not approved", "Ombi halikuidhinishwa"
		n.Body, n.BodySw = l.Reason, l.Reason
	case coreevents.LoanDisbursed:
		n.Title, n.TitleSw = "Loan paid out", "Mkopo umetolewa"
		n.Body = amount + " is in your account. Instalment " + tsh(l.Instalment, l.Currency) + " a month."
		n.BodySw = amount + " iko kwenye akaunti yako. Rejesho " + tsh(l.Instalment, l.Currency) + " kwa mwezi."
	case coreevents.LoanDueSoon:
		days := daysUntil(l.DueDate, at)
		n.Title, n.TitleSw = "Instalment in "+strconv.Itoa(days)+" days", "Rejesho baada ya siku "+strconv.Itoa(days)
		if days == 1 {
			n.Title = "Instalment tomorrow"
			n.TitleSw = "Rejesho kesho"
		}
		n.Body = amount + " for your " + l.ProductName + " on " + due + ". Keep it in your account."
		n.BodySw = amount + " kwa " + l.ProductName + " tarehe " + dueSw + ". Iweke kwenye akaunti yako."
	case coreevents.LoanRepaid:
		n.Title, n.TitleSw = "Instalment collected", "Rejesho limepokelewa"
		n.Body = amount + " toward " + l.Number + "." + owe
		n.BodySw = amount + " kwa " + l.Number + "." + oweSw
	case coreevents.LoanOverdue:
		n.Title, n.TitleSw = "Instalment overdue", "Rejesho limechelewa"
		n.Body = amount + " due on " + due + " is unpaid. Pay it soon to avoid a penalty."
		n.BodySw = amount + " iliyotakiwa tarehe " + dueSw + " haijalipwa. Ilipe mapema kuepuka adhabu."
	case coreevents.LoanPenalty:
		n.Title, n.TitleSw = "Late penalty", "Adhabu ya kuchelewa"
		n.Body = amount + " added to " + l.Number + "." + owe
		n.BodySw = amount + " imeongezwa kwenye " + l.Number + "." + oweSw
	default: // paid off
		n.Title, n.TitleSw = "Loan paid off", "Mkopo umelipwa wote"
		n.Body = l.Number + " is fully repaid. Thank you."
		n.BodySw = l.Number + " umelipwa wote. Asante."
	}
	return n
}

// supportNote is about the customer's support chat: it opens the chat.
func supportNote(typ string, c assistantevents.Case) *Note {
	n := &Note{Kind: KindSupport, Link: "support:" + c.CaseID.String()}
	if typ == assistantevents.CaseOpened {
		n.Title, n.TitleSw = "We've got your message", "Tumepokea ujumbe wako"
		n.Body = "A person from Kilele Bank will reply in the chat, usually within a working day."
		n.BodySw = "Mtu wa Kilele Bank atajibu kwenye mazungumzo, kwa kawaida ndani ya siku moja ya kazi."
		return n
	}
	who, whoSw := "Kilele Bank", "Kilele Bank"
	if c.StaffName != "" {
		who, whoSw = c.StaffName+" from Kilele Bank", c.StaffName+" wa Kilele Bank"
	}
	n.Title, n.TitleSw = "BOT support replied", "Huduma ya BOT imejibu"
	n.Body = who + ": " + c.Preview
	n.BodySw = whoSw + ": " + c.Preview
	return n
}

func phoneNote(typ string, p authevents.Phone) *Note {
	name, nameSw := p.DeviceName, p.DeviceName
	if name == "" {
		name, nameSw = "A phone", "Simu"
	}
	n := &Note{Kind: KindSecurity}
	switch typ {
	case authevents.PhoneTrusted:
		n.Title, n.TitleSw = "New sign-in", "Kuingia kupya"
		n.Body = name + " can now sign in with your PIN. Not you? Forget it in Profile."
		n.BodySw = nameSw + " sasa inaweza kuingia kwa PIN yako. Si wewe? Iondoe kwenye Wasifu."
	case authevents.PhoneUntrusted:
		n.Title, n.TitleSw = "Phone signed out", "Simu imetolewa"
		n.Body = name + ": five wrong PINs. Check the phone again to sign in."
		n.BodySw = nameSw + ": PIN isiyo sahihi mara tano. Thibitisha simu tena ili kuingia."
	case authevents.PINReset:
		n.Title, n.TitleSw = "PIN reset", "PIN imewekwa upya"
		n.Body = "On " + name + ". Your other phones were signed out."
		n.BodySw = "Kwenye " + nameSw + ". Simu zako nyingine zimetolewa."
	case authevents.PINChanged:
		n.Title, n.TitleSw = "PIN changed", "PIN imebadilishwa"
		n.Body = "Not you? Call your branch at once."
		n.BodySw = "Si wewe? Piga simu tawi lako mara moja."
	default: // biometric on
		n.Title, n.TitleSw = "Fingerprint sign-in on", "Alama ya kidole imewashwa"
		n.Body = "On " + name + ". Turn it off in Profile."
		n.BodySw = "Kwenye " + nameSw + ". Izime kwenye Wasifu."
	}
	return n
}

// tsh formats minor units as the app does: TSh 25,000 or TSh 2,140.55, the
// cents only when there are some. Other currencies go after the figure.
func tsh(amount int64, currency string) string {
	neg := amount < 0
	if neg {
		amount = -amount
	}
	whole, cents := amount/100, amount%100
	if currency == "JPY" {
		whole, cents = amount, 0
	}
	digits := strconv.FormatInt(whole, 10)
	var b strings.Builder
	for i, d := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(d)
	}
	figure := b.String()
	if cents != 0 {
		figure += fmt.Sprintf(".%02d", cents)
	}
	if neg {
		figure = "−" + figure
	}
	if currency == "TZS" {
		return "TSh " + figure
	}
	return figure + " " + currency
}

var monthsSw = [...]string{"Januari", "Februari", "Machi", "Aprili", "Mei", "Juni", "Julai", "Agosti",
	"Septemba", "Oktoba", "Novemba", "Desemba"}

// dayMonth shows a YYYY-MM-DD date like 4 Jan, or 4 Januari in Swahili.
func dayMonth(date string, sw bool) string {
	d, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	if sw {
		return strconv.Itoa(d.Day()) + " " + monthsSw[d.Month()-1]
	}
	return d.Format("2 Jan")
}

// daysUntil counts days from at to a YYYY-MM-DD date, at least one, in Dar es
// Salaam's calendar.
func daysUntil(date string, at time.Time) int {
	eat := time.FixedZone("EAT", 3*60*60)
	d, err := time.ParseInLocation(time.DateOnly, date, eat)
	if err != nil {
		return 1
	}
	y, m, day := at.In(eat).Date()
	today := time.Date(y, m, day, 0, 0, 0, 0, eat)
	if n := int(d.Sub(today).Hours() / 24); n > 1 {
		return n
	}
	return 1
}
