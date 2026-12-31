package mailer

import (
	"io"
	"os"
	"strconv"
	"strings"

	"gopkg.in/gomail.v2"
)

type (
	EmailConfig struct {
		Host         string
		Port         int
		SenderName   string
		AuthEmail    string
		AuthPassword string
	}

	Mailer struct {
		emailConfig *EmailConfig
		Body        string
		Error       error
		attachments []attachment
	}

	attachment struct {
		name string
		data []byte
	}
)

func New() Mailer {
	portStr := os.Getenv("SMTP_PORT")
	if portStr == "" {
		// Default SMTP port if not set
		portStr = "587"
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		panic("invalid smtp port")
	}

	emailConfig := &EmailConfig{
		Host:         os.Getenv("SMTP_HOST"),
		Port:         port,
		SenderName:   os.Getenv("SMTP_SENDER_NAME"),
		AuthEmail:    os.Getenv("SMTP_AUTH_EMAIL"),
		AuthPassword: os.Getenv("SMTP_AUTH_PASSWORD"),
	}

	return Mailer{emailConfig: emailConfig}
}

// Attach adds a file to the email.
func (m Mailer) Attach(name string, data []byte) Mailer {
	m.attachments = append(m.attachments, attachment{name, data})
	return m
}

// SetBodyRaw sets an HTML body built by the caller.
func (m Mailer) SetBodyRaw(html string) Mailer {
	m.Body = html
	return m
}

func (m Mailer) message(toEmail, subject string) *gomail.Message {
	msg := gomail.NewMessage()
	msg.SetHeader("From", msg.FormatAddress(m.emailConfig.AuthEmail, m.emailConfig.SenderName))
	msg.SetHeader("To", toEmail)
	msg.SetHeader("Subject", subject)
	msg.SetBody("text/html", m.Body)
	copyOf := func(data []byte) gomail.FileSetting {
		return gomail.SetCopyFunc(func(w io.Writer) error {
			_, err := w.Write(data)
			return err
		})
	}
	// Only the pictures the page shows travel with it.
	files, _ := pictures.ReadDir("img")
	for _, f := range files {
		if !strings.Contains(m.Body, "cid:"+f.Name()) {
			continue
		}
		if data, err := pictures.ReadFile("img/" + f.Name()); err == nil {
			msg.Embed(f.Name(), copyOf(data))
		}
	}
	for _, a := range m.attachments {
		msg.Attach(a.name, copyOf(a.data))
	}
	return msg
}

func (m Mailer) Send(toEmail, subject string) Mailer {
	if m.Error != nil {
		return m
	}
	dialer := gomail.NewDialer(
		m.emailConfig.Host,
		m.emailConfig.Port,
		m.emailConfig.AuthEmail,
		m.emailConfig.AuthPassword,
	)
	m.Error = dialer.DialAndSend(m.message(toEmail, subject))
	return m
}
