// Package email provides a lightweight SMTP sender used by the notification
// service. If SMTP credentials are not configured the sender degrades
// gracefully: it logs a warning and returns nil so that the RabbitMQ consumer
// acknowledges the message without retrying.
package email

import (
	"fmt"
	"net/smtp"

	"go.uber.org/zap"
)

// Sender sends plain-text emails via SMTP.
type Sender struct {
	host      string
	port      int
	user      string
	pass      string
	fromEmail string
	logger    *zap.Logger
}

// Config groups the SMTP parameters required to construct a Sender.
type Config struct {
	Host      string
	Port      int
	User      string
	Pass      string
	FromEmail string
}

// NewSender returns a Sender. It does not open a connection at construction
// time; each Send call dials the server fresh, which avoids idle-timeout
// issues typical with long-running notification services.
func NewSender(cfg Config, logger *zap.Logger) *Sender {
	return &Sender{
		host:      cfg.Host,
		port:      cfg.Port,
		user:      cfg.User,
		pass:      cfg.Pass,
		fromEmail: cfg.FromEmail,
		logger:    logger,
	}
}

// configured returns false when SMTP credentials are absent, enabling the
// graceful-degradation path.
func (s *Sender) configured() bool {
	return s.host != "" && s.user != "" && s.pass != ""
}

// Send transmits a plain-text email.
//
//   - to is the recipient address.
//   - subject is the email Subject header.
//   - body is the plain-text message body.
//
// If SMTP is not configured the call is a no-op (returns nil) and a warning
// is logged so operators can notice the missing configuration.
func (s *Sender) Send(to, subject, body string) error {
	if !s.configured() {
		s.logger.Warn("SMTP not configured — skipping email send",
			zap.String("to", to),
			zap.String("subject", subject),
		)
		return nil
	}

	addr := fmt.Sprintf("%s:%d", s.host, s.port)
	auth := smtp.PlainAuth("", s.user, s.pass, s.host)

	msg := buildMessage(s.fromEmail, to, subject, body)

	if err := smtp.SendMail(addr, auth, s.fromEmail, []string{to}, []byte(msg)); err != nil {
		return fmt.Errorf("email.Send: smtp: %w", err)
	}

	s.logger.Info("email sent",
		zap.String("to", to),
		zap.String("subject", subject),
	)
	return nil
}

// buildMessage formats a minimal RFC 2822 message. Content-Type is text/plain
// which is sufficient for transactional notification emails.
func buildMessage(from, to, subject, body string) string {
	return fmt.Sprintf(
		"From: %s\r\nTo: %s\r\nSubject: %s\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s",
		from, to, subject, body,
	)
}
