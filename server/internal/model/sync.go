package model

// SyncReport summarizes one pass over all connected mailboxes.
type SyncReport struct {
	Accounts       int      `json:"accounts"`
	ThreadsChecked int      `json:"threads_checked"`
	Replies        int      `json:"replies"`
	AutoReplies    int      `json:"auto_replies"`
	Bounces        int      `json:"bounces"`
	Errors         []string `json:"errors"`
}
