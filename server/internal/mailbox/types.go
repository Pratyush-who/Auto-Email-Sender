// Package mailbox manages multiple Gmail accounts (OAuth or app password), sends from a chosen
// account and keeps track of replies.
package mailbox

import (
	"context"
	"errors"
	"time"

	"emailauto-server/internal/gmail"
)

// Authentication types.
const (
	AuthOAuth       = "oauth"
	AuthAppPassword = "app_password"
)

// Account statuses.
const (
	AccountActive       = "active"
	AccountError        = "error"
	AccountDisconnected = "disconnected"
)

// Message kinds.
const (
	KindReply  = "reply"  // written by a person
	KindAuto   = "auto"   // automatic response or delivery delay
	KindBounce = "bounce" // delivery failure
	KindSent   = "sent"   // sent by the account owner
)

// ErrNotFound is returned for unknown records.
var ErrNotFound = errors.New("not found")

// Account is a connected Gmail account. Secrets are never serialized.
type Account struct {
	ID              string     `json:"id"`
	Email           string     `json:"email"`
	AuthType        string     `json:"auth_type"`
	Status          string     `json:"status"`
	LastError       string     `json:"last_error"`
	LastSyncedAt    *time.Time `json:"last_synced_at"`
	CustomClient    bool       `json:"custom_client"`
	SentToday       int        `json:"sent_today"`
	SecretEnc       string     `json:"-"`
	AccessTokenEnc  string     `json:"-"`
	TokenExpiry     *time.Time `json:"-"`
	ClientID        string     `json:"-"`
	ClientSecretEnc string     `json:"-"`
}

// Mailbox is the access to one account's mail.
type Mailbox interface {
	// Search takes Gmail search syntax.
	Search(ctx context.Context, query string) ([]gmail.MessageRef, error)
	Get(ctx context.Context, id string) (*gmail.RawMessage, error)
	SendMail(ctx context.Context, to, subject, body string, attachments []gmail.Attachment, inReplyTo, references, threadID string) (messageID, threadIDOut string, err error)
	Close() error
}

// Prefs are the user's mail options, read from settings before each send or sync.
type Prefs struct {
	Cc         []string
	Bcc        []string
	ReplyToTag string // "jobs" -> Reply-To: local+jobs@domain
	Label      string // Gmail label for tracked mail; empty = off
}

// labeler is implemented by mailboxes that can put Gmail labels on messages.
type labeler interface {
	Label(ctx context.Context, ids []string, label string) error
}

// SentRef is an email this system sent, used to recognise related mail.
type SentRef struct {
	OutreachID   string
	ContactID    string
	ContactEmail string
	MessageID    string
	ThreadID     string
	RFCMessageID string
	SentAt       time.Time
}

// StoredMessage is a message kept in the database.
type StoredMessage struct {
	ID           string    `json:"id"`
	AccountID    string    `json:"account_id"`
	OutreachID   string    `json:"outreach_id"`
	MessageID    string    `json:"gmail_message_id"`
	ThreadID     string    `json:"gmail_thread_id"`
	RFCMessageID string    `json:"rfc_message_id"`
	Kind         string    `json:"kind"`
	From         string    `json:"from"`
	ReplyTo      string    `json:"reply_to"`
	To           string    `json:"to"`
	Subject      string    `json:"subject"`
	Body         string    `json:"body"`
	ReceivedAt   time.Time `json:"received_at"`
	// Warning is set when a reply asks for money or ID documents. It is written to the
	// outreach and the contact, not stored on the message.
	Warning string `json:"warning,omitempty"`
}
