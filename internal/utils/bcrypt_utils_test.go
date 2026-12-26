package utils

import (
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestHashPasswordCost(t *testing.T) {
	hash, err := HashPassword("Rahasia123")
	if err != nil {
		t.Fatal(err)
	}
	if cost, _ := bcrypt.Cost([]byte(hash)); cost < 10 {
		t.Errorf("bcrypt cost = %d, want at least 10", cost)
	}
	if ok, _ := CheckPassword(hash, []byte("Rahasia123")); !ok {
		t.Error("CheckPassword rejected the correct password")
	}
}

func TestCheckPasswordAcceptsOldCost4Hash(t *testing.T) {
	old, _ := bcrypt.GenerateFromPassword([]byte("Rahasia123"), 4)
	if ok, _ := CheckPassword(string(old), []byte("Rahasia123")); !ok {
		t.Error("existing cost-4 hash no longer verifies")
	}
}
