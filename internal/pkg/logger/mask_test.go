package mylog

import (
	"bytes"
	"log"
	"testing"
)

func TestMaskedHidesAddressesAndTokens(t *testing.T) {
	var out bytes.Buffer
	l := log.New(Masked(&out), "", 0)
	l.Printf("550 rara.uji+1@example.co.id: no such user, token eyJhbGci.eyJ1c2Vy.x-_y, order TRX-20261231-QXAS")
	if want := "550 [disamarkan]: no such user, token [disamarkan], order TRX-20261231-QXAS\n"; out.String() != want {
		t.Errorf("got %q", out.String())
	}
}
