package gmail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// maxListPages bounds one search to 20,000 messages.
const maxListPages = 40

// MessageRef identifies a message found by a search.
type MessageRef struct {
	ID       string `json:"id"`
	ThreadID string `json:"threadId"`
}

// RawMessage is a full RFC 2822 message.
type RawMessage struct {
	ID         string
	ThreadID   string
	Raw        []byte
	ReceivedAt time.Time
}

func (s *GmailService) getJSON(ctx context.Context, path string, out any) error {
	token, _, err := s.getValidAccessToken(ctx)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.gmailBaseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("gmail request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2000))
		return fmt.Errorf("gmail API request failed (%d): %s", resp.StatusCode, string(b))
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 40<<20)).Decode(out)
}

// Search returns every message matching a Gmail search query, including spam and trash.
func (s *GmailService) Search(ctx context.Context, query string) ([]MessageRef, error) {
	var out []MessageRef
	pageToken := ""
	for page := 0; page < maxListPages; page++ {
		v := url.Values{}
		v.Set("q", query)
		v.Set("maxResults", "500")
		v.Set("includeSpamTrash", "true")
		if pageToken != "" {
			v.Set("pageToken", pageToken)
		}
		var resp struct {
			Messages      []MessageRef `json:"messages"`
			NextPageToken string       `json:"nextPageToken"`
		}
		if err := s.getJSON(ctx, "/messages?"+v.Encode(), &resp); err != nil {
			return nil, err
		}
		out = append(out, resp.Messages...)
		if pageToken = resp.NextPageToken; pageToken == "" {
			break
		}
	}
	return out, nil
}

// GetRawMessage downloads one message.
func (s *GmailService) GetRawMessage(ctx context.Context, id string) (*RawMessage, error) {
	var resp struct {
		ID           string `json:"id"`
		ThreadID     string `json:"threadId"`
		Raw          string `json:"raw"`
		InternalDate string `json:"internalDate"`
	}
	if err := s.getJSON(ctx, "/messages/"+url.PathEscape(id)+"?format=raw", &resp); err != nil {
		return nil, err
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(resp.Raw, "="))
	if err != nil {
		return nil, fmt.Errorf("failed to decode raw message: %w", err)
	}
	msg := &RawMessage{ID: resp.ID, ThreadID: resp.ThreadID, Raw: raw}
	if ms, err := strconv.ParseInt(resp.InternalDate, 10, 64); err == nil {
		msg.ReceivedAt = time.UnixMilli(ms).UTC()
	}
	return msg, nil
}

// VerifyAccess checks that the stored credentials still work.
func (s *GmailService) VerifyAccess(ctx context.Context) error {
	_, _, err := s.getValidAccessToken(ctx)
	return err
}
