package service

import (
	"crypto/rand"
	"errors"
	"math/big"
	"regexp"
	"strings"
)

const (
	DefaultVoucherPrefix = "REXTRA"
	// No 0/O, 1/I/L: codes are typed by hand.
	voucherAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
	voucherGroups   = 3
	voucherGroupLen = 4
)

var voucherPrefixPattern = regexp.MustCompile(`^[A-Z0-9]{1,10}$`)

// NewVoucherCode returns PREFIX-XXXX-XXXX-XXXX with 12 random characters.
func NewVoucherCode(prefix string) (string, error) {
	if !voucherPrefixPattern.MatchString(prefix) {
		return "", errors.New("prefix kode akses harus 1-10 huruf besar atau angka")
	}
	max := big.NewInt(int64(len(voucherAlphabet)))
	var b strings.Builder
	b.WriteString(prefix)
	for g := 0; g < voucherGroups; g++ {
		b.WriteByte('-')
		for i := 0; i < voucherGroupLen; i++ {
			n, err := rand.Int(rand.Reader, max)
			if err != nil {
				return "", err
			}
			b.WriteByte(voucherAlphabet[n.Int64()])
		}
	}
	return b.String(), nil
}

// NormalizeVoucherCode trims, uppercases and drops whitespace from a typed code.
func NormalizeVoucherCode(s string) string {
	return strings.Join(strings.Fields(strings.ToUpper(s)), "")
}
