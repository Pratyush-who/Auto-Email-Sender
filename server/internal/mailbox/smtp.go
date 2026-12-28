package mailbox

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	"emailauto-server/internal/gmail"
)

const (
	defaultSMTPAddr = "smtp.gmail.com:587"
	defaultIMAPAddr = "imap.gmail.com:993"
)

// appMailbox sends over SMTP and reads over IMAP using a Google app password.
type appMailbox struct {
	email, password    string
	smtpAddr, imapAddr string
	insecure           bool // tests only: plain connections to local fake servers
	imap               *imapClient
	extras             gmail.Extras
}

func newAppMailbox(email, password string) *appMailbox {
	return &appMailbox{email: email, password: password, smtpAddr: defaultSMTPAddr, imapAddr: defaultIMAPAddr}
}

func (m *appMailbox) smtpConnect(ctx context.Context) (*smtp.Client, error) {
	conn, err := (&net.Dialer{Timeout: 8 * time.Second}).DialContext(ctx, "tcp", m.smtpAddr)
	if err != nil {
		return nil, fmt.Errorf("could not reach the mail server: %w", err)
	}
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))
	host, _, _ := net.SplitHostPort(m.smtpAddr)
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if !m.insecure {
		if err := client.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
			client.Close()
			return nil, fmt.Errorf("could not secure the mail connection: %w", err)
		}
	}
	if err := client.Auth(smtp.PlainAuth("", m.email, m.password, host)); err != nil {
		client.Close()
		return nil, fmt.Errorf("sign-in failed (401 unauthorized): check the address and app password: %w", err)
	}
	return client, nil
}

// buildMessage adds the headers SMTP needs to the shared MIME builder.
func buildMessage(from, to, subject, body string, attachments []gmail.Attachment, inReplyTo, references string, extras gmail.Extras) (raw []byte, recipient, messageID string, err error) {
	parsed, err := mail.ParseAddress(strings.TrimSpace(to))
	if err != nil {
		return nil, "", "", fmt.Errorf("invalid recipient address %q: %w", to, err)
	}
	if strings.ContainsAny(subject+inReplyTo+references, "\r\n") {
		return nil, "", "", errors.New("headers must not contain line breaks")
	}
	// Bcc stays out of the headers: those recipients are only given to the server as RCPT.
	encoded, err := gmail.BuildRawMIMEWith(parsed.Address, mime.QEncoding.Encode("utf-8", subject), body, attachments, inReplyTo, references, extras, false)
	if err != nil {
		return nil, "", "", err
	}
	content, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return nil, "", "", err
	}
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return nil, "", "", err
	}
	domain := from[strings.LastIndex(from, "@")+1:]
	messageID = fmt.Sprintf("<%s@%s>", hex.EncodeToString(random), domain)
	header := fmt.Sprintf("From: %s\r\nDate: %s\r\nMessage-ID: %s\r\n", from, time.Now().Format(time.RFC1123Z), messageID)
	return append([]byte(header), content...), parsed.Address, messageID, nil
}

// SendMail sends one email. The returned message ID is the RFC Message-ID; Gmail's own thread
// ID is looked up during the next sync.
func (m *appMailbox) SendMail(ctx context.Context, to, subject, body string, attachments []gmail.Attachment, inReplyTo, references, _ string) (string, string, error) {
	raw, recipient, messageID, err := buildMessage(m.email, to, subject, body, attachments, inReplyTo, references, m.extras)
	if err != nil {
		return "", "", err
	}
	client, err := m.smtpConnect(ctx)
	if err != nil {
		return "", "", err
	}
	defer client.Close()
	if err := client.Mail(m.email); err != nil {
		return "", "", fmt.Errorf("smtp sender rejected: %w", err)
	}
	if err := client.Rcpt(recipient); err != nil {
		return "", "", fmt.Errorf("smtp recipient rejected: %w", err)
	}
	for _, copyTo := range append(append([]string{}, m.extras.Cc...), m.extras.Bcc...) {
		if strings.EqualFold(copyTo, recipient) {
			continue
		}
		if err := client.Rcpt(copyTo); err != nil {
			return "", "", fmt.Errorf("smtp copy recipient %s rejected: %w", copyTo, err)
		}
	}
	w, err := client.Data()
	if err != nil {
		return "", "", fmt.Errorf("smtp data rejected: %w", err)
	}
	if _, err := w.Write(raw); err != nil {
		return "", "", fmt.Errorf("smtp write failed: %w", err)
	}
	if err := w.Close(); err != nil {
		return "", "", fmt.Errorf("smtp send failed: %w", err)
	}
	_ = client.Quit() // the message is already accepted
	return messageID, "", nil
}

func (m *appMailbox) reader(ctx context.Context) (*imapClient, error) {
	if m.imap == nil {
		c, err := dialIMAP(ctx, m.imapAddr, m.email, m.password, m.insecure)
		if err != nil {
			return nil, err
		}
		m.imap = c
	}
	return m.imap, nil
}

// Search runs a Gmail query over IMAP.
func (m *appMailbox) Search(ctx context.Context, query string) ([]gmail.MessageRef, error) {
	c, err := m.reader(ctx)
	if err != nil {
		return nil, err
	}
	return c.search(ctx, query)
}

// Get downloads a message found by Search.
func (m *appMailbox) Get(ctx context.Context, id string) (*gmail.RawMessage, error) {
	c, err := m.reader(ctx)
	if err != nil {
		return nil, err
	}
	return c.get(ctx, id)
}

// Verify checks that both sending and reading work.
func (m *appMailbox) Verify(ctx context.Context) error {
	client, err := m.smtpConnect(ctx)
	if err != nil {
		return err
	}
	_ = client.Quit()
	client.Close()
	if _, err := m.reader(ctx); err != nil {
		return err
	}
	return nil
}

// Label puts a Gmail label on messages found by Search or Get in this session.
func (m *appMailbox) Label(ctx context.Context, ids []string, label string) error {
	c, err := m.reader(ctx)
	if err != nil {
		return err
	}
	return c.label(ctx, ids, label)
}

// Close ends the IMAP session.
func (m *appMailbox) Close() error {
	if m.imap != nil {
		err := m.imap.close()
		m.imap = nil
		return err
	}
	return nil
}
