package mailbox

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository is the PostgreSQL storage for accounts, messages and reply statistics.
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository creates a Repository.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

const accountColumns = `a.id, a.email, a.auth_type, a.status, a.last_error, a.last_synced_at, a.secret_enc,
	a.access_token_enc, a.token_expiry, a.client_id, a.client_secret_enc,
	(SELECT COUNT(*) FROM outreach o WHERE o.account_id = a.id AND o.sent_at >= CURRENT_DATE)`

func scanAccount(row pgx.Row) (*Account, error) {
	var a Account
	err := row.Scan(&a.ID, &a.Email, &a.AuthType, &a.Status, &a.LastError, &a.LastSyncedAt, &a.SecretEnc,
		&a.AccessTokenEnc, &a.TokenExpiry, &a.ClientID, &a.ClientSecretEnc, &a.SentToday)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read mail account: %w", err)
	}
	a.CustomClient = a.ClientID != ""
	return &a, nil
}

// ListAccounts returns every account, oldest first.
func (r *Repository) ListAccounts(ctx context.Context) ([]Account, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+accountColumns+` FROM mail_accounts a ORDER BY a.created_at, a.email`)
	if err != nil {
		return nil, fmt.Errorf("failed to list mail accounts: %w", err)
	}
	defer rows.Close()
	out := []Account{}
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// GetAccount loads one account.
func (r *Repository) GetAccount(ctx context.Context, id string) (*Account, error) {
	return scanAccount(r.pool.QueryRow(ctx, `SELECT `+accountColumns+` FROM mail_accounts a WHERE a.id::text = $1`, id))
}

// UpsertAccount connects an account, or reconnects it with new credentials.
func (r *Repository) UpsertAccount(ctx context.Context, a Account) (string, error) {
	var id string
	err := r.pool.QueryRow(ctx, `
		INSERT INTO mail_accounts (email, auth_type, secret_enc, access_token_enc, token_expiry, client_id, client_secret_enc)
		VALUES (LOWER($1),$2,$3,$4,$5,$6,$7)
		ON CONFLICT (email) DO UPDATE SET auth_type=EXCLUDED.auth_type, secret_enc=EXCLUDED.secret_enc,
			access_token_enc=EXCLUDED.access_token_enc, token_expiry=EXCLUDED.token_expiry,
			client_id=EXCLUDED.client_id, client_secret_enc=EXCLUDED.client_secret_enc,
			status='active', last_error=''
		RETURNING id`,
		a.Email, a.AuthType, a.SecretEnc, a.AccessTokenEnc, a.TokenExpiry, a.ClientID, a.ClientSecretEnc).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("failed to save mail account: %w", err)
	}
	return id, nil
}

// SaveAccessToken caches a refreshed access token.
func (r *Repository) SaveAccessToken(ctx context.Context, id, tokenEnc string, expiry time.Time) error {
	_, err := r.pool.Exec(ctx, `UPDATE mail_accounts SET access_token_enc=$2, token_expiry=$3 WHERE id::text=$1`, id, tokenEnc, expiry)
	return err
}

// DisconnectAccount removes credentials. History is kept.
func (r *Repository) DisconnectAccount(ctx context.Context, id string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE mail_accounts SET status='disconnected', secret_enc='', access_token_enc='', client_secret_enc='',
			client_id='', last_error='' WHERE id::text=$1`, id)
	if err != nil {
		return err
	}
	// Emails waiting on this account must be assigned again before they can be sent.
	_, err = r.pool.Exec(ctx, `
		UPDATE outreach SET account_id=NULL, status='draft', updated_at=NOW()
		WHERE account_id::text=$1 AND status IN ('queued','approved') AND kind='initial'`, id)
	return err
}

// SetAccountState records the health of an account.
func (r *Repository) SetAccountState(ctx context.Context, id, status, lastError string, synced bool) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE mail_accounts SET status=$2, last_error=$3,
			last_synced_at = CASE WHEN $4 THEN NOW() ELSE last_synced_at END
		WHERE id::text=$1 AND status <> 'disconnected'`, id, status, lastError, synced)
	return err
}

// OutreachAccount returns the account an email is assigned to, and for follow-ups the earlier
// email it continues.
func (r *Repository) OutreachAccount(ctx context.Context, outreachID string) (accountID string, parent *SentRef, err error) {
	var contactID, kind string
	err = r.pool.QueryRow(ctx, `SELECT COALESCE(account_id::text,''), contact_id::text, kind FROM outreach WHERE id::text=$1`,
		outreachID).Scan(&accountID, &contactID, &kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	if err != nil || kind == "initial" {
		return accountID, nil, err
	}
	var p SentRef
	var parentAccount string
	err = r.pool.QueryRow(ctx, `
		SELECT id::text, COALESCE(gmail_message_id,''), COALESCE(gmail_thread_id,''), rfc_message_id,
			COALESCE(account_id::text,'')
		FROM outreach WHERE contact_id::text=$1 AND sent_at IS NOT NULL AND id::text <> $2
		ORDER BY sent_at DESC LIMIT 1`, contactID, outreachID).Scan(&p.OutreachID, &p.MessageID, &p.ThreadID, &p.RFCMessageID, &parentAccount)
	if errors.Is(err, pgx.ErrNoRows) {
		return accountID, nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	// A follow-up must come from the account that sent the earlier email.
	if parentAccount != "" {
		accountID = parentAccount
	}
	return accountID, &p, nil
}

// SetSendInfo records which account sent an email.
func (r *Repository) SetSendInfo(ctx context.Context, outreachID, accountID, rfcMessageID string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE outreach SET account_id=$2::uuid, rfc_message_id=COALESCE(NULLIF($3,''), rfc_message_id), updated_at=NOW()
		WHERE id::text=$1`, outreachID, accountID, rfcMessageID)
	return err
}

// AssignAccount queues unsent emails on an account. Follow-ups keep the account of their thread.
func (r *Repository) AssignAccount(ctx context.Context, ids []string, accountID string) (int64, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE outreach o SET
			account_id = COALESCE(
				(SELECT p.account_id FROM outreach p
				 WHERE o.kind <> 'initial' AND p.contact_id = o.contact_id AND p.sent_at IS NOT NULL AND p.account_id IS NOT NULL
				 ORDER BY p.sent_at DESC LIMIT 1),
				$2::uuid),
			status='queued', error=NULL, updated_at=NOW()
		WHERE o.id::text = ANY($1) AND o.sent_at IS NULL AND o.status IN ('draft','approved','queued','failed','skipped')`,
		ids, accountID)
	if err != nil {
		return 0, fmt.Errorf("failed to assign account: %w", err)
	}
	return tag.RowsAffected(), nil
}

// SentRefs lists the emails an account sent within the window, oldest first.
func (r *Repository) SentRefs(ctx context.Context, accountID string, days int) ([]SentRef, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT o.id::text, o.contact_id::text, LOWER(c.email), COALESCE(o.gmail_message_id,''),
			COALESCE(o.gmail_thread_id,''), o.rfc_message_id, o.sent_at
		FROM outreach o JOIN contacts c ON c.id = o.contact_id
		WHERE o.account_id::text=$1 AND o.sent_at >= NOW() - make_interval(days => $2)
		ORDER BY o.sent_at`, accountID, days)
	if err != nil {
		return nil, fmt.Errorf("failed to list sent mail: %w", err)
	}
	defer rows.Close()
	var out []SentRef
	for rows.Next() {
		var s SentRef
		if err := rows.Scan(&s.OutreachID, &s.ContactID, &s.ContactEmail, &s.MessageID, &s.ThreadID, &s.RFCMessageID, &s.SentAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// SetThread stores Gmail IDs found after an SMTP send.
func (r *Repository) SetThread(ctx context.Context, outreachID, messageID, threadID string) error {
	_, err := r.pool.Exec(ctx, `UPDATE outreach SET gmail_message_id=$2, gmail_thread_id=$3 WHERE id::text=$1`,
		outreachID, messageID, threadID)
	return err
}

// KnownMessages returns the Gmail IDs and Message-IDs already stored for an account.
func (r *Repository) KnownMessages(ctx context.Context, accountID string) (map[string]bool, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT gmail_message_id, rfc_message_id FROM mail_messages WHERE account_id::text=$1
		UNION ALL
		SELECT COALESCE(gmail_message_id,''), rfc_message_id FROM outreach WHERE account_id::text=$1 AND sent_at IS NOT NULL`,
		accountID)
	if err != nil {
		return nil, fmt.Errorf("failed to list known messages: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			return nil, err
		}
		if a != "" {
			out[a] = true
		}
		if b != "" {
			out[b] = true
		}
	}
	return out, rows.Err()
}

// SuspiciousReplyPrefix starts the outreach error of a reply that asks for money or ID documents.
const SuspiciousReplyPrefix = "Suspicious reply: "

// RecordMessage stores a message and applies its effect on the outreach, in one transaction.
// It returns false when the message was already stored.
func (r *Repository) RecordMessage(ctx context.Context, m StoredMessage) (bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		INSERT INTO mail_messages (account_id, outreach_id, gmail_message_id, gmail_thread_id, rfc_message_id,
			kind, from_addr, reply_to, to_addr, subject, body, received_at, is_read)
		VALUES ($1::uuid,$2::uuid,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		ON CONFLICT (account_id, gmail_message_id) DO NOTHING`,
		m.AccountID, m.OutreachID, m.MessageID, m.ThreadID, m.RFCMessageID, m.Kind, m.From, m.ReplyTo, m.To,
		m.Subject, m.Body, m.ReceivedAt, m.Kind == KindSent)
	if err != nil {
		return false, fmt.Errorf("failed to store message: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}

	var statements []string
	switch m.Kind {
	case KindReply:
		statements = []string{
			`INSERT INTO replies (outreach_id, gmail_message_id, snippet, received_at)
			 SELECT $1::uuid, $2, LEFT($3, 300), $4
			 WHERE NOT EXISTS (SELECT 1 FROM replies WHERE outreach_id = $1::uuid)`,
		}
		if _, err := tx.Exec(ctx, statements[0], m.OutreachID, m.MessageID, m.Body, m.ReceivedAt); err != nil {
			return false, fmt.Errorf("failed to store reply: %w", err)
		}
		var warning any
		if m.Warning != "" {
			warning = SuspiciousReplyPrefix + m.Warning
		}
		if _, err := tx.Exec(ctx, `UPDATE outreach SET status='replied', error=$2, updated_at=NOW() WHERE id=$1::uuid`, m.OutreachID, warning); err != nil {
			return false, err
		}
		if m.Warning != "" {
			if _, err := tx.Exec(ctx, `UPDATE contacts SET trust_score=0, trust_reasons = trust_reasons || jsonb_build_array($2::text)
				WHERE id = (SELECT contact_id FROM outreach WHERE id=$1::uuid)`, m.OutreachID, "scam reply: "+m.Warning); err != nil {
				return false, err
			}
		}
	case KindBounce:
		reason := "Bounce: " + m.Subject
		if _, err := tx.Exec(ctx, `UPDATE outreach SET status='failed', error=$2, updated_at=NOW()
			WHERE id=$1::uuid AND status <> 'replied'`, m.OutreachID, reason); err != nil {
			return false, err
		}
		if _, err := tx.Exec(ctx, `UPDATE contacts SET trust_score=0, trust_reasons = trust_reasons || jsonb_build_array($2::text)
			WHERE id = (SELECT contact_id FROM outreach WHERE id=$1::uuid)`, m.OutreachID, "invalid/bounced: "+m.Subject); err != nil {
			return false, err
		}
	}
	if m.Kind == KindReply || m.Kind == KindBounce {
		if _, err := tx.Exec(ctx, `
			UPDATE outreach SET status='skipped', error='pending follow-up cancelled after reply or bounce', updated_at=NOW()
			WHERE contact_id = (SELECT contact_id FROM outreach WHERE id=$1::uuid)
			  AND kind IN ('followup1','followup2') AND status IN ('draft','queued','approved')`, m.OutreachID); err != nil {
			return false, err
		}
	}
	return true, tx.Commit(ctx)
}

// Stats summarizes delivery and replies. Rates count people, not messages.
type Stats struct {
	AccountID     string  `json:"account_id"`
	Email         string  `json:"email"`
	EmailsSent    int     `json:"emails_sent"`
	Contacted     int     `json:"contacted"`
	Bounced       int     `json:"bounced"`
	Replied       int     `json:"replied"`
	AutoOnly      int     `json:"auto_only"`
	Awaiting      int     `json:"awaiting"`
	ReplyRate     float64 `json:"reply_rate"`      // replied / delivered contacts, percent
	ReplyPerEmail float64 `json:"reply_per_email"` // replied / emails sent, percent
}

func percent(part, whole int) float64 {
	if whole <= 0 {
		return 0
	}
	return float64(int(float64(part)/float64(whole)*1000+0.5)) / 10
}

// finish derives the computed fields.
func (s *Stats) finish() {
	delivered := s.Contacted - s.Bounced
	s.Awaiting = max(0, delivered-s.Replied-s.AutoOnly)
	s.ReplyRate = percent(s.Replied, delivered)
	s.ReplyPerEmail = percent(s.Replied, s.EmailsSent)
}

// conversationCTE has one row per contact and sending account.
const conversationCTE = `
WITH msg AS (
	SELECT o.contact_id, m.account_id,
		BOOL_OR(m.kind='reply') AS replied, BOOL_OR(m.kind='bounce') AS bounced, BOOL_OR(m.kind='auto') AS auto,
		COUNT(*) FILTER (WHERE m.kind <> 'sent' AND NOT m.is_read) AS unread,
		MAX(m.received_at) AS last_at,
		(ARRAY_AGG(LEFT(m.body, 200) ORDER BY m.received_at DESC))[1] AS snippet
	FROM mail_messages m JOIN outreach o ON o.id = m.outreach_id
	GROUP BY o.contact_id, m.account_id
), sent AS (
	SELECT contact_id, account_id, COUNT(*) AS emails, MIN(sent_at) AS first_sent, MAX(sent_at) AS last_sent,
		(ARRAY_AGG(subject ORDER BY sent_at))[1] AS subject,
		BOOL_OR(status='failed') AS failed, BOOL_OR(status='replied') AS replied
	FROM outreach WHERE sent_at IS NOT NULL AND account_id IS NOT NULL
	GROUP BY contact_id, account_id
), conv AS (
	SELECT s.contact_id, s.account_id, s.emails, s.first_sent, s.subject,
		GREATEST(s.last_sent, COALESCE(msg.last_at, s.last_sent)) AS last_at,
		COALESCE(msg.unread, 0) AS unread, COALESCE(msg.snippet, '') AS snippet,
		CASE
			WHEN s.replied OR COALESCE(msg.replied, FALSE) THEN 'replied'
			WHEN s.failed OR COALESCE(msg.bounced, FALSE) THEN 'bounced'
			WHEN COALESCE(msg.auto, FALSE) THEN 'auto'
			ELSE 'awaiting'
		END AS state
	FROM sent s LEFT JOIN msg ON msg.contact_id = s.contact_id AND msg.account_id = s.account_id
)`

// Statistics returns totals followed by one entry per account.
func (r *Repository) Statistics(ctx context.Context) (Stats, []Stats, error) {
	var total Stats
	rows, err := r.pool.Query(ctx, conversationCTE+`
		SELECT a.id::text, a.email, COALESCE(SUM(conv.emails),0)::int, COUNT(conv.contact_id)::int,
			COUNT(*) FILTER (WHERE conv.state='bounced')::int, COUNT(*) FILTER (WHERE conv.state='replied')::int,
			COUNT(*) FILTER (WHERE conv.state='auto')::int
		FROM mail_accounts a LEFT JOIN conv ON conv.account_id = a.id
		GROUP BY a.id, a.email, a.created_at ORDER BY a.created_at`)
	if err != nil {
		return total, nil, fmt.Errorf("failed to compute statistics: %w", err)
	}
	defer rows.Close()
	accounts := []Stats{}
	for rows.Next() {
		var s Stats
		if err := rows.Scan(&s.AccountID, &s.Email, &s.EmailsSent, &s.Contacted, &s.Bounced, &s.Replied, &s.AutoOnly); err != nil {
			return total, nil, err
		}
		total.EmailsSent += s.EmailsSent
		total.Contacted += s.Contacted
		total.Bounced += s.Bounced
		total.Replied += s.Replied
		total.AutoOnly += s.AutoOnly
		s.finish()
		accounts = append(accounts, s)
	}
	total.finish()
	return total, accounts, rows.Err()
}

// Conversation summarizes the mail exchanged with one contact from one account.
type Conversation struct {
	ContactID    string    `json:"contact_id"`
	AccountID    string    `json:"account_id"`
	AccountEmail string    `json:"account_email"`
	ContactEmail string    `json:"contact_email"`
	Company      string    `json:"company"`
	Subject      string    `json:"subject"`
	State        string    `json:"state"`
	Emails       int       `json:"emails_sent"`
	Unread       int       `json:"unread"`
	Snippet      string    `json:"snippet"`
	FirstSentAt  time.Time `json:"first_sent_at"`
	LastAt       time.Time `json:"last_at"`
	// Warning is set when a reply asked for money or ID documents.
	Warning string `json:"warning,omitempty"`
}

// ListConversations returns a page of conversations and the total number that match.
func (r *Repository) ListConversations(ctx context.Context, accountID, state, search string, limit, offset int) ([]Conversation, int, error) {
	rows, err := r.pool.Query(ctx, conversationCTE+`
		SELECT conv.contact_id::text, conv.account_id::text, a.email, c.email, c.company, conv.subject, conv.state,
			conv.emails::int, conv.unread::int, conv.snippet, conv.first_sent, conv.last_at,
			COALESCE((SELECT o.error FROM outreach o WHERE o.contact_id = conv.contact_id
				AND o.error LIKE '`+SuspiciousReplyPrefix+`%' ORDER BY o.updated_at DESC LIMIT 1), ''),
			COUNT(*) OVER()::int
		FROM conv JOIN contacts c ON c.id = conv.contact_id JOIN mail_accounts a ON a.id = conv.account_id
		WHERE ($1 = '' OR conv.account_id::text = $1)
		  AND ($2 = '' OR conv.state = $2)
		  AND ($3 = '' OR POSITION(LOWER($3) IN LOWER(c.email || ' ' || c.company || ' ' || conv.subject)) > 0)
		ORDER BY (conv.unread > 0) DESC, conv.last_at DESC
		LIMIT $4 OFFSET $5`, accountID, state, search, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to list conversations: %w", err)
	}
	defer rows.Close()
	out := []Conversation{}
	total := 0
	for rows.Next() {
		var c Conversation
		if err := rows.Scan(&c.ContactID, &c.AccountID, &c.AccountEmail, &c.ContactEmail, &c.Company, &c.Subject,
			&c.State, &c.Emails, &c.Unread, &c.Snippet, &c.FirstSentAt, &c.LastAt, &c.Warning, &total); err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

// Thread returns the full exchange with a contact from one account, oldest first.
func (r *Repository) Thread(ctx context.Context, accountID, contactID string) ([]StoredMessage, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT o.id::text, o.account_id::text, o.id::text, COALESCE(o.gmail_message_id,''), COALESCE(o.gmail_thread_id,''),
			o.rfc_message_id, 'sent', a.email, '', c.email, o.subject, o.body, o.sent_at
		FROM outreach o JOIN contacts c ON c.id=o.contact_id JOIN mail_accounts a ON a.id=o.account_id
		WHERE o.account_id::text=$1 AND o.contact_id::text=$2 AND o.sent_at IS NOT NULL
		UNION ALL
		SELECT m.id::text, m.account_id::text, m.outreach_id::text, m.gmail_message_id, m.gmail_thread_id,
			m.rfc_message_id, m.kind, m.from_addr, m.reply_to, m.to_addr, m.subject, m.body, m.received_at
		FROM mail_messages m JOIN outreach o ON o.id=m.outreach_id
		WHERE m.account_id::text=$1 AND o.contact_id::text=$2
		ORDER BY 13`, accountID, contactID)
	if err != nil {
		return nil, fmt.Errorf("failed to load conversation: %w", err)
	}
	defer rows.Close()
	out := []StoredMessage{}
	for rows.Next() {
		var m StoredMessage
		if err := rows.Scan(&m.ID, &m.AccountID, &m.OutreachID, &m.MessageID, &m.ThreadID, &m.RFCMessageID, &m.Kind,
			&m.From, &m.ReplyTo, &m.To, &m.Subject, &m.Body, &m.ReceivedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MarkRead marks a conversation as read.
func (r *Repository) MarkRead(ctx context.Context, accountID, contactID string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE mail_messages m SET is_read=TRUE FROM outreach o
		WHERE o.id=m.outreach_id AND m.account_id::text=$1 AND o.contact_id::text=$2 AND NOT m.is_read`, accountID, contactID)
	return err
}
