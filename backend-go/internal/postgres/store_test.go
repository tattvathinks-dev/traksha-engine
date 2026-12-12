package postgres

import (
	"context"
	"strings"
	"testing"
)

func TestNewStoreRequiresBothDatabaseURLs(t *testing.T) {
	_, err := NewStore(context.Background(), "postgres://localhost/vault_a", "")
	if err == nil || !strings.Contains(err.Error(), "both Vault A and Vault B") {
		t.Fatalf("expected a missing Vault B configuration error, got %v", err)
	}
}

func TestNewStoreRejectsSameDatabaseTarget(t *testing.T) {
	_, err := NewStore(
		context.Background(),
		"postgres://vault-a:secret@localhost:5432/traksha",
		"postgres://vault-b:secret@localhost:5432/traksha",
	)
	if err == nil || !strings.Contains(err.Error(), "different PostgreSQL database targets") {
		t.Fatalf("expected same database target rejection, got %v", err)
	}
}
