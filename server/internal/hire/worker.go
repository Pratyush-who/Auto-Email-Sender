package hire

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// TokenFileName is the shared secret the host worker writes into the uploads folder,
// which Docker Compose already mounts into the server.
const TokenFileName = ".hire_token"

// CollectRequest asks the worker to run one job search.
type CollectRequest struct {
	Search   Search   `json:"search"`
	KnownIDs []string `json:"knownIds"`
}

// CollectedJob is a job as read from LinkedIn by the worker.
type CollectedJob struct {
	JobID       string `json:"jobId"`
	URL         string `json:"url"`
	Title       string `json:"title"`
	Company     string `json:"company"`
	Location    string `json:"location"`
	Description string `json:"description"`
	ApplyType   string `json:"applyType"`
	ExternalURL string `json:"externalUrl"`
	PostedText  string `json:"postedText"`
	Closed      string `json:"closed"`
}

// CollectResponse is the worker result. Jobs may be partial when Alert is set.
type CollectResponse struct {
	Jobs         []CollectedJob `json:"jobs"`
	SearchURL    string         `json:"searchUrl"`
	SkippedKnown int            `json:"skippedKnown"`
	Incomplete   int            `json:"incomplete"`
	Alert        string         `json:"alert"`
	Message      string         `json:"message"`
}

// Worker drives the browser on the host.
type Worker interface {
	Collect(ctx context.Context, req CollectRequest) (*CollectResponse, error)
	Progress(ctx context.Context) (string, error)
	Cancel(ctx context.Context) error
}

// WorkerClient talks to the host Playwright worker.
type WorkerClient struct {
	baseURL   string
	tokenPath string
	long      *http.Client
	short     *http.Client
}

// NewWorkerClient creates a client. uploadDir holds the shared token file.
func NewWorkerClient(baseURL, uploadDir string) *WorkerClient {
	return &WorkerClient{
		baseURL:   strings.TrimRight(baseURL, "/"),
		tokenPath: filepath.Join(uploadDir, TokenFileName),
		long:      &http.Client{Timeout: 45 * time.Minute},
		short:     &http.Client{Timeout: 3 * time.Second},
	}
}

func (c *WorkerClient) do(ctx context.Context, client *http.Client, method, path string, body, out any) error {
	token, err := os.ReadFile(c.tokenPath)
	if err != nil {
		return errors.New("worker token not found: restart the worker (npm start in the worker folder) and try again")
	}

	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hire-Token", strings.TrimSpace(string(token)))

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach the worker on %s: %w", c.baseURL, err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return fmt.Errorf("failed to read worker response: %w", err)
	}
	if resp.StatusCode == http.StatusNotFound {
		return errors.New("the running worker is outdated: restart it (npm start in the worker folder)")
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(data, &e) == nil && e.Message != "" {
			return errors.New(e.Message)
		}
		return fmt.Errorf("worker returned status %d", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

// Collect runs a job search and blocks until the worker finishes.
func (c *WorkerClient) Collect(ctx context.Context, req CollectRequest) (*CollectResponse, error) {
	var resp CollectResponse
	if err := c.do(ctx, c.long, http.MethodPost, "/hire/search", req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// Progress returns the worker's current progress message.
func (c *WorkerClient) Progress(ctx context.Context) (string, error) {
	var resp struct {
		Busy    bool   `json:"busy"`
		Message string `json:"message"`
	}
	if err := c.do(ctx, c.short, http.MethodGet, "/hire/status", nil, &resp); err != nil {
		return "", err
	}
	if !resp.Busy {
		return "", nil
	}
	return resp.Message, nil
}

// Cancel stops the active search. The in-flight Collect then returns what it has.
func (c *WorkerClient) Cancel(ctx context.Context) error {
	return c.do(ctx, c.short, http.MethodPost, "/hire/cancel", map[string]any{}, nil)
}
