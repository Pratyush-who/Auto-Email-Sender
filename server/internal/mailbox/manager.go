package mailbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"net/url"
	"strings"
	"sync"
	"time"

	"emailauto-server/internal/gmail"
	"emailauto-server/internal/model"
	"emailauto-server/internal/sender"
)

const stateLifetime = 10 * time.Minute

// Store is the persistence the manager and syncer need.
type Store interface {
	ListAccounts(ctx context.Context) ([]Account, error)
	GetAccount(ctx context.Context, id string) (*Account, error)
	UpsertAccount(ctx context.Context, a Account) (string, error)
	SaveAccessToken(ctx context.Context, id, tokenEnc string, expiry time.Time) error
	DisconnectAccount(ctx context.Context, id string) error
	SetAccountState(ctx context.Context, id, status, lastError string, synced bool) error
	OutreachAccount(ctx context.Context, outreachID string) (string, *SentRef, error)
	SetSendInfo(ctx context.Context, outreachID, accountID, rfcMessageID string) error
	AssignAccount(ctx context.Context, ids []string, accountID string) (int64, error)
	SentRefs(ctx context.Context, accountID string, days int) ([]SentRef, error)
	SetThread(ctx context.Context, outreachID, messageID, threadID string) error
	KnownMessages(ctx context.Context, accountID string) (map[string]bool, error)
	RecordMessage(ctx context.Context, m StoredMessage) (bool, error)
}

// Config holds the Google client and encryption settings.
type Config struct {
	ClientID      string
	ClientSecret  string
	RedirectURL   string
	EncryptionKey string
	Logger        *slog.Logger
}

type pendingAuth struct {
	clientID, clientSecret string
	expires                time.Time
}

// Manager connects accounts and opens their mailboxes.
type Manager struct {
	store  Store
	cfg    Config
	logger *slog.Logger

	mu      sync.Mutex
	pending map[string]pendingAuth // OAuth state -> client used

	// open builds a mailbox for an account. Replaced in tests.
	open func(ctx context.Context, a Account) (Mailbox, error)
	// newGmail builds a Gmail API service. Replaced in tests.
	newGmail func(clientID, clientSecret string, store gmail.TokenStore) *gmail.GmailService
	// prefs reads the user's mail options. Nil means none.
	prefs func(ctx context.Context) (Prefs, error)
}

// WithPrefs sets where the manager reads BCC, Reply-To and label options from.
func (m *Manager) WithPrefs(f func(ctx context.Context) (Prefs, error)) *Manager {
	m.prefs = f
	return m
}

func (m *Manager) loadPrefs(ctx context.Context) Prefs {
	if m.prefs == nil {
		return Prefs{}
	}
	p, err := m.prefs(ctx)
	if err != nil {
		m.logger.Warn("could not read mail options, sending without them", "error", err)
		return Prefs{}
	}
	return p
}

// PlusAddress returns local+tag@domain, replacing any existing +suffix.
func PlusAddress(email, tag string) string {
	at := strings.LastIndex(email, "@")
	if tag == "" || at <= 0 {
		return ""
	}
	local, domain := email[:at], email[at+1:]
	if i := strings.Index(local, "+"); i >= 0 {
		local = local[:i]
	}
	return local + "+" + tag + "@" + domain
}

// extrasFor builds the headers for mail sent from account a.
func extrasFor(p Prefs, a Account) gmail.Extras {
	seen := map[string]bool{strings.ToLower(a.Email): true}
	keep := func(list []string) []string {
		var out []string
		for _, addr := range list {
			if k := strings.ToLower(addr); !seen[k] {
				seen[k] = true
				out = append(out, addr)
			}
		}
		return out
	}
	cc := keep(p.Cc) // CC first: an address in both lists is copied visibly once
	return gmail.Extras{Cc: cc, Bcc: keep(p.Bcc), ReplyTo: PlusAddress(a.Email, p.ReplyToTag)}
}

// NewManager creates a Manager.
func NewManager(store Store, cfg Config) *Manager {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	m := &Manager{store: store, cfg: cfg, logger: cfg.Logger, pending: map[string]pendingAuth{}}
	m.open = m.openMailbox
	m.newGmail = func(clientID, clientSecret string, ts gmail.TokenStore) *gmail.GmailService {
		return gmail.NewGmailService(gmail.ServiceConfig{
			ClientID: clientID, ClientSecret: clientSecret, RedirectURL: cfg.RedirectURL,
			EncryptionKey: cfg.EncryptionKey, Logger: cfg.Logger,
		}, ts)
	}
	return m
}

// accountTokens adapts one stored account to the Gmail service's token store.
type accountTokens struct {
	m *Manager
	a Account
}

func (t *accountTokens) GetToken(context.Context) (*gmail.OAuthTokenData, error) {
	access, err := gmail.DecryptAESGCM(t.a.AccessTokenEnc, t.m.cfg.EncryptionKey)
	if err != nil {
		access = "" // refreshed from the refresh token
	}
	data := &gmail.OAuthTokenData{AccountEmail: t.a.Email, EncryptedRefreshToken: t.a.SecretEnc, AccessToken: access, Scopes: gmail.GoogleOAuthScopes}
	if t.a.TokenExpiry != nil {
		data.Expiry = *t.a.TokenExpiry
	}
	return data, nil
}

func (t *accountTokens) SaveToken(ctx context.Context, d *gmail.OAuthTokenData) error {
	enc, err := gmail.EncryptAESGCM(d.AccessToken, t.m.cfg.EncryptionKey)
	if err != nil {
		return err
	}
	t.a.AccessTokenEnc, t.a.TokenExpiry = enc, &d.Expiry
	return t.m.store.SaveAccessToken(ctx, t.a.ID, enc, d.Expiry)
}

func (t *accountTokens) DeleteToken(ctx context.Context) error {
	return t.m.store.DisconnectAccount(ctx, t.a.ID)
}

type apiMailbox struct {
	*gmail.GmailService
	extras gmail.Extras
}

func (b apiMailbox) SendMail(ctx context.Context, to, subject, body string, attachments []gmail.Attachment, inReplyTo, references, threadID string) (string, string, error) {
	return b.SendMailWith(ctx, b.extras, to, subject, body, attachments, inReplyTo, references, threadID)
}

func (b apiMailbox) Get(ctx context.Context, id string) (*gmail.RawMessage, error) {
	return b.GetRawMessage(ctx, id)
}
func (apiMailbox) Close() error { return nil }

func (m *Manager) clientFor(a Account) (string, string, error) {
	if a.ClientID == "" {
		return m.cfg.ClientID, m.cfg.ClientSecret, nil
	}
	secret, err := gmail.DecryptAESGCM(a.ClientSecretEnc, m.cfg.EncryptionKey)
	if err != nil {
		return "", "", fmt.Errorf("could not read the stored client secret: %w", err)
	}
	return a.ClientID, secret, nil
}

func (m *Manager) openMailbox(ctx context.Context, a Account) (Mailbox, error) {
	if a.Status == AccountDisconnected || a.SecretEnc == "" {
		return nil, fmt.Errorf("google account is not connected: reconnect %s", a.Email)
	}
	extras := extrasFor(m.loadPrefs(ctx), a)
	if a.AuthType == AuthAppPassword {
		password, err := gmail.DecryptAESGCM(a.SecretEnc, m.cfg.EncryptionKey)
		if err != nil {
			return nil, fmt.Errorf("could not read the stored app password for %s: %w", a.Email, err)
		}
		box := newAppMailbox(a.Email, password)
		box.extras = extras
		return box, nil
	}
	id, secret, err := m.clientFor(a)
	if err != nil {
		return nil, err
	}
	return apiMailbox{GmailService: m.newGmail(id, secret, &accountTokens{m: m, a: a}), extras: extras}, nil
}

// Mailbox opens the mailbox of an account. Callers must Close it.
func (m *Manager) Mailbox(ctx context.Context, accountID string) (Account, Mailbox, error) {
	a, err := m.store.GetAccount(ctx, accountID)
	if err != nil {
		return Account{}, nil, err
	}
	box, err := m.open(ctx, *a)
	return *a, box, err
}

// StartOAuth returns the Google consent URL. Empty credentials use the server's client.
func (m *Manager) StartOAuth(clientID, clientSecret string) (string, error) {
	clientID, clientSecret = strings.TrimSpace(clientID), strings.TrimSpace(clientSecret)
	if (clientID == "") != (clientSecret == "") {
		return "", errors.New("enter both the client ID and the client secret, or neither")
	}
	custom := clientID != ""
	if !custom {
		clientID, clientSecret = m.cfg.ClientID, m.cfg.ClientSecret
	}
	if clientID == "" || clientSecret == "" {
		return "", errors.New("no Google OAuth client is configured: add a client ID and secret")
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	state := hex.EncodeToString(raw)

	m.mu.Lock()
	for k, p := range m.pending {
		if time.Now().After(p.expires) {
			delete(m.pending, k)
		}
	}
	p := pendingAuth{expires: time.Now().Add(stateLifetime)}
	if custom {
		p.clientID, p.clientSecret = clientID, clientSecret
	}
	m.pending[state] = p
	m.mu.Unlock()

	u, err := url.Parse(m.newGmail(clientID, clientSecret, nil).GetAuthURL(state))
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("prompt", "consent select_account") // let the user pick which account to add
	u.RawQuery = q.Encode()
	return u.String(), nil
}

type captureTokens struct{ data *gmail.OAuthTokenData }

func (c *captureTokens) SaveToken(_ context.Context, d *gmail.OAuthTokenData) error {
	c.data = d
	return nil
}
func (c *captureTokens) GetToken(context.Context) (*gmail.OAuthTokenData, error) { return c.data, nil }
func (c *captureTokens) DeleteToken(context.Context) error                       { return nil }

// FinishOAuth exchanges the code and saves the account.
func (m *Manager) FinishOAuth(ctx context.Context, state, code string) (string, error) {
	m.mu.Lock()
	p, ok := m.pending[state]
	delete(m.pending, state)
	m.mu.Unlock()
	if !ok || time.Now().After(p.expires) {
		return "", errors.New("this sign-in link expired: start again from the accounts panel")
	}
	clientID, clientSecret := p.clientID, p.clientSecret
	if clientID == "" {
		clientID, clientSecret = m.cfg.ClientID, m.cfg.ClientSecret
	}
	captured := &captureTokens{}
	data, err := m.newGmail(clientID, clientSecret, captured).HandleCallback(ctx, code)
	if err != nil {
		return "", err
	}
	if data.AccountEmail == "" || data.EncryptedRefreshToken == "" {
		return "", errors.New("google did not return offline access: remove the app from your Google account and try again")
	}
	access, err := gmail.EncryptAESGCM(data.AccessToken, m.cfg.EncryptionKey)
	if err != nil {
		return "", err
	}
	a := Account{Email: data.AccountEmail, AuthType: AuthOAuth, SecretEnc: data.EncryptedRefreshToken,
		AccessTokenEnc: access, TokenExpiry: &data.Expiry, ClientID: p.clientID}
	if p.clientID != "" {
		if a.ClientSecretEnc, err = gmail.EncryptAESGCM(p.clientSecret, m.cfg.EncryptionKey); err != nil {
			return "", err
		}
	}
	if _, err := m.store.UpsertAccount(ctx, a); err != nil {
		return "", err
	}
	return data.AccountEmail, nil
}

// AddAppPassword verifies an app password with Gmail and saves the account.
func (m *Manager) AddAppPassword(ctx context.Context, email, password string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	password = strings.Join(strings.Fields(password), "") // Google shows it in groups of four
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email {
		return "", errors.New("enter a valid email address")
	}
	if len(password) != 16 {
		return "", errors.New("a Google app password has 16 letters (this is not your normal password)")
	}
	ctx, cancel := context.WithTimeout(ctx, 13*time.Second)
	defer cancel()
	box := newAppMailbox(email, password)
	defer box.Close()
	if err := box.Verify(ctx); err != nil {
		return "", err
	}
	enc, err := gmail.EncryptAESGCM(password, m.cfg.EncryptionKey)
	if err != nil {
		return "", err
	}
	if _, err := m.store.UpsertAccount(ctx, Account{Email: email, AuthType: AuthAppPassword, SecretEnc: enc}); err != nil {
		return "", err
	}
	return email, nil
}

// Disconnect revokes OAuth access and removes the stored credentials.
func (m *Manager) Disconnect(ctx context.Context, id string) error {
	a, err := m.store.GetAccount(ctx, id)
	if err != nil {
		return err
	}
	if a.AuthType == AuthOAuth && a.SecretEnc != "" {
		clientID, secret, err := m.clientFor(*a)
		if err == nil {
			return m.newGmail(clientID, secret, &accountTokens{m: m, a: *a}).Disconnect(ctx)
		}
	}
	return m.store.DisconnectAccount(ctx, id)
}

// usable returns accounts that have credentials.
func (m *Manager) usable(ctx context.Context) ([]Account, error) {
	all, err := m.store.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	var out []Account
	for _, a := range all {
		if a.Status != AccountDisconnected {
			out = append(out, a)
		}
	}
	return out, nil
}

// Route chooses the account for an email. It implements sender.AccountRouter.
func (m *Manager) Route(ctx context.Context, o model.Outreach) (*sender.Route, error) {
	accountID, parent, err := m.store.OutreachAccount(ctx, o.ID)
	if err != nil {
		return nil, err
	}
	if accountID == "" {
		accounts, err := m.usable(ctx)
		if err != nil {
			return nil, err
		}
		switch len(accounts) {
		case 0:
			return nil, errors.New("google account not connected: add a Gmail account in Settings & Profile")
		case 1:
			accountID = accounts[0].ID
		default:
			return nil, sender.ErrAccountNotChosen
		}
	}
	a, box, err := m.Mailbox(ctx, accountID)
	if err != nil {
		return nil, err
	}
	route := &sender.Route{AccountID: a.ID, AccountEmail: a.Email, Mailer: box, SentToday: a.SentToday, Close: func() { _ = box.Close() }}
	if parent != nil {
		route.ThreadID = parent.ThreadID
		rfc := parent.RFCMessageID
		if rfc == "" && parent.MessageID != "" {
			// Older sends did not record the Message-ID needed to continue a thread.
			if raw, err := box.Get(ctx, parent.MessageID); err == nil {
				if p, err := Parse(raw.Raw); err == nil {
					rfc = p.RFCMessageID
				}
			}
		}
		route.InReplyTo, route.References = rfc, rfc
	}
	return route, nil
}

// Sent records the account used for a delivered email.
func (m *Manager) Sent(ctx context.Context, outreachID string, route *sender.Route, messageID string) error {
	rfc := ""
	if strings.HasPrefix(messageID, "<") {
		rfc = messageID
	}
	return m.store.SetSendInfo(ctx, outreachID, route.AccountID, rfc)
}

// Failed records an account problem found while sending.
func (m *Manager) Failed(ctx context.Context, accountID, reason string) {
	if err := m.store.SetAccountState(ctx, accountID, AccountError, reason, false); err != nil {
		m.logger.Warn("could not record account error", "error", err)
	}
}
