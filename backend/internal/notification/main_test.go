package notification_test

import (
	"testing"

	"github.com/Heriel143/bank-system/backend/internal/platform/testkit"
)

var postgresURL, natsURL string

func TestMain(m *testing.M) {
	testkit.Main(m, func(k *testkit.Kit) {
		postgresURL = k.Postgres("notification")
		natsURL = k.NATS()
	})
}
