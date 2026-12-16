package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// CoreIdentifier asks the core service, which knows customers, over mTLS.
type CoreIdentifier struct {
	BaseURL string // like https://core:9096
	Client  *http.Client
}

func (c CoreIdentifier) Identify(ctx context.Context, name, accountNumber, phone string) (Identity, error) {
	body, _ := json.Marshal(map[string]string{"name": name, "account_number": accountNumber, "phone": phone})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/internal/customers/identify", bytes.NewReader(body))
	if err != nil {
		return Identity{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Client.Do(req)
	if err != nil {
		return Identity{}, fmt.Errorf("core: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return Identity{}, ErrNoMatch
	default:
		return Identity{}, fmt.Errorf("core: %s", resp.Status)
	}
	var id struct {
		UserID    uuid.UUID `json:"user_id"`
		FirstName string    `json:"first_name"`
		Phone     string    `json:"phone"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&id); err != nil {
		return Identity{}, fmt.Errorf("core: decode: %w", err)
	}
	return Identity{UserID: id.UserID, FirstName: id.FirstName, Phone: id.Phone}, nil
}

// MailpitMessenger is this bank's simulated SMS gateway and its mail: both go
// out by SMTP, to Mailpit in development. A text to +255754123456 arrives as
// mail to 255754123456@sms.kilele.test, so you can read the code there.
type MailpitMessenger struct {
	Addr string // host:port, like mailpit:1025
	From string // like BOT <no-reply@kilele.test>
}

func (m MailpitMessenger) SMS(ctx context.Context, phone, text string) error {
	to := strings.TrimPrefix(phone, "+") + "@sms.kilele.test"
	return m.send(ctx, to, "SMS to "+phone, text)
}

func (m MailpitMessenger) Email(ctx context.Context, to, subject, text string) error {
	return m.send(ctx, to, subject, text)
}

func (m MailpitMessenger) send(ctx context.Context, to, subject, text string) error {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", m.Addr)
	if err != nil {
		return fmt.Errorf("smtp: %w", err)
	}
	defer conn.Close()
	deadline := time.Now().Add(10 * time.Second)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	conn.SetDeadline(deadline)
	host, _, _ := net.SplitHostPort(m.Addr)
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return fmt.Errorf("smtp: %w", err)
	}
	defer c.Close()
	from, err := mail.ParseAddress(m.From) // the envelope wants the bare address
	if err != nil {
		return fmt.Errorf("smtp: from: %w", err)
	}
	if err := c.Mail(from.Address); err != nil {
		return fmt.Errorf("smtp: %w", err)
	}
	if err := c.Rcpt(to); err != nil {
		return fmt.Errorf("smtp: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp: %w", err)
	}
	fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: %s\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s\r\n",
		m.From, to, subject, text)
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp: %w", err)
	}
	return c.Quit()
}
