package mailbox

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"emailauto-server/internal/poller"
	"emailauto-server/internal/sender"

	"github.com/go-chi/chi/v5"
)

// SyncRunner starts and reports background mailbox checks.
type SyncRunner interface {
	RunAsync() bool
	State() poller.State
}

// Dispatcher sends one chosen email.
type Dispatcher interface {
	SendByID(ctx context.Context, id string) (*sender.SendResult, error)
}

// Handler serves the account and conversation endpoints.
type Handler struct {
	repo        *Repository
	manager     *Manager
	sync        SyncRunner
	dispatcher  Dispatcher
	frontendURL string
}

// NewHandler creates a Handler.
func NewHandler(repo *Repository, manager *Manager, sync SyncRunner, dispatcher Dispatcher, frontendURL string) *Handler {
	return &Handler{repo: repo, manager: manager, sync: sync, dispatcher: dispatcher, frontendURL: strings.TrimRight(frontendURL, "/")}
}

// AuthRoutes registers /auth endpoints.
func (h *Handler) AuthRoutes(r chi.Router) {
	r.Get("/google", h.googleStart)
	r.Get("/callback", h.googleCallback)
	r.Get("/status", h.authStatus)
	r.With(requireJSON).Post("/disconnect", h.disconnectDefault)
}

// Routes registers endpoints under /mail.
func (h *Handler) Routes(r chi.Router) {
	r.Route("/mail", func(r chi.Router) {
		r.Use(requireJSON)
		r.Get("/accounts", h.listAccounts)
		r.Post("/accounts/oauth", h.startOAuth)
		r.Post("/accounts/app-password", h.addAppPassword)
		r.Delete("/accounts/{id}", h.disconnect)

		r.Post("/assign", h.assign)
		r.Post("/send", h.send)

		r.Get("/stats", h.stats)
		r.Get("/conversations", h.conversations)
		r.Get("/conversations/{account}/{contact}", h.thread)
		r.Post("/conversations/{account}/{contact}/reply", h.reply)

		r.Get("/sync", h.syncState)
		r.Post("/sync", h.syncNow)
	})
}

// requireJSON blocks cross-site form posts: JSON requests must pass the CORS preflight.
func requireJSON(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodOptions &&
			!strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func fail(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}

func decode(w http.ResponseWriter, r *http.Request, out any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(out); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload: "+err.Error())
		return false
	}
	return true
}

func (h *Handler) redirect(w http.ResponseWriter, r *http.Request, key, value string) {
	q := url.Values{}
	if key == "error" {
		q.Set("auth", "error")
	} else {
		q.Set("auth", "success")
	}
	q.Set(key, value)
	http.Redirect(w, r, h.frontendURL+"/auto?"+q.Encode(), http.StatusTemporaryRedirect)
}

func (h *Handler) googleStart(w http.ResponseWriter, r *http.Request) {
	u, err := h.manager.StartOAuth("", "")
	if err != nil {
		h.redirect(w, r, "error", err.Error())
		return
	}
	http.Redirect(w, r, u, http.StatusTemporaryRedirect)
}

func (h *Handler) googleCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		h.redirect(w, r, "error", "Google sign-in was denied: "+e)
		return
	}
	email, err := h.manager.FinishOAuth(r.Context(), q.Get("state"), q.Get("code"))
	if err != nil {
		h.redirect(w, r, "error", err.Error())
		return
	}
	h.redirect(w, r, "email", email)
}

func (h *Handler) authStatus(w http.ResponseWriter, r *http.Request) {
	accounts, err := h.manager.usable(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	if len(accounts) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"connected": false, "email": "", "accounts": 0})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"connected": true, "email": accounts[0].Email, "accounts": len(accounts)})
}

func (h *Handler) disconnectDefault(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusGone, "choose the account to disconnect in the accounts panel")
}

func (h *Handler) listAccounts(w http.ResponseWriter, r *http.Request) {
	accounts, err := h.repo.ListAccounts(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accounts":            accounts,
		"redirect_url":        h.manager.cfg.RedirectURL,
		"default_oauth_ready": h.manager.cfg.ClientID != "" && h.manager.cfg.ClientSecret != "",
	})
}

func (h *Handler) startOAuth(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	if !decode(w, r, &in) {
		return
	}
	u, err := h.manager.StartOAuth(in.ClientID, in.ClientSecret)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": u})
}

func (h *Handler) addAppPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"app_password"`
	}
	if !decode(w, r, &in) {
		return
	}
	email, err := h.manager.AddAppPassword(r.Context(), in.Email, in.Password)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"email": email})
}

func (h *Handler) disconnect(w http.ResponseWriter, r *http.Request) {
	if err := h.manager.Disconnect(r.Context(), chi.URLParam(r, "id")); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (h *Handler) activeAccount(ctx context.Context, id string) error {
	a, err := h.repo.GetAccount(ctx, id)
	if err != nil {
		return err
	}
	if a.Status == AccountDisconnected {
		return errors.New("that account is disconnected")
	}
	return nil
}

// assign queues emails on the account the user picked for this batch.
func (h *Handler) assign(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs       []string `json:"outreach_ids"`
		AccountID string   `json:"account_id"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.IDs) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "no emails selected")
		return
	}
	if err := h.activeAccount(r.Context(), in.AccountID); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "choose a connected account: "+err.Error())
		return
	}
	n, err := h.repo.AssignAccount(r.Context(), in.IDs, in.AccountID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"queued": n})
}

func (h *Handler) send(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"outreach_id"`
	}
	if !decode(w, r, &in) {
		return
	}
	// A slow send must still be recorded even if the browser gives up waiting.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 90*time.Second)
	defer cancel()
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(100 * time.Second))
	res, err := h.dispatcher.SendByID(ctx, in.ID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) stats(w http.ResponseWriter, r *http.Request) {
	total, accounts, err := h.repo.Statistics(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "accounts": accounts})
}

func (h *Handler) conversations(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	list, total, err := h.repo.ListConversations(r.Context(), q.Get("account_id"), q.Get("state"),
		strings.TrimSpace(q.Get("q")), 50, max(0, offset))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list, "total": total})
}

func (h *Handler) thread(w http.ResponseWriter, r *http.Request) {
	account, contact := chi.URLParam(r, "account"), chi.URLParam(r, "contact")
	messages, err := h.repo.Thread(r.Context(), account, contact)
	if err != nil {
		fail(w, err)
		return
	}
	if err := h.repo.MarkRead(r.Context(), account, contact); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, messages)
}

// ReplyTarget picks the message to answer and builds the reply headers.
func ReplyTarget(thread []StoredMessage) (to, subject, inReplyTo, threadID, outreachID string, err error) {
	if len(thread) == 0 {
		return "", "", "", "", "", ErrNotFound
	}
	// Answer the latest message from the other side; bounces cannot be answered.
	target := -1
	for i := len(thread) - 1; i >= 0; i-- {
		if thread[i].Kind == KindReply {
			target = i
			break
		}
		if thread[i].Kind == KindAuto && target < 0 && !strings.Contains(strings.ToLower(thread[i].From), "mailer-daemon") {
			target = i
		}
	}
	m := thread[len(thread)-1]
	if target >= 0 {
		m = thread[target]
		to = m.ReplyTo
		if to == "" {
			to = m.From
		}
	} else {
		// Nobody answered yet: continue the thread to the contact.
		for i := len(thread) - 1; i >= 0; i-- {
			if thread[i].Kind == KindSent {
				m, to = thread[i], thread[i].To
				break
			}
		}
	}
	if to == "" {
		return "", "", "", "", "", errors.New("no address to reply to")
	}
	subject = m.Subject
	if !strings.HasPrefix(strings.ToLower(subject), "re:") {
		subject = "Re: " + subject
	}
	return address(to), subject, m.RFCMessageID, m.ThreadID, m.OutreachID, nil
}

func (h *Handler) reply(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Body string `json:"body"`
	}
	if !decode(w, r, &in) {
		return
	}
	body := strings.TrimSpace(in.Body)
	if body == "" || len(body) > 20000 {
		writeError(w, http.StatusUnprocessableEntity, "write a reply of up to 20,000 characters")
		return
	}
	accountID, contactID := chi.URLParam(r, "account"), chi.URLParam(r, "contact")
	thread, err := h.repo.Thread(r.Context(), accountID, contactID)
	if err != nil {
		fail(w, err)
		return
	}
	to, subject, inReplyTo, threadID, outreachID, err := ReplyTarget(thread)
	if err != nil {
		fail(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 60*time.Second)
	defer cancel()
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(70 * time.Second))

	account, box, err := h.manager.Mailbox(ctx, accountID)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	defer box.Close()

	// Older sends did not record the Message-ID needed for threading.
	if inReplyTo == "" {
		for i := len(thread) - 1; i >= 0 && inReplyTo == ""; i-- {
			if thread[i].ThreadID == threadID && thread[i].MessageID != "" {
				if raw, err := box.Get(ctx, thread[i].MessageID); err == nil {
					if p, err := Parse(raw.Raw); err == nil {
						inReplyTo = p.RFCMessageID
					}
				}
			}
		}
	}

	sentID, sentThread, err := box.SendMail(ctx, to, subject, body, nil, inReplyTo, inReplyTo, threadID)
	if err != nil {
		writeError(w, http.StatusBadGateway, "reply was not sent: "+err.Error())
		return
	}
	rfc := ""
	if strings.HasPrefix(sentID, "<") {
		rfc = sentID
	}
	if sentThread == "" {
		sentThread = threadID
	}
	_, err = h.repo.RecordMessage(ctx, StoredMessage{
		AccountID: accountID, OutreachID: outreachID, MessageID: sentID, ThreadID: sentThread, RFCMessageID: rfc,
		Kind: KindSent, From: account.Email, To: to, Subject: subject, Body: body, ReceivedAt: time.Now().UTC(),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the reply was sent, but saving it failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sent": true, "to": to})
}

func (h *Handler) syncState(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.sync.State())
}

func (h *Handler) syncNow(w http.ResponseWriter, _ *http.Request) {
	h.sync.RunAsync()
	writeJSON(w, http.StatusAccepted, h.sync.State())
}
