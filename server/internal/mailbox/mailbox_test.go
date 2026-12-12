package mailbox

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"testing"
	"time"

	"emailauto-server/internal/gmail"
	"emailauto-server/internal/model"
	"emailauto-server/internal/sender"
)

func raw(headers, body string) []byte {
	return []byte(strings.ReplaceAll(headers+"\n\n"+body, "\n", "\r\n"))
}

func TestParseDecodesMultipartAndHeaders(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte("Thanks, let's talk."))
	msg := raw(`From: =?utf-8?q?Jos=C3=A9?= <Jose@Corp.test>
Subject: Re: Flutter role
Message-ID: <r1@corp.test>
In-Reply-To: <orig@me.test>
Content-Type: multipart/alternative; boundary="b"`, `--b
Content-Type: text/plain; charset=utf-8
Content-Transfer-Encoding: base64

`+encoded+`
--b
Content-Type: text/html

<p>Thanks</p>
--b--`)
	p, err := Parse(msg)
	if err != nil {
		t.Fatal(err)
	}
	if p.FromAddr != "jose@corp.test" || !strings.HasPrefix(p.From, "José") || p.Body != "Thanks, let's talk." ||
		p.RFCMessageID != "<r1@corp.test>" || len(p.References) != 1 {
		t.Fatalf("unexpected parse: %+v", p)
	}

	html, err := Parse(raw("From: a@b.test\nContent-Type: text/html", "<style>x{}</style><p>Hi &amp; bye</p>"))
	if err != nil || html.Body != "Hi & bye" {
		t.Fatalf("html fallback: %q %v", html.Body, err)
	}
}

func TestClassify(t *testing.T) {
	tests := []struct{ name, headers, body, want string }{
		{"person", "From: hr@corp.test\nSubject: Re: role", "yes", KindReply},
		{"person quoting bounce words", "From: hr@corp.test\nSubject: Re: role", "address not found in our system", KindReply},
		{"name containing bounce", "From: Bounce Studio <hi@bounce.test>\nSubject: Hello", "hi", KindReply},
		{"own", "From: Me <ME@gmail.test>\nSubject: Re: role", "x", KindSent},
		{"bounce", "From: Mail Delivery Subsystem <mailer-daemon@googlemail.com>\nSubject: Delivery Status Notification (Failure)", "x", KindBounce},
		{"delay", "From: mailer-daemon@googlemail.com\nSubject: Delivery Status Notification (Delay)", "x", KindAuto},
		{"auto header", "From: hr@corp.test\nSubject: Received\nAuto-Submitted: auto-replied", "x", KindAuto},
		{"out of office", "From: hr@corp.test\nSubject: Out of Office: away", "x", KindAuto},
	}
	for _, tc := range tests {
		p, err := Parse(raw(tc.headers, tc.body))
		if err != nil {
			t.Fatal(err)
		}
		if got := Classify(p, "me@gmail.test"); got != tc.want {
			t.Errorf("%s: got %s want %s", tc.name, got, tc.want)
		}
	}
}

func TestMatcher(t *testing.T) {
	sent := time.Unix(1000, 0)
	m := NewMatcher([]SentRef{
		{OutreachID: "first", ContactEmail: "hr@corp.test", ThreadID: "t1", SentAt: sent},
		{OutreachID: "followup", ContactEmail: "hr@corp.test", ThreadID: "t1", SentAt: sent},
		{OutreachID: "smtp", ContactEmail: "x@other.test", RFCMessageID: "<abc@me.test>", SentAt: sent},
	})
	check := func(name, want string, p *Parsed, thread, kind string, at int64) {
		t.Helper()
		got, ok := m.Match(p, thread, kind, at)
		if (want == "") == ok || got.OutreachID != want {
			t.Errorf("%s: got %q ok=%v want %q", name, got.OutreachID, ok, want)
		}
	}
	check("thread", "first", &Parsed{FromAddr: "someone@corp.test"}, "t1", KindReply, 2000)
	check("references", "smtp", &Parsed{References: []string{"<abc@me.test>"}}, "zz", KindReply, 2000)
	check("sender", "smtp", &Parsed{FromAddr: "x@other.test"}, "zz", KindReply, 2000)
	check("older mail", "", &Parsed{FromAddr: "x@other.test"}, "zz", KindReply, 10)
	check("stranger", "", &Parsed{FromAddr: "news@spam.test"}, "zz", KindReply, 2000)
	check("bounce by recipient", "smtp", &Parsed{FailedRecipients: "x@other.test"}, "zz", KindBounce, 2000)
	check("unrelated bounce", "", &Parsed{FromAddr: "mailer-daemon@googlemail.com"}, "zz", KindBounce, 2000)
}

func TestReplyTarget(t *testing.T) {
	thread := []StoredMessage{
		{Kind: KindSent, To: "hr@corp.test", Subject: "Role", ThreadID: "t1", OutreachID: "o1"},
		{Kind: KindReply, From: "HR <hr@corp.test>", ReplyTo: "Jobs <jobs@corp.test>", Subject: "Re: Role", RFCMessageID: "<r@c>", ThreadID: "t1", OutreachID: "o1"},
		{Kind: KindSent, To: "jobs@corp.test", Subject: "Re: Role", ThreadID: "t1", OutreachID: "o1"},
	}
	to, subject, inReplyTo, threadID, outreachID, err := ReplyTarget(thread)
	if err != nil || to != "jobs@corp.test" || subject != "Re: Role" || inReplyTo != "<r@c>" || threadID != "t1" || outreachID != "o1" {
		t.Fatalf("unexpected: %q %q %q %q %q %v", to, subject, inReplyTo, threadID, outreachID, err)
	}
	to, subject, _, _, _, err = ReplyTarget(thread[:1])
	if err != nil || to != "hr@corp.test" || subject != "Re: Role" {
		t.Fatalf("unanswered thread: %q %q %v", to, subject, err)
	}
}

func TestBuildMessageRejectsHeaderInjection(t *testing.T) {
	if _, _, _, err := buildMessage("me@gmail.test", "a@b.test", "Hi\r\nBcc: x@y.test", "b", nil, "", "", gmail.Extras{}); err == nil {
		t.Fatal("expected subject injection to fail")
	}
	if _, _, _, err := buildMessage("me@gmail.test", "a@b.test\r\nBcc: x@y.test", "Hi", "b", nil, "", "", gmail.Extras{}); err == nil {
		t.Fatal("expected recipient injection to fail")
	}
	out, to, id, err := buildMessage("me@gmail.test", "<a@b.test>", "Héllo", "body", nil, "<p@x>", "<p@x>", gmail.Extras{})
	if err != nil || to != "a@b.test" || !strings.HasSuffix(id, "@gmail.test>") {
		t.Fatal(to, id, err)
	}
	p, err := Parse(out)
	if err != nil || p.Subject != "Héllo" || p.RFCMessageID != id || p.FromAddr != "me@gmail.test" || p.Body != "body" {
		t.Fatalf("%+v %v", p, err)
	}
}

// fakeServer answers one line-based connection with the handler's replies.
func fakeServer(t *testing.T, greeting string, handle func(line string, r *bufio.Reader) string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				fmt.Fprint(conn, greeting)
				r := bufio.NewReader(conn)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					fmt.Fprint(conn, handle(strings.TrimRight(line, "\r\n"), r))
				}
			}()
		}
	}()
	return l.Addr().String()
}

func TestIMAPSearchAndFetch(t *testing.T) {
	message := string(raw("From: hr@corp.test\nSubject: Re: Role", "hello"))
	addr := fakeServer(t, "* OK ready\r\n", func(line string, _ *bufio.Reader) string {
		tag, cmd, _ := strings.Cut(line, " ")
		var data string
		switch {
		case strings.HasPrefix(cmd, "LOGIN"):
			if !strings.Contains(cmd, `"goodpassword"`) {
				return tag + " NO bad credentials\r\n"
			}
		case strings.HasPrefix(cmd, "LIST"):
			data = "* LIST (\\HasNoChildren) \"/\" \"INBOX\"\r\n* LIST (\\All \\HasNoChildren) \"/\" \"[Gmail]/All Mail\"\r\n"
		case strings.HasPrefix(cmd, "UID SEARCH"):
			data = "* SEARCH 7\r\n"
		case strings.Contains(cmd, "X-GM-MSGID X-GM-THRID"):
			data = "* 1 FETCH (X-GM-THRID 255 X-GM-MSGID 4096 UID 7)\r\n"
		case strings.Contains(cmd, "BODY.PEEK"):
			data = fmt.Sprintf("* 1 FETCH (X-GM-THRID 255 UID 7 INTERNALDATE \"01-Dec-2026 10:00:00 +0000\" BODY[]<0> {%d}\r\n%s)\r\n", len(message), message)
		}
		return data + tag + " OK done\r\n"
	})

	ctx := context.Background()
	if _, err := dialIMAP(ctx, addr, "me@gmail.test", "wrong", true); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected sign-in error, got %v", err)
	}
	c, err := dialIMAP(ctx, addr, "me@gmail.test", "goodpassword", true)
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	refs, err := c.search(ctx, `newer_than:60d from:"x"`)
	if err != nil || len(refs) != 1 || refs[0].ID != "1000" || refs[0].ThreadID != "ff" {
		t.Fatalf("%v %v", refs, err)
	}
	got, err := c.get(ctx, refs[0].ID)
	if err != nil || string(got.Raw) != message || got.ThreadID != "ff" || got.ReceivedAt.Day() != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestSMTPSend(t *testing.T) {
	received := make(chan string, 1)
	addr := fakeServer(t, "220 ready\r\n", func(line string, r *bufio.Reader) string {
		switch verb := strings.ToUpper(strings.SplitN(line, " ", 2)[0]); verb {
		case "EHLO":
			return "250-localhost\r\n250 AUTH PLAIN\r\n"
		case "AUTH":
			return "235 ok\r\n"
		case "DATA":
			return "354 go\r\n"
		case "QUIT":
			return "221 bye\r\n"
		case "MAIL", "RCPT":
			return "250 ok\r\n"
		default:
			// First line of the message body: read until the terminating dot.
			body := line + "\n"
			for {
				l, err := r.ReadString('\n')
				if err != nil || strings.TrimRight(l, "\r\n") == "." {
					break
				}
				body += l
			}
			received <- body
			return "250 queued\r\n"
		}
	})
	box := newAppMailbox("me@gmail.test", "abcdefghijklmnop")
	box.smtpAddr, box.insecure = strings.Replace(addr, "127.0.0.1", "localhost", 1), true
	id, thread, err := box.SendMail(context.Background(), "hr@corp.test", "Hi", "Body text", []gmail.Attachment{{Filename: "r.pdf", ContentType: "application/pdf", Content: []byte("%PDF")}}, "", "", "")
	if err != nil || thread != "" || !strings.HasPrefix(id, "<") {
		t.Fatal(id, thread, err)
	}
	msg := <-received
	if !strings.Contains(msg, "To: hr@corp.test") || !strings.Contains(msg, "Message-ID: "+id) || !strings.Contains(msg, `filename="r.pdf"`) {
		t.Fatalf("unexpected message:\n%s", msg)
	}
}

type fakeStore struct {
	Store
	accounts []Account
	refs     []SentRef
	known    map[string]bool
	recorded []StoredMessage
	states   map[string]string
	assigned string
	parent   *SentRef
	threads  map[string]string
}

func (f *fakeStore) ListAccounts(context.Context) ([]Account, error) { return f.accounts, nil }
func (f *fakeStore) GetAccount(_ context.Context, id string) (*Account, error) {
	for _, a := range f.accounts {
		if a.ID == id {
			return &a, nil
		}
	}
	return nil, ErrNotFound
}
func (f *fakeStore) SentRefs(context.Context, string, int) ([]SentRef, error) { return f.refs, nil }
func (f *fakeStore) KnownMessages(context.Context, string) (map[string]bool, error) {
	return f.known, nil
}
func (f *fakeStore) RecordMessage(_ context.Context, m StoredMessage) (bool, error) {
	f.recorded = append(f.recorded, m)
	return true, nil
}
func (f *fakeStore) SetAccountState(_ context.Context, id, status, _ string, _ bool) error {
	f.states[id] = status
	return nil
}
func (f *fakeStore) SetThread(_ context.Context, outreachID, _, threadID string) error {
	f.threads[outreachID] = threadID
	return nil
}
func (f *fakeStore) OutreachAccount(context.Context, string) (string, *SentRef, error) {
	return f.assigned, f.parent, nil
}

type fakeBox struct {
	results  map[string][]gmail.MessageRef // keyed by a fragment of the query
	messages map[string]*gmail.RawMessage
}

func (f *fakeBox) Search(_ context.Context, q string) ([]gmail.MessageRef, error) {
	for fragment, refs := range f.results {
		if fragment != "" && strings.Contains(q, fragment) {
			return refs, nil
		}
	}
	if q == "newer_than:60d" {
		return f.results[""], nil
	}
	return nil, nil
}
func (f *fakeBox) Get(_ context.Context, id string) (*gmail.RawMessage, error) {
	if m, ok := f.messages[id]; ok {
		return m, nil
	}
	return nil, errors.New("missing")
}
func (f *fakeBox) SendMail(context.Context, string, string, string, []gmail.Attachment, string, string, string) (string, string, error) {
	return "", "", nil
}
func (f *fakeBox) Close() error { return nil }

func TestSyncRecordsRepliesBouncesAndKeepsGoingPerAccount(t *testing.T) {
	now := time.Now()
	store := &fakeStore{
		accounts: []Account{{ID: "a1", Email: "me@gmail.test"}, {ID: "a2", Email: "broken@gmail.test"}, {ID: "a3", Email: "gone@gmail.test", Status: AccountDisconnected}},
		refs: []SentRef{
			{OutreachID: "o1", ContactEmail: "hr@corp.test", ThreadID: "t1", MessageID: "s1", SentAt: now.Add(-time.Hour)},
			{OutreachID: "o2", ContactEmail: "bad@dead.test", RFCMessageID: "<smtp@gmail.test>", SentAt: now.Add(-time.Hour)},
		},
		known:   map[string]bool{"s1": true},
		states:  map[string]string{},
		threads: map[string]string{},
	}
	box := &fakeBox{
		results: map[string][]gmail.MessageRef{
			"":                    {{ID: "s1", ThreadID: "t1"}, {ID: "r1", ThreadID: "t1"}, {ID: "noise", ThreadID: "zz"}},
			"rfc822msgid:smtp@":   {{ID: "s2", ThreadID: "t2"}},
			"from:(mailer-daemon": {{ID: "b1", ThreadID: "t2"}},
		},
		messages: map[string]*gmail.RawMessage{
			"r1": {ID: "r1", ThreadID: "t1", ReceivedAt: now, Raw: raw("From: hr@corp.test\nSubject: Re: Role\nMessage-ID: <r1@c>", "Selected! Please pay the registration fee of Rs 999.")},
			"b1": {ID: "b1", ThreadID: "t2", ReceivedAt: now, Raw: raw("From: mailer-daemon@googlemail.com\nSubject: Delivery Status Notification (Failure)", "bad@dead.test")},
		},
	}
	m := NewManager(store, Config{})
	m.open = func(_ context.Context, a Account) (Mailbox, error) {
		if a.ID == "a2" {
			return nil, errors.New("google refresh token failed: invalid_grant")
		}
		return box, nil
	}

	report, err := m.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if report.Accounts != 2 || report.Replies != 1 || report.Bounces != 1 || len(report.Errors) != 1 {
		t.Fatalf("unexpected report: %+v", report)
	}
	if store.states["a1"] != AccountActive || store.states["a2"] != AccountError || store.threads["o2"] != "t2" {
		t.Fatalf("unexpected state: %v %v", store.states, store.threads)
	}
	if len(store.recorded) != 2 || store.recorded[0].OutreachID != "o1" || store.recorded[1].OutreachID != "o2" {
		t.Fatalf("unexpected messages: %+v", store.recorded)
	}
	if !strings.Contains(store.recorded[0].Warning, "fee") || store.recorded[1].Warning != "" {
		t.Fatalf("fee request in the reply should be flagged: %q / %q", store.recorded[0].Warning, store.recorded[1].Warning)
	}
}

func TestRouteRequiresAChoiceWithSeveralAccounts(t *testing.T) {
	store := &fakeStore{accounts: []Account{{ID: "a1"}, {ID: "a2"}}}
	m := NewManager(store, Config{})
	m.open = func(context.Context, Account) (Mailbox, error) { return &fakeBox{}, nil }
	ctx := context.Background()

	if _, err := m.Route(ctx, model.Outreach{ID: "o"}); !errors.Is(err, sender.ErrAccountNotChosen) {
		t.Fatalf("expected a choice to be required, got %v", err)
	}
	store.assigned = "a2"
	store.parent = &SentRef{ThreadID: "t9", RFCMessageID: "<p@x>"}
	route, err := m.Route(ctx, model.Outreach{ID: "o"})
	if err != nil || route.AccountID != "a2" || route.ThreadID != "t9" || route.InReplyTo != "<p@x>" {
		t.Fatalf("%+v %v", route, err)
	}
	store.assigned, store.parent, store.accounts = "", nil, store.accounts[:1]
	if route, err = m.Route(ctx, model.Outreach{ID: "o"}); err != nil || route.AccountID != "a1" {
		t.Fatalf("single account should be used: %+v %v", route, err)
	}
}

func TestOAuthStateIsSingleUseAndRequiresBothSecrets(t *testing.T) {
	m := NewManager(&fakeStore{}, Config{ClientID: "env-id", ClientSecret: "env-secret", RedirectURL: "http://localhost/cb"})
	if _, err := m.StartOAuth("only-id", ""); err == nil {
		t.Fatal("expected error")
	}
	u, err := m.StartOAuth("custom-id", "custom-secret")
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := url.Parse(u)
	if parsed.Query().Get("client_id") != "custom-id" || strings.Contains(u, "custom-secret") || parsed.Query().Get("prompt") != "consent select_account" {
		t.Fatalf("unexpected url %s", u)
	}
	if _, err := m.FinishOAuth(context.Background(), "forged", "code"); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("forged state must be rejected: %v", err)
	}
}

func TestStatsRates(t *testing.T) {
	s := Stats{EmailsSent: 50, Contacted: 40, Bounced: 8, Replied: 4, AutoOnly: 2}
	s.finish()
	if s.ReplyRate != 12.5 || s.ReplyPerEmail != 8 || s.Awaiting != 26 {
		t.Fatalf("%+v", s)
	}
}
