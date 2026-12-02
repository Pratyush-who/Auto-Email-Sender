package sender

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"emailauto-server/internal/gmail"
	"emailauto-server/internal/model"
)

// SenderStatus represents the operational state of the email sender.
type SenderStatus string

const (
	SenderStatusIdle    SenderStatus = "idle"
	SenderStatusRunning SenderStatus = "running"
	SenderStatusPaused  SenderStatus = "paused"
	SenderStatusStopped SenderStatus = "stopped"
)

// OutreachStore defines database operations needed by the sender.
type OutreachStore interface {
	GetPendingOutreachToSend(ctx context.Context, limit int) ([]model.Outreach, error)
	CountSentToday(ctx context.Context) (int, error)
	HasSentToAddressOrCompanyWithinDays(ctx context.Context, email, company string, days int) (bool, error)
	HasExistingInitialOutreach(ctx context.Context, contactID string, excludeID ...string) (bool, error)
	UpdateStatus(ctx context.Context, id string, status model.OutreachStatus, gmailMsgID, gmailThreadID, errText string, sentAt *time.Time) error
	MarkContactInvalid(ctx context.Context, contactID string, reason string) error
	ListOutreach(ctx context.Context, filter model.OutreachFilter) ([]model.Outreach, error)
}

// ProfileStore defines profile access for resume attachments.
type ProfileStore interface {
	Get(ctx context.Context) (*model.Profile, error)
}

// SettingsStore defines access to scheduling and rate limit settings.
type SettingsStore interface {
	Get(ctx context.Context) (*model.Settings, error)
}

// EmailSender defines the method for sending emails via Gmail.
type EmailSender interface {
	SendMail(ctx context.Context, to, subject, body string, attachments []gmail.Attachment, inReplyTo, references, threadID string) (messageID, threadIDOut string, err error)
}

// ErrAccountNotChosen means several accounts are connected and none was picked for an email.
var ErrAccountNotChosen = errors.New("choose which account should send this email")

// Route is the account selected for one email.
type Route struct {
	AccountID    string
	AccountEmail string
	Mailer       EmailSender
	SentToday    int
	// Threading headers for follow-ups.
	InReplyTo, References, ThreadID string
	Close                           func()
}

// AccountRouter picks the sending account when several are supported.
type AccountRouter interface {
	Route(ctx context.Context, o model.Outreach) (*Route, error)
	Sent(ctx context.Context, outreachID string, route *Route, messageID string) error
	Failed(ctx context.Context, accountID, reason string)
}

// outreachGetter loads one chosen email.
type outreachGetter interface {
	GetOutreachByID(ctx context.Context, id string) (*model.Outreach, error)
}

// WithRouter enables per-account sending. The daily cap then applies to each account.
func (s *Sender) WithRouter(r AccountRouter) *Sender {
	s.router = r
	return s
}

// StatusReport provides a snapshot of sender state and metrics.
type StatusReport struct {
	State       SenderStatus `json:"state"`
	PauseReason string       `json:"pause_reason,omitempty"`
	PausedUntil *time.Time   `json:"paused_until,omitempty"`
	DailySent   int          `json:"daily_sent"`
	DailyCap    int          `json:"daily_cap"`
	ActiveQueue int          `json:"active_queue"`
}

// SendResult describes the outcome of a single outreach attempt.
type SendResult struct {
	OutreachID   string `json:"outreach_id"`
	Sent         bool   `json:"sent"`
	Skipped      bool   `json:"skipped"`
	Reason       string `json:"reason,omitempty"`
	GmailMessage string `json:"gmail_message_id,omitempty"`
}

// Sender orchestrates queue processing, guardrail enforcement, and dispatching.
type Sender struct {
	mu            sync.RWMutex
	sendMu        sync.Mutex
	state         SenderStatus
	pauseReason   string
	pausedUntil   *time.Time
	outreachStore OutreachStore
	profileStore  ProfileStore
	settingsStore SettingsStore
	mailer        EmailSender
	router        AccountRouter
	logger        *slog.Logger

	// Testable hooks
	nowFunc     func() time.Time
	sleepFunc   func(d time.Duration)
	readFile    func(path string) ([]byte, error)
	randIntn    func(n int) int
}

// NewSender creates a new Sender instance.
func NewSender(
	outreachStore OutreachStore,
	profileStore ProfileStore,
	settingsStore SettingsStore,
	mailer EmailSender,
	logger *slog.Logger,
) *Sender {
	if logger == nil {
		logger = slog.Default()
	}
	return &Sender{
		state:         SenderStatusIdle,
		outreachStore: outreachStore,
		profileStore:  profileStore,
		settingsStore: settingsStore,
		mailer:        mailer,
		logger:        logger,
		nowFunc:       time.Now,
		sleepFunc:     time.Sleep,
		readFile:      os.ReadFile,
		randIntn:      rand.Intn,
	}
}

// Pause pauses the sender with an explanatory reason.
func (s *Sender) Pause(reason string, until *time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = SenderStatusPaused
	s.pauseReason = reason
	s.pausedUntil = until
	s.logger.Info("sender paused", "reason", reason, "until", until)
}

// Resume clears paused or stopped state and resumes the sender.
func (s *Sender) Resume() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = SenderStatusIdle
	s.pauseReason = ""
	s.pausedUntil = nil
	s.logger.Info("sender resumed to idle/ready state")
}

// StopAll stops the sender and prevents further automatic dispatches.
func (s *Sender) StopAll(ctx context.Context) error {
	s.mu.Lock()
	s.state = SenderStatusStopped
	s.pauseReason = "stopped by user"
	s.pausedUntil = nil
	s.mu.Unlock()

	s.logger.Info("sender stop-all requested")
	return nil
}

// GetStatus returns the current status, metrics, and queue size.
func (s *Sender) GetStatus(ctx context.Context) (*StatusReport, error) {
	s.mu.RLock()
	state := s.state
	pauseReason := s.pauseReason
	pausedUntil := s.pausedUntil
	s.mu.RUnlock()

	// Check if pause expired
	if state == SenderStatusPaused && pausedUntil != nil && s.nowFunc().After(*pausedUntil) {
		s.Resume()
		state = SenderStatusIdle
		pauseReason = ""
		pausedUntil = nil
	}

	dailySent := 0
	if s.outreachStore != nil {
		if count, err := s.outreachStore.CountSentToday(ctx); err == nil {
			dailySent = count
		}
	}

	dailyCap := 30
	if s.settingsStore != nil {
		if settings, err := s.settingsStore.Get(ctx); err == nil && settings != nil {
			dailyCap = settings.DailyCap
		}
	}

	activeQueue := 0
	if s.outreachStore != nil {
		queued, _ := s.outreachStore.ListOutreach(ctx, model.OutreachFilter{
			Status: model.OutreachStatusQueued,
			Limit:  1000,
		})
		activeQueue = len(queued)
	}

	return &StatusReport{
		State:       state,
		PauseReason: pauseReason,
		PausedUntil: pausedUntil,
		DailySent:   dailySent,
		DailyCap:    dailyCap,
		ActiveQueue: activeQueue,
	}, nil
}

// SendNext picks the next approved/queued outreach and attempts to send it while enforcing all guardrails.
// If force is true, it bypasses the send_window restrictions (used for manual on-demand dispatches).
func (s *Sender) SendNext(ctx context.Context, force bool) (*SendResult, error) {
	return s.dispatch(ctx, "", force)
}

// SendByID sends one queued email chosen by the user, skipping the send window and cooldown.
func (s *Sender) SendByID(ctx context.Context, id string) (*SendResult, error) {
	if strings.TrimSpace(id) == "" {
		return &SendResult{Skipped: true, Reason: "no email chosen"}, nil
	}
	return s.dispatch(ctx, id, true)
}

func (s *Sender) dispatch(ctx context.Context, id string, force bool) (*SendResult, error) {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()

	s.mu.Lock()
	if s.state == SenderStatusPaused {
		// Check if pausedUntil expired
		if s.pausedUntil != nil && s.nowFunc().After(*s.pausedUntil) {
			s.state = SenderStatusIdle
			s.pauseReason = ""
			s.pausedUntil = nil
		} else {
			reason := s.pauseReason
			s.mu.Unlock()
			return &SendResult{Skipped: true, Reason: "sender is paused: " + reason}, nil
		}
	}
	if s.state == SenderStatusStopped {
		s.mu.Unlock()
		return &SendResult{Skipped: true, Reason: "sender is stopped"}, nil
	}
	s.mu.Unlock()

	// 1. Load active settings
	var settings model.Settings
	if s.settingsStore != nil {
		if st, err := s.settingsStore.Get(ctx); err == nil && st != nil {
			settings = *st
		} else {
			settings = model.DefaultSettings()
		}
	} else {
		settings = model.DefaultSettings()
	}

	now := s.nowFunc()

	// 2. Enforce send_window (default 09:00-19:00 IST) unless forced by manual dispatch
	if !force {
		inWindow, winReason := IsWithinSendWindow(now, settings.SendWindow)
		if !inWindow {
			s.logger.Info("send skipped: outside send window", "reason", winReason)
			return &SendResult{Skipped: true, Reason: winReason}, nil
		}
	}

	// 3. Without account routing the daily cap is global
	if s.router == nil {
		sentToday, err := s.outreachStore.CountSentToday(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to count sent today: %w", err)
		}
		if sentToday >= settings.DailyCap {
			s.logger.Info("send skipped: daily cap reached", "sent", sentToday, "cap", settings.DailyCap)
			return capReached(sentToday, settings.DailyCap, ""), nil
		}
	}

	// 4. Pick the email and the account that will send it
	target, route, skipped, err := s.pick(ctx, id, settings.DailyCap)
	if err != nil || skipped != nil {
		return skipped, err
	}
	if route != nil && route.Close != nil {
		defer route.Close()
	}

	// 5-6. Duplicate & cooldown guardrails (skipped when force=true for explicit manual resends)
	if !force {
		// 5. Guardrail: Never send initial if another initial exists or was already sent for this contact
		if target.Kind == model.OutreachKindInitial {
			hasExisting, err := s.outreachStore.HasExistingInitialOutreach(ctx, target.ContactID, target.ID)
			if err == nil && hasExisting {
				reason := "initial outreach already exists or was sent for this contact"
				s.logger.Warn("skipping outreach", "outreach_id", target.ID, "reason", reason)
				_ = s.outreachStore.UpdateStatus(ctx, target.ID, model.OutreachStatusSkipped, "", "", reason, nil)
				return &SendResult{OutreachID: target.ID, Skipped: true, Reason: reason}, nil
			}
		}

		// 6. Guardrail: Never email the same address or same company twice within 30 days.
		// Follow-ups are expected to reach someone already contacted.
		hasRecent := false
		if target.Kind != model.OutreachKindFollowup1 && target.Kind != model.OutreachKindFollowup2 {
			var checkErr error
			hasRecent, checkErr = s.outreachStore.HasSentToAddressOrCompanyWithinDays(ctx, target.ContactEmail, target.Company, 30)
			if checkErr != nil {
				return nil, fmt.Errorf("failed to check the contact cooldown: %w", checkErr)
			}
		}
		if hasRecent {
			reason := fmt.Sprintf("email (%s) or company (%s) already contacted within the last 30 days", target.ContactEmail, target.Company)
			s.logger.Warn("skipping outreach", "outreach_id", target.ID, "reason", reason)
			_ = s.outreachStore.UpdateStatus(ctx, target.ID, model.OutreachStatusSkipped, "", "", reason, nil)
			return &SendResult{OutreachID: target.ID, Skipped: true, Reason: reason}, nil
		}
	}

	// 7. Attach candidate resume PDF if present
	var attachments []gmail.Attachment
	if s.profileStore != nil {
		profile, err := s.profileStore.Get(ctx)
		if err == nil && profile != nil && strings.TrimSpace(profile.ResumePath) != "" {
			resumePath := strings.ReplaceAll(strings.TrimSpace(profile.ResumePath), "\\", "/")
			data, err := s.readFile(resumePath)
			if err != nil {
				altPath := filepath.Join("/app/uploads", filepath.Base(resumePath))
				if altData, altErr := s.readFile(altPath); altErr == nil && len(altData) > 0 {
					data = altData
					err = nil
					resumePath = altPath
				}
			}
			if err == nil && len(data) > 0 {
				filename := filepath.Base(resumePath)
				if !strings.HasSuffix(strings.ToLower(filename), ".pdf") {
					filename += ".pdf"
				}
				attachments = append(attachments, gmail.Attachment{
					Filename:    filename,
					ContentType: "application/pdf",
					Content:     data,
				})
				s.logger.Info("attached resume to outreach", "path", resumePath, "bytes", len(data))
			} else {
				s.logger.Warn("could not read resume file for attachment", "path", resumePath, "error", err)
			}
		}
	}

	// 8. Dispatch email via Gmail
	mailer := s.mailer
	var inReplyTo, references, threadIn string
	if route != nil {
		mailer = route.Mailer
		inReplyTo, references, threadIn = route.InReplyTo, route.References, route.ThreadID
	}
	if mailer == nil {
		return &SendResult{
			OutreachID: target.ID,
			Sent:       false,
			Skipped:    true,
			Reason:     "Google account not connected: Connect your Gmail account in Settings & Profile to send real emails",
		}, nil
	}

	msgID, threadID, sendErr := mailer.SendMail(
		ctx,
		target.ContactEmail,
		target.Subject,
		target.Body,
		attachments,
		inReplyTo, references, threadIn,
	)

	// 9. Error handling for Gmail response
	if sendErr != nil {
		s.logger.Error("failed to send email via gmail", "outreach_id", target.ID, "error", sendErr)
		errStr := sendErr.Error()
		errLower := strings.ToLower(errStr)

		if strings.Contains(errLower, "google account is not connected") || strings.Contains(errLower, "please connect first") {
			return &SendResult{
				OutreachID: target.ID,
				Sent:       false,
				Skipped:    true,
				Reason:     "Google account not connected: Connect your Gmail account in Settings & Profile to send real emails",
			}, nil
		}

		quota := strings.Contains(errLower, "429") || strings.Contains(errLower, "quota") || strings.Contains(errLower, "ratelimit") ||
			strings.Contains(errLower, "5.4.5") || strings.Contains(errLower, "limit exceeded")
		auth := strings.Contains(errLower, "401") || strings.Contains(errLower, "unauthorized") || strings.Contains(errLower, "invalid_grant")

		// With several accounts, one account's problem must not stop the others.
		if route != nil && (quota || auth) {
			reason := "Gmail sending limit reached for " + route.AccountEmail
			if auth {
				reason = "Sign-in expired for " + route.AccountEmail + ": reconnect it"
			}
			s.router.Failed(ctx, route.AccountID, reason)
			_ = s.outreachStore.UpdateStatus(ctx, target.ID, model.OutreachStatusQueued, "", "", reason, nil)
			return &SendResult{OutreachID: target.ID, Reason: reason}, nil
		}

		// 429 / Quota Exceeded -> Pause till next day
		if quota {
			nextDay := tomorrowMidnightIST(now)
			s.Pause("Gmail quota exceeded (429), paused until tomorrow", &nextDay)
			_ = s.outreachStore.UpdateStatus(ctx, target.ID, model.OutreachStatusQueued, "", "", "Gmail quota exceeded (429): paused until tomorrow", nil)
			return &SendResult{
				OutreachID: target.ID,
				Sent:       false,
				Reason:     "Gmail API 429 quota exceeded: sender paused until tomorrow",
			}, nil
		}

		// 401 Unauthorized -> Pause + Prompt Reconnect
		if auth {
			s.Pause("Google authentication expired (401), please reconnect your account in settings", nil)
			_ = s.outreachStore.UpdateStatus(ctx, target.ID, model.OutreachStatusQueued, "", "", "Google auth expired (401)", nil)
			return &SendResult{
				OutreachID: target.ID,
				Sent:       false,
				Reason:     "Google authentication expired (401): reconnect required",
			}, nil
		}

		// Bounce / Delivery failure -> Mark contact invalid
		if strings.Contains(errLower, "bounce") || strings.Contains(errLower, "550") || strings.Contains(errLower, "mailbox unavailable") {
			_ = s.outreachStore.UpdateStatus(ctx, target.ID, model.OutreachStatusFailed, "", "", "Delivery failed: "+errStr, nil)
			_ = s.outreachStore.MarkContactInvalid(ctx, target.ContactID, errStr)
			return &SendResult{
				OutreachID: target.ID,
				Sent:       false,
				Reason:     "Email bounced/rejected: contact marked invalid",
			}, nil
		}

		// General send error
		_ = s.outreachStore.UpdateStatus(ctx, target.ID, model.OutreachStatusFailed, "", "", errStr, nil)
		return &SendResult{
			OutreachID: target.ID,
			Sent:       false,
			Reason:     "Send failed: " + errStr,
		}, nil
	}

	// 10. Log send in outreach
	sentAt := s.nowFunc().UTC()
	if err := s.outreachStore.UpdateStatus(ctx, target.ID, model.OutreachStatusSent, msgID, threadID, "", &sentAt); err != nil {
		s.logger.Warn("failed to update outreach status to sent", "outreach_id", target.ID, "error", err)
	}

	s.logger.Info("outreach successfully dispatched",
		"outreach_id", target.ID,
		"to", target.ContactEmail,
		"msg_id", msgID,
		"thread_id", threadID,
	)

	if route != nil {
		if err := s.router.Sent(ctx, target.ID, route, msgID); err != nil {
			s.logger.Warn("failed to record sending account", "outreach_id", target.ID, "error", err)
		}
	}

	// 11. Randomized gap delay (gap_min..gap_max minutes)
	gapMin := settings.GapMinMinutes
	if gapMin <= 0 {
		gapMin = 2
	}
	gapMax := settings.GapMaxMinutes
	if gapMax < gapMin {
		gapMax = gapMin + 4
	}

	gapMinutes := gapMin
	if gapMax > gapMin {
		gapMinutes += s.randIntn(gapMax - gapMin + 1)
	}
	if !force && gapMinutes > 0 {
		gapDuration := time.Duration(gapMinutes) * time.Minute
		s.logger.Info("enforcing randomized pacing gap before next background send", "minutes", gapMinutes)
		s.sleepFunc(gapDuration)
	}

	return &SendResult{
		OutreachID:   target.ID,
		Sent:         true,
		GmailMessage: msgID,
	}, nil
}

func capReached(sent, limit int, account string) *SendResult {
	reason := fmt.Sprintf("daily send cap (%d/%d) reached for today", sent, limit)
	if account != "" {
		reason += " on " + account
	}
	return &SendResult{Skipped: true, Reason: reason}
}

// pick returns the email to send. With routing, queued emails that cannot be sent yet
// (no account chosen, or the account is at its cap) do not block the ones behind them.
func (s *Sender) pick(ctx context.Context, id string, dailyCap int) (model.Outreach, *Route, *SendResult, error) {
	var none model.Outreach
	var candidates []model.Outreach

	if id != "" {
		getter, ok := s.outreachStore.(outreachGetter)
		if !ok {
			return none, nil, nil, errors.New("sending a chosen email is not supported by this store")
		}
		o, err := getter.GetOutreachByID(ctx, id)
		if err != nil {
			return none, nil, nil, fmt.Errorf("failed to load outreach: %w", err)
		}
		if o == nil || (o.Status != model.OutreachStatusQueued && o.Status != model.OutreachStatusApproved) {
			return none, nil, &SendResult{OutreachID: id, Skipped: true, Reason: "this email is not waiting to be sent"}, nil
		}
		candidates = []model.Outreach{*o}
	} else {
		limit := 1
		if s.router != nil {
			limit = 500
		}
		pending, err := s.outreachStore.GetPendingOutreachToSend(ctx, limit)
		if err != nil {
			return none, nil, nil, fmt.Errorf("failed to fetch pending outreach: %w", err)
		}
		candidates = pending
	}

	if len(candidates) == 0 {
		return none, nil, &SendResult{Skipped: true, Reason: "no approved or queued outreach waiting in queue"}, nil
	}
	if s.router == nil {
		return candidates[0], nil, nil, nil
	}

	var blocked *SendResult
	for _, o := range candidates {
		route, err := s.router.Route(ctx, o)
		if err != nil {
			blocked = &SendResult{OutreachID: o.ID, Skipped: true, Reason: err.Error()}
			continue
		}
		if route.SentToday >= dailyCap {
			blocked = capReached(route.SentToday, dailyCap, route.AccountEmail)
			blocked.OutreachID = o.ID
			if route.Close != nil {
				route.Close()
			}
			continue
		}
		return o, route, nil, nil
	}
	return none, nil, blocked, nil
}

// IsWithinSendWindow checks if current time falls within configured window (e.g. "09:00-19:00 IST").
func IsWithinSendWindow(now time.Time, windowStr string) (bool, string) {
	windowStr = strings.TrimSpace(windowStr)
	if windowStr == "" {
		windowStr = "09:00-19:00 IST"
	}

	parts := strings.Fields(windowStr)
	rangeStr := parts[0]
	zoneStr := "IST"
	if len(parts) > 1 {
		zoneStr = strings.ToUpper(parts[1])
	}

	// Determine timezone
	var loc *time.Location
	switch zoneStr {
	case "IST":
		loc = time.FixedZone("IST", 5*3600+30*60)
	case "UTC", "GMT":
		loc = time.UTC
	default:
		var err error
		loc, err = time.LoadLocation(zoneStr)
		if err != nil {
			loc = time.FixedZone("IST", 5*3600+30*60)
		}
	}

	localNow := now.In(loc)

	times := strings.Split(rangeStr, "-")
	if len(times) != 2 {
		return true, "" // Malformed format, allow send
	}

	startMins, err1 := parseMins(times[0])
	endMins, err2 := parseMins(times[1])
	if err1 != nil || err2 != nil {
		return true, ""
	}

	currentMins := localNow.Hour()*60 + localNow.Minute()
	if currentMins < startMins || currentMins > endMins {
		return false, fmt.Sprintf("current time (%02d:%02d %s) is outside send window (%s)",
			localNow.Hour(), localNow.Minute(), zoneStr, windowStr)
	}

	return true, ""
}

func parseMins(tStr string) (int, error) {
	parts := strings.Split(strings.TrimSpace(tStr), ":")
	if len(parts) != 2 {
		return 0, fmt.Errorf("invalid time format")
	}
	h, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, err
	}
	m, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, err
	}
	return h*60 + m, nil
}

func tomorrowMidnightIST(t time.Time) time.Time {
	ist := time.FixedZone("IST", 5*3600+30*60)
	inIST := t.In(ist)
	tomorrow := time.Date(inIST.Year(), inIST.Month(), inIST.Day()+1, 0, 0, 0, 0, ist)
	return tomorrow.UTC()
}
