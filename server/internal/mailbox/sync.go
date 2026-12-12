package mailbox

import (
	"emailauto-server/internal/pipeline"

	"context"
	"fmt"
	"strings"
	"time"

	"emailauto-server/internal/model"
)

const (
	syncWindowDays   = 60
	addressesPerPage = 30
	maxThreadLookups = 200
)

// Sync reads new mail for every connected account. It implements poller.Syncer.
func (m *Manager) Sync(ctx context.Context) (*model.SyncReport, error) {
	accounts, err := m.usable(ctx)
	if err != nil {
		return nil, err
	}
	report := &model.SyncReport{Accounts: len(accounts)}
	for _, a := range accounts {
		err := m.syncAccount(ctx, a, report)
		if err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", a.Email, err))
			m.logger.Warn("mailbox sync failed", "account", a.Email, "error", err)
			if serr := m.store.SetAccountState(ctx, a.ID, AccountError, truncateError(err), false); serr != nil {
				m.logger.Warn("could not record sync error", "error", serr)
			}
			continue
		}
		if err := m.store.SetAccountState(ctx, a.ID, AccountActive, "", true); err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", a.Email, err))
		}
	}
	return report, nil
}

func truncateError(err error) string {
	msg := err.Error()
	if strings.Contains(msg, "invalid_grant") {
		return "Google access expired or was revoked. Reconnect this account."
	}
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return strings.ToValidUTF8(msg, "")
}

// searchableAddress rejects addresses that could change the meaning of a Gmail query.
func searchableAddress(a string) bool {
	return strings.Contains(a, "@") && !strings.ContainsAny(a, " (){}\"'\\\r\n\t")
}

func (m *Manager) syncAccount(ctx context.Context, a Account, report *model.SyncReport) error {
	refs, err := m.store.SentRefs(ctx, a.ID, syncWindowDays)
	if err != nil || len(refs) == 0 {
		return err
	}
	box, err := m.open(ctx, a)
	if err != nil {
		return err
	}
	defer box.Close()

	// Messages to label once processing is done.
	var toLabel []string

	// Emails sent over SMTP have no Gmail thread yet: look it up by Message-ID.
	lookups := 0
	for i := range refs {
		r := &refs[i]
		if r.ThreadID != "" || r.RFCMessageID == "" || lookups >= maxThreadLookups {
			continue
		}
		lookups++
		found, err := box.Search(ctx, "rfc822msgid:"+strings.Trim(r.RFCMessageID, "<>"))
		if err != nil {
			return fmt.Errorf("thread lookup failed: %w", err)
		}
		if len(found) > 0 {
			r.MessageID, r.ThreadID = found[0].ID, found[0].ThreadID
			toLabel = append(toLabel, found[0].ID)
			if err := m.store.SetThread(ctx, r.OutreachID, r.MessageID, r.ThreadID); err != nil {
				return err
			}
		}
	}

	known, err := m.store.KnownMessages(ctx, a.ID)
	if err != nil {
		return err
	}
	matcher := NewMatcher(refs)
	threads := map[string]bool{}
	var addresses []string
	seenAddress := map[string]bool{}
	for _, r := range refs {
		if r.ThreadID != "" {
			threads[r.ThreadID] = true
		}
		if !seenAddress[r.ContactEmail] && searchableAddress(r.ContactEmail) {
			seenAddress[r.ContactEmail] = true
			addresses = append(addresses, r.ContactEmail)
		}
	}
	report.ThreadsChecked += len(threads)

	window := fmt.Sprintf("newer_than:%dd", syncWindowDays)
	var wanted []string
	queued := map[string]bool{}
	collect := func(query string, onlyThreads bool) error {
		found, err := box.Search(ctx, query)
		if err != nil {
			return err
		}
		for _, f := range found {
			if known[f.ID] || queued[f.ID] || (onlyThreads && !threads[f.ThreadID]) {
				continue
			}
			queued[f.ID] = true
			wanted = append(wanted, f.ID)
		}
		return nil
	}

	// 1. Anything in a thread we started, including replies written from Gmail itself.
	if err := collect(window, true); err != nil {
		return err
	}
	// 2. New emails from contacts that did not reply in the same thread.
	for start := 0; start < len(addresses); start += addressesPerPage {
		group := addresses[start:min(start+addressesPerPage, len(addresses))]
		if err := collect(fmt.Sprintf("%s from:(%s)", window, strings.Join(group, " OR ")), false); err != nil {
			return err
		}
	}
	// 3. Delivery failures.
	if err := collect(window+" from:(mailer-daemon OR postmaster)", false); err != nil {
		return err
	}

	var firstErr error
	failed := 0
	for _, id := range wanted {
		raw, err := box.Get(ctx, id)
		if err == nil {
			var inserted bool
			inserted, err = m.record(ctx, a, matcher, known, raw.ID, raw.ThreadID, raw.Raw, raw.ReceivedAt, report)
			if inserted {
				toLabel = append(toLabel, raw.ID)
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			failed++
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	m.applyLabel(ctx, a, box, toLabel, report)
	if firstErr != nil {
		return fmt.Errorf("%d of %d messages could not be processed: %w", failed, len(wanted), firstErr)
	}
	return nil
}

// applyLabel puts the configured Gmail label on new tracked mail. A failure is reported but
// does not fail the sync.
func (m *Manager) applyLabel(ctx context.Context, a Account, box Mailbox, ids []string, report *model.SyncReport) {
	if len(ids) == 0 {
		return
	}
	label := m.loadPrefs(ctx).Label
	l, ok := box.(labeler)
	if label == "" || !ok {
		return
	}
	if err := l.Label(ctx, ids, label); err != nil {
		report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", a.Email, err))
		m.logger.Warn("could not label messages", "account", a.Email, "label", label, "error", err)
	}
}

func (m *Manager) record(ctx context.Context, a Account, matcher *Matcher, known map[string]bool,
	id, threadID string, raw []byte, receivedAt time.Time, report *model.SyncReport) (bool, error) {
	p, err := Parse(raw)
	if err != nil {
		m.logger.Warn("skipping unreadable message", "account", a.Email, "message_id", id, "error", err)
		return false, nil
	}
	if p.RFCMessageID != "" && known[p.RFCMessageID] {
		return false, nil // already stored under another ID
	}
	if receivedAt.IsZero() {
		receivedAt = time.Now().UTC()
	}
	kind := Classify(p, a.Email)
	ref, ok := matcher.Match(p, threadID, kind, receivedAt.Unix())
	if !ok {
		return false, nil
	}
	var warning string
	if kind == KindReply {
		warning = pipeline.PaymentRequest(p.Body)
	}
	inserted, err := m.store.RecordMessage(ctx, StoredMessage{
		AccountID: a.ID, OutreachID: ref.OutreachID, MessageID: id, ThreadID: threadID, RFCMessageID: p.RFCMessageID,
		Kind: kind, From: p.From, ReplyTo: p.ReplyTo, To: p.To, Subject: p.Subject, Body: p.Body, ReceivedAt: receivedAt,
		Warning: warning,
	})
	if err != nil || !inserted {
		return false, err
	}
	switch kind {
	case KindReply:
		report.Replies++
	case KindBounce:
		report.Bounces++
	case KindAuto:
		report.AutoReplies++
	}
	return true, nil
}
