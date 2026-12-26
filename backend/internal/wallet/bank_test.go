package wallet_test

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"testing"
	"time"

	walletv1 "github.com/Heriel143/bank-system/backend/gen/wallet/v1"
	"github.com/Heriel143/bank-system/backend/internal/platform/grpcx"
	"github.com/Heriel143/bank-system/backend/internal/wallet"
	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// tzs is an amount in shillings, in minor units.
func tzs(shillings int64) int64 { return shillings * 100 }

// bank opens what a branch has: a vault funded from settlement, and a
// customer's account.
type bank struct {
	s          *wallet.Store
	settlement uuid.UUID
	vault      uuid.UUID
	customer   uuid.UUID
}

func newBank(t *testing.T, vaultCash int64) bank {
	t.Helper()
	s := newStore(t)
	settlement, err := s.SystemAccount(t.Context(), wallet.SettlementAccount, "TZS")
	if err != nil {
		t.Fatalf("TZS settlement: %v", err)
	}
	vault, err := s.BankAccount(t.Context(), wallet.BankCash, nil, "vault:"+uuid.NewString(), "TZS")
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	owner := uuid.New()
	customer, err := s.BankAccount(t.Context(), wallet.BankCustomer, &owner, "savings", "TZS")
	if err != nil {
		t.Fatalf("customer account: %v", err)
	}
	b := bank{s: s, settlement: settlement.ID, vault: vault.ID, customer: customer.ID}
	if vaultCash > 0 {
		// Cash arrives from our account at the central bank: the vault's
		// cash goes up, a debit; settlement goes down, a credit.
		b.post(t, uuid.NewString(), b.vault, b.settlement, vaultCash)
	}
	return b
}

// move posts amount from one account to another: a debit to the account
// whose balance the money raises, as each kind defines it.
func (b bank) move(key string, debit, credit uuid.UUID, amount int64, guarded ...uuid.UUID) (wallet.Transaction, bool, error) {
	return b.moveFloors(key, debit, credit, amount, wallet.NoOverdraft(guarded...))
}

func (b bank) moveFloors(key string, debit, credit uuid.UUID, amount int64, floors []wallet.Floor) (wallet.Transaction, bool, error) {
	return b.s.PostKeyed(context.Background(), key, wallet.NewTransaction{
		Description: "test",
		Postings: []wallet.Posting{
			{AccountID: debit, Direction: wallet.Debit, Amount: amount, Currency: "TZS"},
			{AccountID: credit, Direction: wallet.Credit, Amount: amount, Currency: "TZS"},
		},
	}, floors)
}

func (b bank) post(t *testing.T, key string, debit, credit uuid.UUID, amount int64, guarded ...uuid.UUID) {
	t.Helper()
	if _, _, err := b.move(key, debit, credit, amount, guarded...); err != nil {
		t.Fatalf("post: %v", err)
	}
}

func TestPostKeyed(t *testing.T) {
	t.Parallel()
	b := newBank(t, tzs(1_000_000))
	if got := balance(t, b.s, b.vault); got != tzs(1_000_000) {
		t.Fatalf("vault holds %d", got)
	}

	// A cash deposit: the vault's cash goes up, and so does what the bank owes.
	key := uuid.NewString()
	first, replayed, err := b.move(key, b.vault, b.customer, tzs(50_000), b.vault)
	if err != nil || replayed {
		t.Fatalf("deposit: replayed %v, %v", replayed, err)
	}
	// The same key again posts nothing, and returns the first transaction.
	again, replayed, err := b.move(key, b.vault, b.customer, tzs(50_000), b.vault)
	if err != nil || !replayed || again.ID != first.ID {
		t.Fatalf("replay: %s replayed %v, %v; want %s", again.ID, replayed, err, first.ID)
	}
	if got := balance(t, b.s, b.customer); got != tzs(50_000) {
		t.Errorf("customer holds %d, want %d", got, tzs(50_000))
	}
	// But not for a different movement of money: that's a bug in the caller.
	if _, _, err := b.move(key, b.vault, b.customer, tzs(1), b.vault); !errors.Is(err, wallet.ErrKeyReused) {
		t.Errorf("same key, different amount: err = %v, want ErrKeyReused", err)
	}

	// A withdrawal of more than the customer holds is refused, whole.
	if _, _, err := b.move(uuid.NewString(), b.customer, b.vault, tzs(60_000), b.customer); !errors.Is(err, wallet.ErrInsufficientFunds) {
		t.Errorf("overdraft: err = %v, want ErrInsufficientFunds", err)
	}
	if got := balance(t, b.s, b.customer); got != tzs(50_000) {
		t.Errorf("after the refusal, customer holds %d", got)
	}

	// Frozen, the account takes nothing in and lets nothing out.
	if _, err := b.s.SetFrozen(t.Context(), b.customer, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.move(uuid.NewString(), b.vault, b.customer, tzs(1), b.vault); !errors.Is(err, wallet.ErrWalletFrozen) {
		t.Errorf("into a frozen account: err = %v, want ErrWalletFrozen", err)
	}
	b.s.SetFrozen(t.Context(), b.customer, false)

	// A savings account keeps its minimum: 50,000 held, 10,000 minimum, so
	// 45,000 is too much to pay out, and 40,000 is fine.
	floor := []wallet.Floor{{AccountID: b.customer, Min: tzs(10_000)}}
	if _, _, err := b.moveFloors(uuid.NewString(), b.customer, b.vault, tzs(45_000), floor); !errors.Is(err, wallet.ErrInsufficientFunds) {
		t.Errorf("below the minimum: err = %v, want ErrInsufficientFunds", err)
	}
	if _, _, err := b.moveFloors(uuid.NewString(), b.customer, b.vault, tzs(40_000), floor); err != nil {
		t.Errorf("down to the minimum: %v", err)
	}
	b.post(t, uuid.NewString(), b.vault, b.customer, tzs(40_000)) // back to 50,000

	activity, err := b.s.Activity(t.Context(), b.customer, 0, 10)
	if err != nil || len(activity) != 3 || activity[2].Description != "test" || activity[2].Amount != tzs(50_000) {
		t.Errorf("activity: %+v, %v", activity, err)
	}
}

func TestPostKeyedRefuses(t *testing.T) {
	t.Parallel()
	b := newBank(t, 0)
	one := func(acc uuid.UUID, d wallet.Direction, amount int64, ccy string) wallet.Posting {
		return wallet.Posting{AccountID: acc, Direction: d, Amount: amount, Currency: ccy}
	}
	tests := []struct {
		name     string
		postings []wallet.Posting
		rule     string // a rule's code, or "" for a validation error
	}{
		{"one posting", []wallet.Posting{one(b.vault, wallet.Debit, 100, "TZS")}, ""},
		{"unbalanced", []wallet.Posting{one(b.vault, wallet.Debit, 100, "TZS"), one(b.customer, wallet.Credit, 99, "TZS")}, "unbalanced"},
		{"zero", []wallet.Posting{one(b.vault, wallet.Debit, 0, "TZS"), one(b.customer, wallet.Credit, 0, "TZS")}, ""},
		{"wrong currency", []wallet.Posting{one(b.vault, wallet.Debit, 100, "USD"), one(b.settlement, wallet.Credit, 100, "USD")}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := b.s.PostKeyed(t.Context(), uuid.NewString(), wallet.NewTransaction{Description: "x", Postings: tt.postings}, nil)
			if err == nil {
				t.Fatal("no error")
			}
			if tt.rule != "" && !errors.Is(err, wallet.ErrUnbalanced) {
				t.Errorf("err = %v, want %s", err, tt.rule)
			}
		})
	}
	if _, _, err := b.move("", b.vault, b.customer, 100); err == nil {
		t.Error("no key: no error")
	}
	if _, _, err := b.move(uuid.NewString(), b.vault, uuid.New(), 100); !errors.Is(err, wallet.ErrAccountNotFound) {
		t.Errorf("no such account: err = %v, want ErrAccountNotFound", err)
	}
	// A cash account opened twice by name is one account: a retry is safe.
	name := "vault:" + uuid.NewString()
	first, err := b.s.BankAccount(t.Context(), wallet.BankCash, nil, name, "TZS")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := b.s.BankAccount(t.Context(), wallet.BankCash, nil, name, "TZS"); err != nil || again.ID != first.ID {
		t.Errorf("open %s again: %s, %v; want %s", name, again.ID, err, first.ID)
	}
	// But never the wallet's own settlement account.
	if _, err := b.s.BankAccount(t.Context(), wallet.BankCash, nil, wallet.SettlementAccount, "TZS"); !errors.Is(err, wallet.ErrAccountExists) {
		t.Errorf("a cash account named settlement: err = %v, want ErrAccountExists", err)
	}
	if _, err := b.s.BankAccount(t.Context(), wallet.BankCash, nil, "vault:x", "XYZ"); err == nil {
		t.Error("an unsupported currency: no error")
	}
	// A customer may hold two accounts in one currency now.
	owner := uuid.New()
	for range 2 {
		if _, err := b.s.BankAccount(t.Context(), wallet.BankCustomer, &owner, "account", "TZS"); err != nil {
			t.Errorf("two accounts for one owner: %v", err)
		}
	}
}

// Many tellers paying out of one account at once can't take more than it holds.
func TestPostKeyedConcurrentWithdrawals(t *testing.T) {
	t.Parallel()
	b := newBank(t, tzs(100_000))
	b.post(t, uuid.NewString(), b.vault, b.customer, tzs(10_000), b.vault)
	errs := concurrently(20, func() error {
		_, _, err := b.move(uuid.NewString(), b.customer, b.vault, tzs(1_000), b.customer)
		return err
	})
	ok, refused := tally(t, errs)
	if ok != 10 || refused != 10 || balance(t, b.s, b.customer) != 0 {
		t.Errorf("%d paid, %d refused, %d left; want 10, 10, 0", ok, refused, balance(t, b.s, b.customer))
	}
	// And the same key, sent twenty times at once, posts once.
	key := uuid.NewString()
	b.post(t, uuid.NewString(), b.vault, b.customer, tzs(5_000), b.vault)
	errs = concurrently(20, func() error {
		_, _, err := b.move(key, b.customer, b.vault, tzs(1_000), b.customer)
		return err
	})
	if ok, _ := tally(t, errs); ok != 20 || balance(t, b.s, b.customer) != tzs(4_000) {
		t.Errorf("one key twenty times: %d ok, %d left; want 20, %d", ok, balance(t, b.s, b.customer), tzs(4_000))
	}
}

// The gRPC API turns the ledger's refusals into codes a client can act on.
func TestLedgerGRPC(t *testing.T) {
	t.Parallel()
	b := newBank(t, tzs(1_000))
	srv := grpcx.NewServer(slog.New(slog.DiscardHandler), insecure.NewCredentials())
	walletv1.RegisterLedgerServiceServer(srv, wallet.NewLedgerServer(b.s))
	lis := bufconn.Listen(1 << 20)
	go srv.Serve(lis)
	t.Cleanup(srv.Stop)
	conn, err := grpc.NewClient("passthrough:///bufconn",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	ledger := walletv1.NewLedgerServiceClient(conn)

	created, err := ledger.CreateAccount(t.Context(), &walletv1.CreateAccountRequest{
		Type: walletv1.AccountType_ACCOUNT_TYPE_CUSTOMER, OwnerId: uuid.NewString(), Name: "current", Currency: "TZS",
	})
	if err != nil || created.GetAccount().GetType() != walletv1.AccountType_ACCOUNT_TYPE_CUSTOMER {
		t.Fatalf("create: %v, %v", created, err)
	}
	id := created.GetAccount().GetId()
	post := func(key string, amount int64, debit, credit string, guarded ...string) (*walletv1.PostResponse, error) {
		return ledger.Post(t.Context(), &walletv1.PostRequest{
			IdempotencyKey: key, Description: "Cash deposit",
			Postings: []*walletv1.Posting{
				{AccountId: debit, Direction: walletv1.Direction_DIRECTION_DEBIT, Amount: &walletv1.Money{AmountMinor: amount, Currency: "TZS"}},
				{AccountId: credit, Direction: walletv1.Direction_DIRECTION_CREDIT, Amount: &walletv1.Money{AmountMinor: amount, Currency: "TZS"}},
			},
			NoOverdraftAccountIds: guarded,
		})
	}
	// A cash deposit: debit the vault, whose cash goes up, and credit the customer.
	resp, err := post("k1", tzs(400), b.vault.String(), id, b.vault.String())
	if err != nil || len(resp.GetEntries()) != 2 || resp.GetReplayed() {
		t.Fatalf("post: %v, %v", resp, err)
	}
	if resp, _ := post("k1", tzs(400), b.vault.String(), id, b.vault.String()); !resp.GetReplayed() {
		t.Error("replay not marked")
	}
	balances, err := ledger.GetBalances(t.Context(), &walletv1.GetBalancesRequest{AccountIds: []string{id, b.vault.String()}})
	if err != nil || balances.GetBalances()[0].GetBalance().GetAmountMinor() != tzs(400) ||
		balances.GetBalances()[1].GetBalance().GetAmountMinor() != tzs(1_400) {
		t.Errorf("balances: %v, %v", balances, err)
	}
	entries, err := ledger.ListEntries(t.Context(), &walletv1.ListEntriesRequest{AccountId: id, PageSize: 10})
	if err != nil || len(entries.GetEntries()) != 1 || entries.GetEntries()[0].GetDescription() != "Cash deposit" {
		t.Errorf("entries: %v, %v", entries, err)
	}

	// Paying out more than the customer holds: FailedPrecondition, insufficient_funds.
	_, err = post("k2", tzs(10_000), id, b.vault.String(), id)
	if st := status.Convert(err); st.Code() != codes.FailedPrecondition {
		t.Errorf("overdraft: %v, want FailedPrecondition", err)
	}
	if _, err := ledger.Post(t.Context(), &walletv1.PostRequest{IdempotencyKey: "k3", Description: "x"}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("no postings: %v, want InvalidArgument", err)
	}
	if _, err := ledger.SetFrozen(t.Context(), &walletv1.SetFrozenRequest{AccountId: uuid.NewString(), Frozen: true}); status.Code(err) != codes.NotFound {
		t.Errorf("freeze no such account: %v, want NotFound", err)
	}
}

// The bank's own books: income and liabilities rise with credits, expenses
// with debits; balances can be read at a past moment; and a statement's
// opening balance plus its lines is its closing balance.
func TestBankBooksAndStatements(t *testing.T) {
	t.Parallel()
	b := newBank(t, tzs(100_000))
	s := b.s
	open := func(kind string) uuid.UUID {
		t.Helper()
		acc, err := s.BankAccount(t.Context(), kind, nil, kind+":"+uuid.NewString(), "TZS")
		if err != nil {
			t.Fatalf("open %s: %v", kind, err)
		}
		return acc.ID
	}
	fees, interest, tax := open(wallet.BankIncome), open(wallet.BankExpense), open(wallet.BankLiability)

	b.post(t, uuid.NewString(), b.vault, b.customer, tzs(50_000)) // a deposit
	// The moment between the deposit and the interest, by Postgres's clock:
	// entries are stamped by it, and Docker's clock may differ from ours.
	var before time.Time
	if err := newPool(t).QueryRow(t.Context(), "SELECT clock_timestamp()").Scan(&before); err != nil {
		t.Fatal(err)
	}
	// Interest: the bank pays TSh 100, keeps TSh 10 of it as tax.
	_, _, err := s.PostKeyed(t.Context(), uuid.NewString(), wallet.NewTransaction{
		Description: "Interest for November",
		Postings: []wallet.Posting{
			{AccountID: interest, Direction: wallet.Debit, Amount: tzs(100), Currency: "TZS"},
			{AccountID: b.customer, Direction: wallet.Credit, Amount: tzs(90), Currency: "TZS"},
			{AccountID: tax, Direction: wallet.Credit, Amount: tzs(10), Currency: "TZS"},
		},
	}, nil)
	if err != nil {
		t.Fatalf("interest: %v", err)
	}
	b.post(t, uuid.NewString(), b.customer, fees, tzs(2_000), b.customer) // a fee
	for name, want := range map[uuid.UUID]int64{interest: tzs(100), tax: tzs(10), fees: tzs(2_000), b.customer: tzs(48_090)} {
		if got := balance(t, s, name); got != want {
			t.Errorf("balance of %s = %d, want %d", name, got, want)
		}
	}
	if got, err := s.BalanceAt(t.Context(), b.customer, before); err != nil || got != tzs(50_000) {
		t.Errorf("balance before interest: %d, %v; want %d", got, err, tzs(50_000))
	}
	// A name taken by a cash account can't be opened again as income: another side.
	name := "x:" + uuid.NewString()
	if _, err := s.BankAccount(t.Context(), wallet.BankCash, nil, name, "TZS"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BankAccount(t.Context(), wallet.BankIncome, nil, name, "TZS"); !errors.Is(err, wallet.ErrAccountExists) {
		t.Errorf("cash account's name as income: err = %v, want ErrAccountExists", err)
	}

	srv := wallet.NewLedgerServer(s)
	st, err := srv.GetStatement(t.Context(), &walletv1.GetStatementRequest{
		AccountId: b.customer.String(),
		From:      timestamppb.New(before),
		To:        timestamppb.New(time.Now().Add(time.Minute)),
	})
	if err != nil {
		t.Fatal(err)
	}
	sum := st.GetOpeningMinor()
	for _, e := range st.GetEntries() {
		sum += e.GetAmountMinor()
	}
	if st.GetOpeningMinor() != tzs(50_000) || len(st.GetEntries()) != 2 || sum != st.GetClosingMinor() ||
		st.GetClosingMinor() != tzs(48_090) || st.GetEntries()[0].GetDescription() != "Interest for November" {
		t.Errorf("statement: %v", st)
	}
	asOf, err := srv.GetBalances(t.Context(), &walletv1.GetBalancesRequest{
		AccountIds: []string{b.customer.String()}, AsOf: timestamppb.New(before),
	})
	if err != nil || asOf.GetBalances()[0].GetBalance().GetAmountMinor() != tzs(50_000) {
		t.Errorf("balances as of: %v, %v", asOf, err)
	}
}

// A loan is an asset: disbursing it debits the loan and credits the
// customer, and both balances go up; a repayment brings both down.
func TestLoanAsset(t *testing.T) {
	t.Parallel()
	b := newBank(t, 0)
	loan, err := b.s.BankAccount(t.Context(), wallet.BankAsset, nil, "loan:"+uuid.NewString(), "TZS")
	if err != nil {
		t.Fatal(err)
	}
	b.post(t, uuid.NewString(), loan.ID, b.customer, tzs(1_000_000))
	if balance(t, b.s, loan.ID) != tzs(1_000_000) || balance(t, b.s, b.customer) != tzs(1_000_000) {
		t.Fatalf("after disbursement: loan %d, customer %d", balance(t, b.s, loan.ID), balance(t, b.s, b.customer))
	}
	b.post(t, uuid.NewString(), b.customer, loan.ID, tzs(91_680), b.customer)
	if balance(t, b.s, loan.ID) != tzs(908_320) || balance(t, b.s, b.customer) != tzs(908_320) {
		t.Errorf("after a repayment: loan %d, customer %d", balance(t, b.s, loan.ID), balance(t, b.s, b.customer))
	}
}
