package core

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Heriel143/bank-system/backend/internal/platform/apperr"
	"github.com/Heriel143/bank-system/backend/internal/platform/authn"
	"github.com/google/uuid"
	"github.com/signintech/gopdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

// Statements: one account, one month, from the ledger: the balance before,
// every entry with the balance after it, and the balance at the end. As a PDF
// for people, or CSV for spreadsheets.

// BankName is printed on every statement.
const BankName = "Kilele Bank"

// Errors clients see.
var ErrBadMonth = apperr.FieldError("month", "invalid_month", "must be a month, like 2026-11, and not in the future")

// Statement is everything printed on a statement.
type Statement struct {
	BankName       string          `json:"bank_name"`
	CustomerName   string          `json:"customer_name"`
	CustomerNumber string          `json:"customer_number"`
	AccountNumber  string          `json:"account_number"`
	ProductName    string          `json:"product_name"`
	BranchName     string          `json:"branch_name"`
	Currency       string          `json:"currency"`
	Month          string          `json:"month"` // YYYY-MM
	From           time.Time       `json:"from"`
	To             time.Time       `json:"to"` // the first moment after the month, or now for this month
	Opening        int64           `json:"opening"`
	MoneyIn        int64           `json:"money_in"`
	MoneyOut       int64           `json:"money_out"`
	Closing        int64           `json:"closing"`
	Lines          []StatementLine `json:"lines"`
	Truncated      bool            `json:"truncated,omitempty"`
	GeneratedAt    time.Time       `json:"generated_at"`
}

// parseMonth reads YYYY-MM as the month's first and last moments in Dar es
// Salaam: this month runs to now; a future month is no month at all.
func parseMonth(month string, now time.Time) (time.Time, time.Time, error) {
	t, err := time.ParseInLocation("2006-01", month, EAT)
	if err != nil {
		return time.Time{}, time.Time{}, ErrBadMonth
	}
	from, to := t, t.AddDate(0, 1, 0)
	if from.After(now) {
		return time.Time{}, time.Time{}, ErrBadMonth
	}
	if to.After(now) {
		to = now
	}
	return from, to, nil
}

// statement builds an account's statement for a month.
func (s *Service) statement(ctx context.Context, acc Account, month string) (Statement, error) {
	now := s.Now()
	from, to, err := parseMonth(month, now)
	if err != nil {
		return Statement{}, err
	}
	c, err := s.q.GetCustomer(ctx, acc.CustomerID)
	if err != nil {
		return Statement{}, fmt.Errorf("get customer: %w", err)
	}
	b, err := s.q.GetBranch(ctx, acc.BranchID)
	if err != nil {
		return Statement{}, fmt.Errorf("get branch: %w", err)
	}
	led, err := s.ledger.Statement(ctx, acc.ledgerID, from, to)
	if err != nil {
		return Statement{}, err
	}
	st := Statement{
		BankName:       BankName,
		CustomerName:   strings.Join(strings.Fields(c.FirstName+" "+c.MiddleName+" "+c.LastName), " "),
		CustomerNumber: c.CustomerNumber,
		AccountNumber:  acc.AccountNumber,
		ProductName:    acc.Product.Name,
		BranchName:     b.Name,
		Currency:       acc.Currency,
		Month:          month,
		From:           from,
		To:             to,
		Opening:        led.Opening,
		Closing:        led.Closing,
		Lines:          led.Lines,
		Truncated:      led.Truncated,
		GeneratedAt:    now,
	}
	for _, l := range led.Lines {
		if l.Amount > 0 {
			st.MoneyIn += l.Amount
		} else {
			st.MoneyOut -= l.Amount
		}
	}
	return st, nil
}

// MyStatement returns one of the user's accounts' statements for a month.
func (s *Service) MyStatement(ctx context.Context, userID, accountID uuid.UUID, month string) (Statement, error) {
	acc, err := s.MyAccount(ctx, userID, accountID)
	if err != nil {
		return Statement{}, err
	}
	return s.statement(ctx, acc, month)
}

// StatementForStaff returns an account's statement, for staff who may see it.
func (s *Service) StatementForStaff(ctx context.Context, staff authn.User, accountID uuid.UUID, month string) (Statement, error) {
	acc, err := s.AccountForStaff(ctx, staff, accountID)
	if err != nil {
		return Statement{}, err
	}
	return s.statement(ctx, acc, month)
}

// FormatMoney writes minor units for people: TSh 1,250,000.00, USD -20.50.
func FormatMoney(amount int64, currency string) string {
	sign := ""
	if amount < 0 {
		sign, amount = "-", -amount
	}
	whole, cents := amount/100, amount%100
	digits := fmt.Sprintf("%d", whole)
	var b strings.Builder
	for i, d := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(d)
	}
	symbol := currency
	if currency == "TZS" {
		symbol = "TSh"
	}
	return fmt.Sprintf("%s %s%s.%02d", symbol, sign, b.String(), cents)
}

// WriteCSV writes a statement as CSV: one line per entry, after the
// opening balance, with the closing balance last. A cell that a spreadsheet
// would run as a formula gets a quote first.
func (st Statement) WriteCSV(w io.Writer) error {
	cw := csv.NewWriter(w)
	amount := func(a int64) string { return fmt.Sprintf("%.2f", float64(a)/100) }
	rows := [][]string{
		{"date", "description", "money_in", "money_out", "balance", "currency"},
		{st.From.Format(time.DateOnly), "Opening balance", "", "", amount(st.Opening), st.Currency},
	}
	for _, l := range st.Lines {
		in, out := "", ""
		if l.Amount > 0 {
			in = amount(l.Amount)
		} else {
			out = amount(-l.Amount)
		}
		rows = append(rows, []string{l.At.In(EAT).Format("2006-01-02 15:04"), csvSafe(l.Description), in, out,
			amount(l.Balance), st.Currency})
	}
	rows = append(rows, []string{st.To.Add(-time.Second).In(EAT).Format(time.DateOnly), "Closing balance", "", "",
		amount(st.Closing), st.Currency})
	if err := cw.WriteAll(rows); err != nil {
		return fmt.Errorf("write csv: %w", err)
	}
	return nil
}

func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// The bank's colours, as RGB.
var (
	green = [3]uint8{0x0B, 0x6E, 0x4F}
	gold  = [3]uint8{0xF2, 0xA9, 0x00}
	ink   = [3]uint8{0x1F, 0x29, 0x37}
	muted = [3]uint8{0x6B, 0x72, 0x80}
	rule  = [3]uint8{0xE5, 0xE7, 0xEB}
)

// PDF writes a statement as an A4 PDF.
func (st Statement) PDF() ([]byte, error) {
	const (
		margin = 40.0
		width  = 595.0 - 2*margin
		rowH   = 16.0
		bottom = 842.0 - 50
	)
	pdf := &gopdf.GoPdf{}
	pdf.Start(gopdf.Config{PageSize: *gopdf.PageSizeA4})
	pdf.SetInfo(gopdf.PdfInfo{
		Title: "Statement " + st.AccountNumber + " " + st.Month, Author: st.BankName, Creator: st.BankName,
		CreationDate: st.GeneratedAt,
	})
	if err := pdf.AddTTFFontData("regular", goregular.TTF); err != nil {
		return nil, fmt.Errorf("pdf font: %w", err)
	}
	if err := pdf.AddTTFFontData("bold", gobold.TTF); err != nil {
		return nil, fmt.Errorf("pdf font: %w", err)
	}
	color := func(c [3]uint8) { pdf.SetTextColor(c[0], c[1], c[2]) }
	font := func(name string, size float64) {
		pdf.SetFont(name, "", size) // the fonts are embedded: this can't fail
	}
	text := func(x, y, w float64, s string, align int) {
		pdf.SetXY(x, y)
		pdf.CellWithOption(&gopdf.Rect{W: w, H: rowH}, s, gopdf.CellOption{Align: align | gopdf.Middle})
	}
	page := 0
	header := func() float64 {
		pdf.AddPage()
		page++
		pdf.SetFillColor(green[0], green[1], green[2])
		pdf.RectFromUpperLeftWithStyle(0, 0, 595, 64, "F")
		pdf.SetFillColor(gold[0], gold[1], gold[2])
		pdf.RectFromUpperLeftWithStyle(0, 64, 595, 3, "F")
		font("bold", 18)
		color([3]uint8{255, 255, 255})
		text(margin, 16, width/2, st.BankName, gopdf.Left)
		font("regular", 10)
		text(margin+width/2, 16, width/2, "Account statement", gopdf.Right)
		text(margin+width/2, 32, width/2, fmt.Sprintf("Page %d", page), gopdf.Right)
		return 84
	}
	columns := []struct {
		label string
		w     float64
		align int
	}{
		{"Date", 70, gopdf.Left}, {"Description", width - 70 - 3*85, gopdf.Left},
		{"Money in", 85, gopdf.Right}, {"Money out", 85, gopdf.Right}, {"Balance", 85, gopdf.Right},
	}
	tableHead := func(y float64) float64 {
		font("bold", 9)
		color(muted)
		x := margin
		for _, c := range columns {
			text(x, y, c.w, c.label, c.align)
			x += c.w
		}
		pdf.SetStrokeColor(rule[0], rule[1], rule[2])
		pdf.SetLineWidth(0.8)
		pdf.Line(margin, y+rowH+2, margin+width, y+rowH+2)
		return y + rowH + 6
	}
	row := func(y float64, cells [5]string, bold bool) {
		if bold {
			font("bold", 9)
		} else {
			font("regular", 9)
		}
		color(ink)
		x := margin
		for i, c := range columns {
			s := cells[i]
			// Long descriptions are cut to fit their column, a character at a
			// time: never in the middle of one.
			for r := []rune(s); len(r) > 1; {
				if w, _ := pdf.MeasureTextWidth(s); w <= c.w-4 {
					break
				}
				r = r[:len(r)-1]
				s = strings.TrimRight(string(r), " ") + "…"
			}
			text(x, y, c.w, s, c.align)
			x += c.w
		}
	}

	y := header()
	// Who and what.
	font("bold", 12)
	color(ink)
	text(margin, y, width, st.CustomerName, gopdf.Left)
	font("regular", 9)
	color(muted)
	details := [][2]string{
		{"Customer number", st.CustomerNumber}, {"Account number", st.AccountNumber},
		{"Account", st.ProductName + " (" + st.Currency + ")"}, {"Branch", st.BranchName},
		{"Period", st.From.Format("2 January 2006") + " to " + st.To.Add(-time.Second).In(EAT).Format("2 January 2006")},
		{"Generated", st.GeneratedAt.In(EAT).Format("2 January 2006 15:04") + " EAT"},
	}
	y += rowH + 4
	for _, d := range details {
		color(muted)
		text(margin, y, 110, d[0], gopdf.Left)
		color(ink)
		text(margin+110, y, width-110, d[1], gopdf.Left)
		y += rowH - 2
	}
	// The month in four numbers.
	y += 10
	pdf.SetFillColor(0xF3, 0xF8, 0xF6)
	pdf.RectFromUpperLeftWithStyle(margin, y, width, 46, "F")
	boxes := [][2]string{
		{"Opening balance", FormatMoney(st.Opening, st.Currency)}, {"Money in", FormatMoney(st.MoneyIn, st.Currency)},
		{"Money out", FormatMoney(st.MoneyOut, st.Currency)}, {"Closing balance", FormatMoney(st.Closing, st.Currency)},
	}
	for i, bx := range boxes {
		x := margin + float64(i)*width/4
		font("regular", 8)
		color(muted)
		text(x+8, y+6, width/4-16, bx[0], gopdf.Left)
		font("bold", 11)
		color(green)
		text(x+8, y+22, width/4-16, bx[1], gopdf.Left)
	}
	y = tableHead(y + 62)

	money := func(a int64) string { return FormatMoney(a, st.Currency) }
	row(y, [5]string{st.From.Format("02 Jan"), "Opening balance", "", "", money(st.Opening)}, true)
	y += rowH
	for _, l := range st.Lines {
		if y > bottom {
			y = tableHead(header())
		}
		in, out := "", ""
		if l.Amount > 0 {
			in = money(l.Amount)
		} else {
			out = money(-l.Amount)
		}
		row(y, [5]string{l.At.In(EAT).Format("02 Jan 15:04"), l.Description, in, out, money(l.Balance)}, false)
		y += rowH
	}
	if y > bottom {
		y = tableHead(header())
	}
	pdf.Line(margin, y+2, margin+width, y+2)
	row(y+6, [5]string{"", "Closing balance", money(st.MoneyIn), money(st.MoneyOut), money(st.Closing)}, true)
	y += 2*rowH + 10
	font("regular", 8)
	color(muted)
	note := fmt.Sprintf("Interest is paid monthly on savings, less %d%% withholding tax. Questions? Visit your branch.",
		WithholdingTaxPercent)
	if st.Truncated {
		note = "This statement shows the month's first lines only: ask your branch for the rest. " + note
	}
	text(margin, min(y, bottom+20), width, note, gopdf.Left)

	var buf bytes.Buffer
	if _, err := pdf.WriteTo(&buf); err != nil {
		return nil, fmt.Errorf("write pdf: %w", err)
	}
	return buf.Bytes(), nil
}
