package entity

import "testing"

// With the simple protocol (db/database.go) Postgres returns jsonb as text,
// so reading a ledger row back after INSERT ... RETURNING gives a string.
func TestTokenLedgerMetadataScansTextAndBytes(t *testing.T) {
	for _, v := range []any{`{"source":"membership"}`, []byte(`{"source":"membership"}`)} {
		var m TokenLedgerMetadata
		if err := m.Scan(v); err != nil {
			t.Fatalf("Scan(%T): %v", v, err)
		}
		if m["source"] != "membership" {
			t.Fatalf("Scan(%T) = %v", v, m)
		}
	}
	var empty TokenLedgerMetadata
	if err := empty.Scan(nil); err != nil {
		t.Fatalf("Scan(nil): %v", err)
	}
}
