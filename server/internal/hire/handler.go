package hire

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
)

// Handler serves the /api/hire endpoints.
type Handler struct {
	store   Store
	service *Service
	profile ProfileReader
}

// NewHandler creates a Handler.
func NewHandler(store Store, service *Service, profile ProfileReader) *Handler {
	return &Handler{store: store, service: service, profile: profile}
}

// Routes registers the endpoints under /hire on the given router.
func (h *Handler) Routes(r chi.Router) {
	r.Route("/hire", func(r chi.Router) {
		r.Use(requireJSON)
		r.Get("/status", h.status)
		r.Post("/cancel", h.cancel)

		r.Get("/searches", h.listSearches)
		r.Post("/searches", h.saveSearch)
		r.Put("/searches/{id}", h.saveSearch)
		r.Delete("/searches/{id}", h.deleteSearch)
		r.Post("/searches/{id}/run", h.runSearch)

		r.Get("/jobs", h.listJobs)
		r.Post("/jobs/status", h.setJobStatus)
		r.Post("/jobs/score", h.scoreJobs)

		r.Get("/answers", h.listAnswers)
		r.Put("/answers", h.saveAnswers)
		r.Post("/answers/suggest", h.suggestAnswers)

		r.Get("/settings", h.getSettings)
		r.Put("/settings", h.saveSettings)
	})
}

// requireJSON rejects state-changing requests that are not JSON. Browsers must preflight
// JSON requests, so other websites cannot trigger these actions past the CORS policy.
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
	switch {
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrBusy):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func decode(w http.ResponseWriter, r *http.Request, out any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(out); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json payload: "+err.Error())
		return false
	}
	return true
}

func (h *Handler) status(w http.ResponseWriter, r *http.Request) {
	counts, err := h.store.CountJobs(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	profile, err := h.profile.Get(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"activity":   h.service.Status(r.Context()),
		"counts":     counts,
		"has_resume": strings.TrimSpace(profile.ResumeText) != "",
	})
}

func (h *Handler) cancel(w http.ResponseWriter, r *http.Request) {
	if err := h.service.Cancel(r.Context()); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (h *Handler) listSearches(w http.ResponseWriter, r *http.Request) {
	list, err := h.store.ListSearches(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (h *Handler) saveSearch(w http.ResponseWriter, r *http.Request) {
	var s Search
	if !decode(w, r, &s) {
		return
	}
	s.ID = chi.URLParam(r, "id")
	if errs := s.Normalize(); len(errs) > 0 {
		msgs := []string{}
		for field, m := range errs {
			msgs = append(msgs, field+": "+m)
		}
		slices.Sort(msgs)
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": strings.Join(msgs, "; "), "fields": errs})
		return
	}
	saved, err := h.store.SaveSearch(r.Context(), &s)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (h *Handler) deleteSearch(w http.ResponseWriter, r *http.Request) {
	if err := h.store.DeleteSearch(r.Context(), chi.URLParam(r, "id")); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (h *Handler) runSearch(w http.ResponseWriter, r *http.Request) {
	if err := h.service.RunSearch(r.Context(), chi.URLParam(r, "id")); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"started": true})
}

func (h *Handler) listJobs(w http.ResponseWriter, r *http.Request) {
	jobs, err := h.store.ListJobs(r.Context(), r.URL.Query().Get("status"), 500)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, jobs)
}

func (h *Handler) setJobStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs    []string `json:"ids"`
		Status string   `json:"status"`
	}
	if !decode(w, r, &in) {
		return
	}
	// "new" sends a job back for scoring.
	if !slices.Contains([]string{StatusQueued, StatusSkipped, StatusShortlisted, StatusNew}, in.Status) {
		writeError(w, http.StatusUnprocessableEntity, "unsupported status")
		return
	}
	if len(in.IDs) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "no jobs selected")
		return
	}
	n, err := h.store.SetJobStatus(r.Context(), in.IDs, in.Status)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"updated": n})
}

func (h *Handler) scoreJobs(w http.ResponseWriter, r *http.Request) {
	if err := h.service.ScoreUnscored(); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"started": true})
}

func (h *Handler) listAnswers(w http.ResponseWriter, r *http.Request) {
	stored, err := h.store.ListAnswers(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, MergeAnswers(stored))
}

type answerInput struct {
	Key   string `json:"key"`
	Label string `json:"label"` // only used to create a custom question
	Value string `json:"value"`
}

// resolveAnswer validates one input and fills in its key and label.
func resolveAnswer(in answerInput) (Answer, error) {
	value := strings.TrimSpace(in.Value)
	if len(value) > 5000 {
		return Answer{}, errors.New("answer is longer than 5000 characters")
	}
	if q, ok := catalogByKey(in.Key); ok {
		if q.Type == "select" && value != "" && !slices.Contains(q.Options, value) {
			return Answer{}, errors.New("unsupported option for: " + q.Label)
		}
		return Answer{Key: q.Key, Label: q.Label, Value: value}, nil
	}
	label := strings.TrimSpace(in.Label)
	key := in.Key
	if key == "" {
		key = CustomKey(label)
	}
	if !strings.HasPrefix(key, customPrefix) || len(key) > 100 || label == "" || len(label) > 300 {
		return Answer{}, errors.New("custom answers need a question label")
	}
	return Answer{Key: key, Label: label, Value: value}, nil
}

// saveAnswers confirms the given answers. An empty value deletes the answer.
func (h *Handler) saveAnswers(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Answers []answerInput `json:"answers"`
	}
	if !decode(w, r, &in) {
		return
	}
	resolved := make([]Answer, 0, len(in.Answers))
	for _, a := range in.Answers {
		ans, err := resolveAnswer(a)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		resolved = append(resolved, ans)
	}
	for _, a := range resolved {
		var err error
		if a.Value == "" {
			err = h.store.DeleteAnswer(r.Context(), a.Key)
		} else {
			err = h.store.SaveAnswer(r.Context(), a)
		}
		if err != nil {
			fail(w, err)
			return
		}
	}
	h.listAnswers(w, r)
}

func (h *Handler) suggestAnswers(w http.ResponseWriter, r *http.Request) {
	if err := h.service.SuggestAnswers(); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"started": true})
}

func (h *Handler) getSettings(w http.ResponseWriter, r *http.Request) {
	s, err := h.store.GetSettings(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

func (h *Handler) saveSettings(w http.ResponseWriter, r *http.Request) {
	s, err := h.store.GetSettings(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	if !decode(w, r, &s) {
		return
	}
	if err := s.Validate(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err := h.store.SaveSettings(r.Context(), s); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}
