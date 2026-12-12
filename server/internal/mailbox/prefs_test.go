package mailbox

import (
	"bufio"
	"context"
	"strings"
	"sync"
	"testing"

	"emailauto-server/internal/gmail"
)

func TestPlusAddress(t *testing.T) {
	cases := map[[2]string]string{
		{"me@gmail.com", "jobs"}:     "me+jobs@gmail.com",
		{"me+old@gmail.com", "jobs"}: "me+jobs@gmail.com",
		{"me@gmail.com", ""}:         "",
		{"broken", "jobs"}:           "",
	}
	for in, want := range cases {
		if got := PlusAddress(in[0], in[1]); got != want {
			t.Errorf("PlusAddress(%q, %q) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

func TestExtrasForSkipsOwnAddressAndDuplicates(t *testing.T) {
	e := extrasFor(Prefs{
		Cc:         []string{"boss@x.test", "me@gmail.com"},
		Bcc:        []string{"me@gmail.com", "log@x.test", "BOSS@x.test"},
		ReplyToTag: "jobs",
	}, Account{Email: "Me@gmail.com"})
	if len(e.Cc) != 1 || e.Cc[0] != "boss@x.test" || len(e.Bcc) != 1 || e.Bcc[0] != "log@x.test" || e.ReplyTo != "Me+jobs@gmail.com" {
		t.Fatalf("%+v", e)
	}
}

func TestSMTPSendWithBccAndReplyTo(t *testing.T) {
	var mu sync.Mutex
	var rcpts []string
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
		case "MAIL":
			return "250 ok\r\n"
		case "RCPT":
			mu.Lock()
			rcpts = append(rcpts, line)
			mu.Unlock()
			return "250 ok\r\n"
		default:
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
	box.extras = gmail.Extras{Cc: []string{"cc@x.test"}, Bcc: []string{"copy@x.test", "hr@corp.test"}, ReplyTo: "me+jobs@gmail.test"}
	if _, _, err := box.SendMail(context.Background(), "hr@corp.test", "Hi", "Body", nil, "", "", ""); err != nil {
		t.Fatal(err)
	}
	msg := <-received
	if !strings.Contains(msg, "Reply-To: me+jobs@gmail.test") || !strings.Contains(msg, "Cc: cc@x.test") {
		t.Fatalf("missing Reply-To or Cc:\n%s", msg)
	}
	if strings.Contains(strings.ToLower(msg), "bcc:") || strings.Contains(msg, "copy@x.test") {
		t.Fatalf("BCC leaked into the message:\n%s", msg)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(rcpts) != 3 || !strings.Contains(rcpts[0], "hr@corp.test") || !strings.Contains(rcpts[1], "cc@x.test") || !strings.Contains(rcpts[2], "copy@x.test") {
		t.Fatalf("recipients: %v", rcpts)
	}
}

func TestIMAPLabel(t *testing.T) {
	var mu sync.Mutex
	var cmds []string
	addr := fakeServer(t, "* OK ready\r\n", func(line string, _ *bufio.Reader) string {
		tag, cmd, _ := strings.Cut(line, " ")
		mu.Lock()
		cmds = append(cmds, cmd)
		mu.Unlock()
		var data string
		switch {
		case strings.HasPrefix(cmd, "LIST"):
			data = "* LIST (\\All \\HasNoChildren) \"/\" \"[Gmail]/All Mail\"\r\n"
		case strings.HasPrefix(cmd, "CREATE"):
			return tag + " NO [ALREADYEXISTS] exists\r\n"
		case strings.HasPrefix(cmd, "UID SEARCH"):
			data = "* SEARCH 7 9\r\n"
		case strings.Contains(cmd, "X-GM-MSGID X-GM-THRID"):
			data = "* 1 FETCH (X-GM-THRID 255 X-GM-MSGID 4096 UID 7)\r\n* 2 FETCH (X-GM-THRID 255 X-GM-MSGID 4097 UID 9)\r\n"
		}
		return data + tag + " OK done\r\n"
	})
	ctx := context.Background()
	c, err := dialIMAP(ctx, addr, "me@gmail.test", "pw", true)
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	refs, err := c.search(ctx, "newer_than:60d")
	if err != nil || len(refs) != 2 {
		t.Fatal(refs, err)
	}
	if err := c.label(ctx, []string{refs[0].ID, refs[1].ID, "unknown"}, "Job Hunt"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	joined := strings.Join(cmds, "\n")
	for _, want := range []string{`CREATE "Job Hunt"`, `SELECT "[Gmail]/All Mail"`, `UID STORE 7,9 +X-GM-LABELS.SILENT ("Job Hunt")`} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in:\n%s", want, joined)
		}
	}
}
