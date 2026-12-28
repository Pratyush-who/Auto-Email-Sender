package mailbox

// A small IMAP client covering only what reply tracking needs, using Gmail's search extensions
// (X-GM-RAW, X-GM-MSGID, X-GM-THRID). Messages are read with BODY.PEEK, so nothing is marked read.

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"emailauto-server/internal/gmail"
)

const (
	maxLiteral     = 2 << 20
	maxMessageSize = 200000
	fetchChunk     = 200
)

var (
	literalRe = regexp.MustCompile(`\{(\d+)\}$`)
	uidRe     = regexp.MustCompile(`\bUID (\d+)`)
	msgNumRe  = regexp.MustCompile(`\bX-GM-MSGID (\d+)`)
	thrNumRe  = regexp.MustCompile(`\bX-GM-THRID (\d+)`)
	dateRe    = regexp.MustCompile(`\bINTERNALDATE "([^"]+)"`)
	listRe    = regexp.MustCompile(`(?i)^\* LIST \(([^)]*)\) (?:"[^"]*"|NIL) (.+)$`)
)

type location struct{ folder, uid string }

type imapClient struct {
	conn     net.Conn
	r        *bufio.Reader
	tag      int
	folders  []string // All Mail and, when present, Spam (already quoted)
	selected string
	found    map[string]location
}

// response is one untagged line with any literal data it carried.
type response struct {
	text     string
	literals [][]byte
}

func quote(s string) (string, error) {
	if strings.ContainsAny(s, "\r\n\x00") {
		return "", errors.New("value must not contain line breaks")
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`, nil
}

func dialIMAP(ctx context.Context, addr, user, password string, insecure bool) (*imapClient, error) {
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	var conn net.Conn
	var err error
	if insecure {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	} else {
		host, _, _ := net.SplitHostPort(addr)
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}}).DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, fmt.Errorf("could not reach the IMAP server: %w", err)
	}
	c := &imapClient{conn: conn, r: bufio.NewReader(conn), found: map[string]location{}}
	if err := c.login(ctx, user, password); err != nil {
		conn.Close()
		return nil, err
	}
	return c, nil
}

func (c *imapClient) deadline(ctx context.Context) {
	d := time.Now().Add(45 * time.Second)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(d) {
		d = ctxDeadline
	}
	_ = c.conn.SetDeadline(d)
}

func (c *imapClient) readResponse() (response, error) {
	var res response
	for {
		line, err := c.r.ReadString('\n')
		if err != nil {
			return res, fmt.Errorf("imap connection error: %w", err)
		}
		line = strings.TrimRight(line, "\r\n")
		m := literalRe.FindStringSubmatch(line)
		if m == nil {
			res.text += line
			return res, nil
		}
		size, err := strconv.Atoi(m[1])
		if err != nil || size > maxLiteral {
			return res, errors.New("imap literal is too large")
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(c.r, data); err != nil {
			return res, fmt.Errorf("imap connection error: %w", err)
		}
		res.literals = append(res.literals, data)
		res.text += strings.TrimSuffix(line, m[0])
	}
}

func (c *imapClient) command(ctx context.Context, format string, args ...any) ([]response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.deadline(ctx)
	c.tag++
	tag := fmt.Sprintf("a%d", c.tag)
	if _, err := fmt.Fprintf(c.conn, tag+" "+format+"\r\n", args...); err != nil {
		return nil, fmt.Errorf("imap connection error: %w", err)
	}
	var out []response
	for {
		res, err := c.readResponse()
		if err != nil {
			return nil, err
		}
		if status, ok := strings.CutPrefix(res.text, tag+" "); ok {
			if !strings.HasPrefix(strings.ToUpper(status), "OK") {
				return nil, fmt.Errorf("imap command failed: %s", status)
			}
			return out, nil
		}
		out = append(out, res)
	}
}

func (c *imapClient) login(ctx context.Context, user, password string) error {
	c.deadline(ctx)
	if _, err := c.readResponse(); err != nil { // greeting
		return err
	}
	u, err := quote(user)
	if err != nil {
		return err
	}
	p, err := quote(password)
	if err != nil {
		return err
	}
	if _, err := c.command(ctx, "LOGIN %s %s", u, p); err != nil {
		return fmt.Errorf("sign-in failed (401 unauthorized): check the address and app password, and that IMAP is enabled: %w", err)
	}
	// Folder names are localized, so find them by their special-use flags.
	list, err := c.command(ctx, `LIST "" "*"`)
	if err != nil {
		return err
	}
	var all, junk string
	for _, res := range list {
		m := listRe.FindStringSubmatch(res.text)
		if m == nil {
			continue
		}
		flags := strings.ToLower(m[1])
		if strings.Contains(flags, `\all`) {
			all = m[2]
		}
		if strings.Contains(flags, `\junk`) {
			junk = m[2]
		}
	}
	if all == "" {
		return errors.New("the All Mail folder is not visible over IMAP: enable it in Gmail settings (Labels, Show in IMAP)")
	}
	c.folders = []string{all}
	if junk != "" {
		c.folders = append(c.folders, junk)
	}
	return nil
}

// open selects a folder read-only.
func (c *imapClient) open(ctx context.Context, folder string) error {
	if c.selected == folder {
		return nil
	}
	if _, err := c.command(ctx, "EXAMINE %s", folder); err != nil {
		return err
	}
	c.selected = folder
	return nil
}

func hexID(decimal string) string {
	n, err := strconv.ParseUint(decimal, 10, 64)
	if err != nil {
		return ""
	}
	return strconv.FormatUint(n, 16)
}

func (c *imapClient) search(ctx context.Context, query string) ([]gmail.MessageRef, error) {
	q, err := quote(query)
	if err != nil {
		return nil, err
	}
	var out []gmail.MessageRef
	for _, folder := range c.folders {
		if err := c.open(ctx, folder); err != nil {
			return nil, err
		}
		results, err := c.command(ctx, "UID SEARCH X-GM-RAW %s", q)
		if err != nil {
			return nil, err
		}
		var uids []string
		for _, res := range results {
			if rest, ok := strings.CutPrefix(res.text, "* SEARCH"); ok {
				uids = append(uids, strings.Fields(rest)...)
			}
		}
		for start := 0; start < len(uids); start += fetchChunk {
			set := strings.Join(uids[start:min(start+fetchChunk, len(uids))], ",")
			rows, err := c.command(ctx, "UID FETCH %s (X-GM-MSGID X-GM-THRID)", set)
			if err != nil {
				return nil, err
			}
			for _, row := range rows {
				uid, id, thread := uidRe.FindStringSubmatch(row.text), msgNumRe.FindStringSubmatch(row.text), thrNumRe.FindStringSubmatch(row.text)
				if uid == nil || id == nil || thread == nil {
					continue
				}
				ref := gmail.MessageRef{ID: hexID(id[1]), ThreadID: hexID(thread[1])}
				c.found[ref.ID] = location{folder, uid[1]}
				out = append(out, ref)
			}
		}
	}
	return out, nil
}

func (c *imapClient) get(ctx context.Context, id string) (*gmail.RawMessage, error) {
	loc, ok := c.found[id]
	if !ok {
		n, err := strconv.ParseUint(id, 16, 64)
		if err != nil {
			return nil, ErrNotFound
		}
		for _, folder := range c.folders {
			if err := c.open(ctx, folder); err != nil {
				return nil, err
			}
			results, err := c.command(ctx, "UID SEARCH X-GM-MSGID %d", n)
			if err != nil {
				return nil, err
			}
			for _, res := range results {
				if rest, has := strings.CutPrefix(res.text, "* SEARCH"); has && len(strings.Fields(rest)) > 0 {
					loc, ok = location{folder, strings.Fields(rest)[0]}, true
				}
			}
			if ok {
				break
			}
		}
		if !ok {
			return nil, ErrNotFound
		}
		c.found[id] = loc
	}
	if err := c.open(ctx, loc.folder); err != nil {
		return nil, err
	}
	rows, err := c.command(ctx, "UID FETCH %s (X-GM-THRID INTERNALDATE BODY.PEEK[]<0.%d>)", loc.uid, maxMessageSize)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if len(row.literals) == 0 {
			continue
		}
		msg := &gmail.RawMessage{ID: id, Raw: row.literals[0]}
		if m := thrNumRe.FindStringSubmatch(row.text); m != nil {
			msg.ThreadID = hexID(m[1])
		}
		if m := dateRe.FindStringSubmatch(row.text); m != nil {
			if t, err := time.Parse("_2-Jan-2006 15:04:05 -0700", m[1]); err == nil {
				msg.ReceivedAt = t.UTC()
			}
		}
		return msg, nil
	}
	return nil, ErrNotFound
}

// label adds a Gmail label to messages whose location is known, creating the label if needed.
func (c *imapClient) label(ctx context.Context, ids []string, label string) error {
	q, err := quote(label)
	if err != nil {
		return err
	}
	byFolder := map[string][]string{}
	var folders []string
	for _, id := range ids {
		loc, ok := c.found[id]
		if !ok {
			continue
		}
		if _, seen := byFolder[loc.folder]; !seen {
			folders = append(folders, loc.folder)
		}
		byFolder[loc.folder] = append(byFolder[loc.folder], loc.uid)
	}
	if len(folders) == 0 {
		return nil
	}
	_, _ = c.command(ctx, "CREATE %s", q) // fails harmlessly when the label exists
	for _, folder := range folders {
		// STORE needs the folder opened read-write.
		if _, err := c.command(ctx, "SELECT %s", folder); err != nil {
			return err
		}
		c.selected = folder
		uids := byFolder[folder]
		for start := 0; start < len(uids); start += fetchChunk {
			set := strings.Join(uids[start:min(start+fetchChunk, len(uids))], ",")
			if _, err := c.command(ctx, "UID STORE %s +X-GM-LABELS.SILENT (%s)", set, q); err != nil {
				return fmt.Errorf("could not apply label %s: %w", label, err)
			}
		}
	}
	return nil
}

func (c *imapClient) close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, _ = c.command(ctx, "LOGOUT")
	return c.conn.Close()
}
