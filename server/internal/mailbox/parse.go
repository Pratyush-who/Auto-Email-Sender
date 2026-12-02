package mailbox

import (
	"bytes"
	"encoding/base64"
	"html"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"regexp"
	"strings"
)

const maxBodyRunes = 20000

// Parsed is the readable content of a raw message.
type Parsed struct {
	From, ReplyTo, To, Subject, Body string
	FromAddr                         string // lowercase address only
	RFCMessageID                     string
	References                       []string // In-Reply-To and References IDs
	FailedRecipients                 string
	AutoHeader                       bool
}

var (
	msgIDRe = regexp.MustCompile(`<[^<>\s]+>`)
	tagRe   = regexp.MustCompile(`(?is)<(script|style|head)[^>]*>.*?</(script|style|head)>|<[^>]+>`)
	blankRe = regexp.MustCompile(`\n\s*\n\s*\n+`)
)

func clean(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "�"), "\x00", "")
}

func decodeHeader(s string) string {
	out, err := (&mime.WordDecoder{}).DecodeHeader(s)
	if err != nil {
		out = s
	}
	return clean(out)
}

func address(header string) string {
	if a, err := mail.ParseAddress(header); err == nil {
		return strings.ToLower(a.Address)
	}
	if start := strings.LastIndex(header, "<"); start >= 0 {
		if end := strings.Index(header[start:], ">"); end > 0 {
			return strings.ToLower(header[start+1 : start+end])
		}
	}
	return strings.ToLower(strings.TrimSpace(header))
}

func decodeBody(r io.Reader, encoding string) string {
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "base64":
		r = base64.NewDecoder(base64.StdEncoding, r)
	case "quoted-printable":
		r = quotedprintable.NewReader(r)
	}
	b, _ := io.ReadAll(io.LimitReader(r, 1<<20)) // keep whatever decodes cleanly
	return string(b)
}

// textParts returns the first plain text and HTML parts of a message.
func textParts(contentType, encoding string, body io.Reader, depth int) (plain, htmlText string) {
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		mediaType = "text/plain"
	}
	if strings.HasPrefix(mediaType, "multipart/") && depth < 6 {
		reader := multipart.NewReader(body, params["boundary"])
		for {
			part, err := reader.NextRawPart()
			if err != nil {
				return plain, htmlText
			}
			if strings.HasPrefix(strings.ToLower(part.Header.Get("Content-Disposition")), "attachment") {
				continue
			}
			p, h := textParts(part.Header.Get("Content-Type"), part.Header.Get("Content-Transfer-Encoding"), part, depth+1)
			if plain == "" {
				plain = p
			}
			if htmlText == "" {
				htmlText = h
			}
		}
	}
	switch mediaType {
	case "text/plain":
		return decodeBody(body, encoding), ""
	case "text/html":
		return "", decodeBody(body, encoding)
	}
	return "", ""
}

// Parse reads a raw RFC 2822 message.
func Parse(raw []byte) (*Parsed, error) {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	h := msg.Header
	p := &Parsed{
		From:             decodeHeader(h.Get("From")),
		ReplyTo:          decodeHeader(h.Get("Reply-To")),
		To:               decodeHeader(h.Get("To")),
		Subject:          decodeHeader(h.Get("Subject")),
		FailedRecipients: strings.ToLower(clean(h.Get("X-Failed-Recipients"))),
		RFCMessageID:     msgIDRe.FindString(h.Get("Message-ID")),
		References:       msgIDRe.FindAllString(h.Get("In-Reply-To")+" "+h.Get("References"), -1),
	}
	p.FromAddr = address(h.Get("From"))

	auto := strings.ToLower(strings.TrimSpace(h.Get("Auto-Submitted")))
	precedence := strings.ToLower(strings.TrimSpace(h.Get("Precedence")))
	p.AutoHeader = (auto != "" && auto != "no") || h.Get("X-Autoreply") != "" || h.Get("X-Autorespond") != "" ||
		precedence == "auto_reply" || precedence == "auto-reply"

	plain, htmlText := textParts(h.Get("Content-Type"), h.Get("Content-Transfer-Encoding"), msg.Body, 0)
	if strings.TrimSpace(plain) == "" && htmlText != "" {
		spaced := strings.NewReplacer("<br>", "\n", "<br/>", "\n", "<br />", "\n", "</p>", "\n", "</div>", "\n").Replace(htmlText)
		plain = html.UnescapeString(tagRe.ReplaceAllString(spaced, ""))
	}
	plain = strings.ReplaceAll(clean(plain), "\r\n", "\n")
	plain = strings.TrimSpace(blankRe.ReplaceAllString(plain, "\n\n"))
	if r := []rune(plain); len(r) > maxBodyRunes {
		plain = string(r[:maxBodyRunes])
	}
	p.Body = plain
	return p, nil
}

func isDaemon(p *Parsed) bool {
	from := strings.ToLower(p.From)
	return strings.HasPrefix(p.FromAddr, "mailer-daemon@") || strings.HasPrefix(p.FromAddr, "postmaster@") ||
		strings.Contains(from, "mail delivery subsystem")
}

// Classify decides what kind of message was received by the account.
func Classify(p *Parsed, accountEmail string) string {
	if strings.EqualFold(p.FromAddr, accountEmail) {
		return KindSent
	}
	subject := strings.ToLower(p.Subject)
	if isDaemon(p) {
		// A delay notice means Gmail is still trying, so it is not a failure yet.
		if strings.Contains(subject, "delay") {
			return KindAuto
		}
		return KindBounce
	}
	if p.AutoHeader {
		return KindAuto
	}
	for _, marker := range []string{"out of office", "automatic reply", "auto-reply", "autoreply", "auto reply", "auto:"} {
		if strings.HasPrefix(subject, marker) {
			return KindAuto
		}
	}
	return KindReply
}

// Matcher links incoming mail to the email it answers.
type Matcher struct {
	byThread map[string]SentRef
	byRFC    map[string]SentRef
	byEmail  map[string]SentRef
}

// NewMatcher indexes sent mail. refs must be ordered oldest first.
func NewMatcher(refs []SentRef) *Matcher {
	m := &Matcher{byThread: map[string]SentRef{}, byRFC: map[string]SentRef{}, byEmail: map[string]SentRef{}}
	for _, r := range refs {
		if _, ok := m.byThread[r.ThreadID]; !ok && r.ThreadID != "" {
			m.byThread[r.ThreadID] = r // the first email of a thread owns it
		}
		if r.RFCMessageID != "" {
			m.byRFC[r.RFCMessageID] = r
		}
		if r.ContactEmail != "" {
			m.byEmail[strings.ToLower(r.ContactEmail)] = r // latest email to the address
		}
	}
	return m
}

// Match finds the sent email a message relates to.
func (m *Matcher) Match(p *Parsed, threadID, kind string, receivedAtUnix int64) (SentRef, bool) {
	if r, ok := m.byThread[threadID]; ok {
		return r, true
	}
	for _, id := range p.References {
		if r, ok := m.byRFC[id]; ok {
			return r, true
		}
	}
	if kind == KindBounce {
		for email, r := range m.byEmail {
			if strings.Contains(p.FailedRecipients, email) || strings.Contains(strings.ToLower(p.Body), email) {
				return r, true
			}
		}
		return SentRef{}, false
	}
	// A fresh email from the contact, sent after we wrote to them.
	if r, ok := m.byEmail[p.FromAddr]; ok && receivedAtUnix >= r.SentAt.Unix() {
		return r, true
	}
	return SentRef{}, false
}
