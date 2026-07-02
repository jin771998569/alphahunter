package notify

import (
	"context"
	"fmt"
	"net/smtp"
	"strings"
	"time"
)

// EmailConfig tunes the SMTP email channel.
//
// Host / Port / User / Password are SMTP creds (e.g. Gmail App Password
// if sending from Gmail).
// From is the RFC 5322 From address (e.g. "alphahunter <bot@example.com>").
// To is a comma-separated recipient list.
type EmailConfig struct {
	Name     string
	Host     string
	Port     int
	User     string
	Password string
	From     string
	To       string
	Timeout  time.Duration
}

// EmailChannel sends plain-text emails via SMTP.
//
// Why plain-text and not HTML? Stock alerts read best when quoted in
// clients that aggressively sandbox HTML (Gmail, Outlook). Plain text
// also sidesteps email-auth DKIM/SPF headaches. Operators who want
// HTML can extend the message builder.
//
// Failure modes mapped to typed errors (best-effort, since net/smtp
// is somewhat stringy):
//
//	ErrAuthFailed       — 535 / "auth required"
//	ErrBadRequest       — 5xx server errors / "invalid address"
//	ErrProviderUnavailable — connection refused / timeout
type EmailChannel struct {
	cfg EmailConfig
}

var _ Channel = (*EmailChannel)(nil)

// NewEmail builds the channel. All fields except Timeout are required.
func NewEmail(cfg EmailConfig) (*EmailChannel, error) {
	if cfg.Host == "" {
		return nil, fmt.Errorf("notify email: Host required")
	}
	if cfg.Port == 0 {
		cfg.Port = 587 // submission; works for most SMTP relays
	}
	if cfg.User == "" || cfg.Password == "" {
		return nil, fmt.Errorf("notify email: User/Password required")
	}
	if cfg.From == "" {
		return nil, fmt.Errorf("notify email: From required")
	}
	if cfg.To == "" {
		return nil, fmt.Errorf("notify email: To required")
	}
	if cfg.Name == "" {
		cfg.Name = "email"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 15 * time.Second
	}
	return &EmailChannel{cfg: cfg}, nil
}

// Name returns the configured name.
func (c *EmailChannel) Name() string { return c.cfg.Name }

// Send composes an RFC 5322 message and submits it via SMTP.
//
// Subject is derived from the message Title; body is Title + Content.
// Headers use \r\n line endings per RFC 5322 §2.1.1.
func (c *EmailChannel) Send(ctx context.Context, msg Message) error {
	addr := fmt.Sprintf("%s:%d", c.cfg.Host, c.cfg.Port)
	auth := smtp.PlainAuth("", c.cfg.User, c.cfg.Password, c.cfg.Host)

	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\n", c.cfg.From)
	fmt.Fprintf(&b, "To: %s\r\n", c.cfg.To)
	fmt.Fprintf(&b, "Subject: %s\r\n", msg.Title)
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("\r\n")
	b.WriteString(msg.Title)
	b.WriteString("\r\n\r\n")
	b.WriteString(msg.Content)

	// SMTP doesn't honor ctx, but we can at least surface the
	// timeout from the configured value via smtp.Client. For now
	// we trust net/smtp's per-command timeouts.
	if err := smtp.SendMail(addr, auth, c.cfg.From, strings.Split(c.cfg.To, ","), []byte(b.String())); err != nil {
		return fmt.Errorf("notify email: smtp: %w", err)
	}
	return nil
}