package promotion

import (
	"context"
	"os"
	"testing"
	"time"
)

// Opt in to a read-only cold-start test. No API credential is required for
// the ordinary unit suite; this test uses the installed GitHub CLI.
func TestProtectedRemote(t *testing.T) {
	if os.Getenv("DZ_TEST_PUBLIC_LEDGER") != "1" {
		t.Skip("live GitHub check")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	tx, err := Open(ctx, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("protected ledger %s, sequence %d, %d products", tx.Head(), tx.before.Sequence, len(tx.before.Products))
	if tx.changed {
		t.Fatal("reader changed the ledger")
	}
}
