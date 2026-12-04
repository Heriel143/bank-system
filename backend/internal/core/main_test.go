package core_test

import (
	"testing"

	"github.com/Heriel143/bank-system/backend/internal/platform/testkit"
)

// The core's database, the wallet's for the ledger behind it, and Redis for
// the transfer rules' velocity.
var postgresURL, walletURL, redisURL string

func TestMain(m *testing.M) {
	testkit.Main(m, func(k *testkit.Kit) {
		postgresURL = k.Postgres("core")
		walletURL = k.Postgres("wallet")
		redisURL = k.Redis()
	})
}
