package composer

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"emailauto-server/internal/llm"
	"emailauto-server/internal/model"
)

func TestComposer_ComposeBasic(t *testing.T) {
	ctx := context.Background()

	llmResp := ComposedEmail{
		Subject: "Go Backend Developer - Asha Rao",
		Body:    "Hi Sarah,\n\nI noticed your opening for a Go Backend Developer at TechCorp. Having built high-throughput microservices using Go and PostgreSQL, my background aligns closely with your roadmap.\n\nI am fully available to work remotely. Attached is my resume for your review. Would you be open to a brief chat this week?\n\nBest regards,\nAsha",
	}
	rawResp, _ := json.Marshal(llmResp)
	fakeLLM := llm.NewFakeClient(string(rawResp))

	comp := NewComposer(fakeLLM, nil)

	profile := model.Profile{
		Summary:    "Backend engineer with Go and Postgres experience",
		Skills:     "Go, Postgres, Docker",
		ResumeText: "Asha Rao - 3 years building backend services in Go",
	}

	post := model.Post{
		Company:  "TechCorp",
		Role:     "Go Backend Developer",
		WorkMode: "remote",
		Location: "Remote",
		Text:     "Looking for a Go developer to join our backend team.",
	}

	res, err := comp.Compose(ctx, profile, post, "TechCorp is a cloud tooling startup.", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if res.Subject != "Go Backend Developer - Asha Rao" {
		t.Errorf("unexpected subject: %s", res.Subject)
	}
	if !strings.Contains(res.Body, "resume") {
		t.Errorf("expected resume mention in body: %s", res.Body)
	}
}

func TestComposer_SimilarityRetry(t *testing.T) {
	ctx := context.Background()

	existingToday := []string{
		"Hi Team, I am applying for the React role at Acme. With 3 years in React, I would love to contribute.",
	}

	// 1st response: near identical to existingToday
	resp1 := ComposedEmail{
		Subject: "React Application",
		Body:    "Hi Team, I am applying for the React role at Acme. With 3 years in React, I would love to contribute.",
	}
	// 2nd response: varied and distinct
	resp2 := ComposedEmail{
		Subject: "Application: React Engineer - Acme",
		Body:    "Hello Hiring Manager,\n\nAcme's modern frontend challenges align directly with my React expertise. My resume is attached for review.\n\nBest,\nAsha",
	}

	raw1, _ := json.Marshal(resp1)
	raw2, _ := json.Marshal(resp2)
	fakeLLM := llm.NewFakeClient(string(raw1), string(raw2))

	comp := NewComposer(fakeLLM, nil)

	profile := model.Profile{
		Summary: "Frontend Developer in React",
	}
	post := model.Post{
		Company:  "Acme",
		Role:     "React Developer",
		WorkMode: "onsite",
	}

	res, err := comp.Compose(ctx, profile, post, "Acme provides enterprise tools.", existingToday)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should have used the second response after retrying
	if res.Subject != "Application: React Engineer - Acme" {
		t.Errorf("expected second response after similarity retry, got: %s", res.Subject)
	}
	if fakeLLM.CallCount() != 2 {
		t.Errorf("expected 2 LLM calls due to similarity retry, got %d", fakeLLM.CallCount())
	}
}

func TestComposePromptUsesOnlyTheProfile(t *testing.T) {
	raw, _ := json.Marshal(ComposedEmail{Subject: "ML Engineer - Asha Rao", Body: "Hello,\nI'm Asha Rao.\n\n• Built speech pipelines."})
	fake := llm.NewFakeClient(string(raw))
	profile := model.Profile{
		FullName:  "Asha Rao",
		Signature: "Thanks for your time.\n– Asha Rao\ngithub.com/asha",
		Summary:   "ML engineer who built real-time speech translation",
		Skills:    "Python, PyTorch",
	}
	res, err := NewComposer(fake, nil).Compose(context.Background(), profile, model.Post{Company: "Acme", Role: "ML Engineer", Text: "Hiring ML engineers"}, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	prompt := fake.Calls[0].Prompt
	for _, want := range []string{"Asha Rao", "real-time speech translation", "Python, PyTorch", "Use ONLY facts"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt is missing %q", want)
		}
	}
	for _, banned := range []string{"Flutter", "100k", "Spring Boot", "%!"} {
		if strings.Contains(prompt, banned) {
			t.Errorf("prompt contains %q", banned)
		}
	}
	if !strings.HasSuffix(res.Body, profile.Signature) || strings.Count(res.Body, "github.com/asha") != 1 {
		t.Errorf("signature not appended exactly once:\n%s", res.Body)
	}
}

func TestComposeBatchPromptAndSignature(t *testing.T) {
	fake := llm.NewFakeClient(`{"drafts":[{"post_id":"p1","subject":"S","body":"Hello,\nBody"}]}`)
	profile := model.Profile{FullName: "Asha Rao", Summary: "ML engineer"}
	out, err := NewComposer(fake, nil).ComposeBatch(context.Background(), profile, []BatchComposeItem{
		{PostID: "p1", Post: model.Post{Company: "Acme", Role: "ML Engineer"}},
		{PostID: "p2", Post: model.Post{Company: "Beta", Role: "Data Scientist"}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	prompt := fake.Calls[0].Prompt
	if !strings.Contains(prompt, "Asha Rao") || strings.Contains(prompt, "Flutter") || strings.Contains(prompt, "%!") {
		t.Errorf("bad batch prompt:\n%s", prompt)
	}
	if !strings.HasSuffix(out["p1"].Body, "– Asha Rao") {
		t.Errorf("p1 missing signature: %q", out["p1"].Body)
	}
	// p2 was left out by the model, so it gets the fallback draft.
	if !strings.Contains(out["p2"].Subject, "Asha Rao") || !strings.Contains(out["p2"].Body, "Beta") {
		t.Errorf("p2 fallback: %+v", out["p2"])
	}
}

func TestFallbackDraftWithoutName(t *testing.T) {
	d := NewComposer(nil, nil).fallbackDraft(model.Profile{Skills: "Go, SQL"}, model.Post{Company: "Acme", Role: "Backend Engineer", Author: "Sam Lee"})
	if d.Subject != "Backend Engineer Application" {
		t.Errorf("subject: %q", d.Subject)
	}
	if !strings.HasPrefix(d.Body, "Hello Sam,") || !strings.Contains(d.Body, "Go, SQL") || strings.Contains(d.Body, "I'm ") {
		t.Errorf("body:\n%s", d.Body)
	}
}

func TestFinalSubject(t *testing.T) {
	profile := model.Profile{FullName: "Asha Rao"}
	post := model.Post{Role: "AI Intern"}
	cases := map[string]string{
		"None":                           "AI Intern Application | Asha Rao",
		"":                               "AI Intern Application | Asha Rao",
		"N/A":                            "AI Intern Application | Asha Rao",
		"Position Title – Elif Karadede": "AI Intern Application | Asha Rao",
		"[Role] Application":             "AI Intern Application | Asha Rao",
		`"AI Intern - Asha Rao"`:         "AI Intern - Asha Rao",
		"Subject: AI Intern at Acme":     "AI Intern at Acme",
	}
	for in, want := range cases {
		if got := finalSubject(in, post, profile); got != want {
			t.Errorf("finalSubject(%q) = %q, want %q", in, got, want)
		}
	}
	required := model.Post{Role: "AI Intern"}
	required.Extracted.RequiredSubjectLine = "Application for AI Intern - [Your Name]"
	if got := finalSubject("whatever", required, profile); got != "Application for AI Intern - Asha Rao" {
		t.Errorf("required subject: %q", got)
	}
}

func TestBatchPromptHasNoNonePlaceholder(t *testing.T) {
	fake := llm.NewFakeClient(`{"drafts":[{"post_id":"p1","subject":"None","body":"Hello,\nBody"}]}`)
	out, err := NewComposer(fake, nil).ComposeBatch(context.Background(), model.Profile{FullName: "Asha Rao"},
		[]BatchComposeItem{{PostID: "p1", Post: model.Post{Company: "Acme", Role: "ML Intern"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fake.Calls[0].Prompt, "required_subject: None") {
		t.Error("prompt still sends required_subject: None")
	}
	if out["p1"].Subject != "ML Intern Application | Asha Rao" {
		t.Errorf("subject: %q", out["p1"].Subject)
	}
}

func TestSubjectRulesAndUnknownRole(t *testing.T) {
	fake := llm.NewFakeClient(`{"drafts":[{"post_id":"p1","subject":"AI Intern – cut latency to 400ms | Asha Rao","body":"Hello,\nBody"}]}`)
	out, err := NewComposer(fake, nil).ComposeBatch(context.Background(), model.Profile{FullName: "Asha Rao"},
		[]BatchComposeItem{{PostID: "p1", Post: model.Post{Company: "Acme", Role: model.UnknownRole, Text: "Hiring interns"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	prompt := fake.Calls[0].Prompt
	if strings.Contains(prompt, "role: "+model.UnknownRole) || !strings.Contains(prompt, "read the exact title from post_text") {
		t.Error("unknown role should ask the model to read it from the post")
	}
	if !strings.Contains(prompt, "<one proof point>") {
		t.Error("subject rules missing from batch prompt")
	}
	if out["p1"].Subject != "AI Intern – cut latency to 400ms | Asha Rao" {
		t.Errorf("good subject was changed: %q", out["p1"].Subject)
	}
	if got := defaultSubject(model.Post{Role: model.UnknownRole}, model.Profile{FullName: "Asha Rao"}); got != "Job Application | Asha Rao" {
		t.Errorf("default for unknown role: %q", got)
	}
}
