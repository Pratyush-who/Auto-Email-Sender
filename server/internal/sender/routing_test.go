package sender

import (
	"context"
	"errors"
	"strings"
	"testing"

	"emailauto-server/internal/model"
)

type routingStore struct{ *mockOutreachStore }

func (r routingStore) GetPendingOutreachToSend(context.Context, int) ([]model.Outreach, error) {
	return r.pending, nil
}

func (r routingStore) GetOutreachByID(_ context.Context, id string) (*model.Outreach, error) {
	for _, o := range r.pending {
		if o.ID == id {
			return &o, nil
		}
	}
	return nil, nil
}

type fakeRouter struct {
	routes map[string]*Route
	sentOn map[string]string
	failed []string
}

func (f *fakeRouter) Route(_ context.Context, o model.Outreach) (*Route, error) {
	if r, ok := f.routes[o.ID]; ok {
		return r, nil
	}
	return nil, ErrAccountNotChosen
}
func (f *fakeRouter) Sent(_ context.Context, id string, r *Route, _ string) error {
	f.sentOn[id] = r.AccountID
	return nil
}
func (f *fakeRouter) Failed(_ context.Context, id, _ string) { f.failed = append(f.failed, id) }

func queued(id string) model.Outreach {
	return model.Outreach{ID: id, ContactEmail: id + "@x.test", Status: model.OutreachStatusQueued, Kind: model.OutreachKindInitial}
}

func newRoutingSender(store routingStore, router AccountRouter) *Sender {
	settings := model.DefaultSettings()
	settings.DailyCap = 5
	return NewSender(store, &mockProfileStore{}, &mockSettingsStore{settings: &settings}, nil, nil).WithRouter(router)
}

func TestSendByIDUsesTheChosenEmailAndAccount(t *testing.T) {
	store := routingStore{newMockOutreachStore()}
	store.pending = []model.Outreach{queued("old"), queued("chosen")}
	store.sentTodayCount = 100 // the global count no longer limits routed sends
	mailer := &mockEmailSender{}
	router := &fakeRouter{routes: map[string]*Route{"chosen": {AccountID: "a2", Mailer: mailer}}, sentOn: map[string]string{}}

	res, err := newRoutingSender(store, router).SendByID(context.Background(), "chosen")
	if err != nil || !res.Sent || mailer.sentTo != "chosen@x.test" || router.sentOn["chosen"] != "a2" {
		t.Fatalf("%+v %v %v", res, err, router.sentOn)
	}
}

func TestSendNextSkipsBlockedEmailsAndRespectsPerAccountCap(t *testing.T) {
	store := routingStore{newMockOutreachStore()}
	store.pending = []model.Outreach{queued("unassigned"), queued("capped"), queued("ready")}
	mailer := &mockEmailSender{}
	router := &fakeRouter{sentOn: map[string]string{}, routes: map[string]*Route{
		"capped": {AccountID: "a1", SentToday: 5, Mailer: mailer},
		"ready":  {AccountID: "a2", SentToday: 4, Mailer: mailer},
	}}
	res, err := newRoutingSender(store, router).SendByID(context.Background(), "capped")
	if err != nil || res.Sent || !strings.Contains(res.Reason, "daily send cap") {
		t.Fatalf("cap not enforced: %+v %v", res, err)
	}
	s := newRoutingSender(store, router)
	res, err = s.dispatch(context.Background(), "", true)
	if err != nil || !res.Sent || res.OutreachID != "ready" {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestOneAccountFailureDoesNotPauseTheSender(t *testing.T) {
	for _, message := range []string{"gmail API send failed (401)", "smtp send failed: 550 5.4.5 Daily user sending limit exceeded"} {
		store := routingStore{newMockOutreachStore()}
		store.pending = []model.Outreach{queued("one")}
		router := &fakeRouter{sentOn: map[string]string{}, routes: map[string]*Route{
			"one": {AccountID: "a1", Mailer: &mockEmailSender{err: errors.New(message)}},
		}}
		s := newRoutingSender(store, router)
		res, err := s.SendByID(context.Background(), "one")
		status, _ := s.GetStatus(context.Background())
		if err != nil || res.Sent || status.State != SenderStatusIdle || len(router.failed) != 1 ||
			store.statusUpdates["one"] != model.OutreachStatusQueued || len(store.invalidContacts) != 0 {
			t.Fatalf("%s: %+v %v %+v", message, res, err, store.statusUpdates)
		}
	}
}
