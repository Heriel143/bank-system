package core_test

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/url"
	"sync/atomic"
	"testing"

	walletv1 "github.com/Heriel143/bank-system/backend/gen/wallet/v1"
	"github.com/Heriel143/bank-system/backend/internal/core"
	"github.com/Heriel143/bank-system/backend/internal/platform/grpcx"
	"github.com/Heriel143/bank-system/backend/internal/platform/postgres"
	"github.com/Heriel143/bank-system/backend/internal/wallet"
	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
)

// flakyLedger is the real ledger, the wallet's, served over gRPC in memory,
// which can be told to lose its next answers: it posts, then says nothing,
// like a network that drops the reply.
type flakyLedger struct {
	core.Ledger
	dropAnswers atomic.Int32
	wallet      *wallet.Store
}

func (f *flakyLedger) Post(ctx context.Context, p core.Posting) (uuid.UUID, error) {
	id, err := f.Ledger.Post(ctx, p)
	if err == nil && f.dropAnswers.Load() > 0 {
		f.dropAnswers.Add(-1)
		return uuid.Nil, errors.New("connection reset: the answer was lost")
	}
	return id, err
}

// newLedger serves the wallet's ledger, on the test's wallet database, as
// wallet_app, the role the wallet runs as.
func newLedger(t *testing.T) *flakyLedger {
	t.Helper()
	u, err := url.Parse(walletURL)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword("wallet_app", "wallet_app")
	pool, err := postgres.NewPool(t.Context(), u.String(), 4)
	if err != nil {
		t.Fatalf("connect to the wallet: %v", err)
	}
	t.Cleanup(pool.Close)
	store := wallet.NewStore(pool)
	srv := grpcx.NewServer(slog.New(slog.DiscardHandler), insecure.NewCredentials())
	walletv1.RegisterLedgerServiceServer(srv, wallet.NewLedgerServer(store))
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
	return &flakyLedger{Ledger: core.NewGRPCLedger(walletv1.NewLedgerServiceClient(conn)), wallet: store}
}
