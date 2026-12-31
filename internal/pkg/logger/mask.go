package mylog

import (
	"io"
	"log"
	"os"
	"regexp"

	"github.com/sirupsen/logrus"
)

// Error texts from the mail server or Firebase can name the address they are about.
var personal = regexp.MustCompile(`[\w.+-]+@[\w-]+\.[\w.-]*\w|eyJ[\w-]+\.[\w-]+\.[\w-]*`)

type masked struct{ w io.Writer }

// Masked hides email addresses and tokens in everything written to w.
func Masked(w io.Writer) io.Writer { return masked{w} }

func (m masked) Write(p []byte) (int, error) {
	if _, err := m.w.Write(personal.ReplaceAll(p, []byte("[disamarkan]"))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// MaskOutput applies Masked to both loggers of this program.
func MaskOutput() {
	log.SetOutput(Masked(os.Stderr))
	logrus.SetOutput(Masked(os.Stderr))
}
