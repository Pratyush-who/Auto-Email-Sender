package model

import "testing"

func TestValidateMailOptions(t *testing.T) {
	s := DefaultSettings()
	s.DefaultCc = []string{"Boss@X.test "}
	s.DefaultBcc = []string{" Me@Example.com ", "", "me@example.com", "log@x.test"}
	s.ReplyToTag = "+jobs"
	s.GmailLabel = "  Job Hunt "
	if errs := s.Validate(); len(errs) > 0 {
		t.Fatal(errs)
	}
	if len(s.DefaultCc) != 1 || s.DefaultCc[0] != "boss@x.test" || len(s.DefaultBcc) != 2 || s.DefaultBcc[0] != "me@example.com" || s.ReplyToTag != "jobs" || s.GmailLabel != "Job Hunt" {
		t.Fatalf("not normalised: %+v", s)
	}

	bad := []func(*Settings){
		func(s *Settings) { s.DefaultBcc = []string{"not an email"} },
		func(s *Settings) { s.DefaultCc = []string{"bad@"} },
		func(s *Settings) { s.DefaultBcc = []string{"Name <a@b.c>"} },
		func(s *Settings) { s.DefaultBcc = []string{"a@x.t", "b@x.t", "c@x.t", "d@x.t", "e@x.t", "f@x.t"} },
		func(s *Settings) { s.ReplyToTag = "job hunt" },
		func(s *Settings) { s.GmailLabel = "INBOX" },
		func(s *Settings) { s.GmailLabel = "a\"b" },
	}
	for i, mutate := range bad {
		s := DefaultSettings()
		mutate(&s)
		if len(s.Validate()) == 0 {
			t.Errorf("case %d: expected a validation error", i)
		}
	}
}
