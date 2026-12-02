package idempotency_test

import (
	"testing"

	"github.com/Heriel143/bank-system/backend/internal/platform/testkit"
)

var postgresURL string

func TestMain(m *testing.M) {
	testkit.Main(m, func(k *testkit.Kit) {
		postgresURL = k.Postgres("wallet")
	})
}
