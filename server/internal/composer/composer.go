package composer

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"

	"emailauto-server/internal/llm"
	"emailauto-server/internal/model"
)

// ComposedEmail represents the structured output of the Composer.
type ComposedEmail struct {
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// BatchComposeItem represents one job post to be drafted in a batch Gemini call.
type BatchComposeItem struct {
	PostID         string
	Post           model.Post
	CompanySummary string
}

// Composer handles crafting customized cold outreach emails via LLM with strict guardrails.
type Composer struct {
	llmClient llm.Client
	logger    *slog.Logger
}

// NewComposer creates a new Composer instance.
func NewComposer(llmClient llm.Client, logger *slog.Logger) *Composer {
	if logger == nil {
		logger = slog.Default()
	}
	return &Composer{
		llmClient: llmClient,
		logger:    logger,
	}
}

// Compose creates an initial outreach draft adhering strictly to prompt instructions and similarity constraints.
func (c *Composer) Compose(
	ctx context.Context,
	profile model.Profile,
	post model.Post,
	companySummary string,
	existingBodiesToday []string,
) (*ComposedEmail, error) {
	if c.llmClient == nil {
		return nil, fmt.Errorf("llm client is not configured in composer")
	}

	role := knownRole(post)
	if role == "" {
		role = "the role described in the job post (read its exact title from the post)"
	}
	company := strings.TrimSpace(post.Company)
	if company == "" {
		company = "your company"
	}

	// Location rule: Never mention location, relocation, remote work, or work arrangements.
	// As instructed: for remote/hybrid/unmentioned it is obvious everyone is up for it; for onsite do not mention anything.
	locationRule := "Do NOT mention location, relocation, remote work, or work arrangements anywhere in the email. It is obvious and self-evident. Focus strictly on matching technical skills, relevant background, and expressing availability to discuss the role."

	requiredSubjectNotice := ""
	if strings.TrimSpace(post.Extracted.RequiredSubjectLine) != "" {
		requiredSubjectNotice = fmt.Sprintf(
			"MANDATORY SUBJECT FORMAT: The job post specifies a required subject line: '%s'. You MUST follow this exact subject format.",
			post.Extracted.RequiredSubjectLine,
		)
	}

	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"subject": map[string]any{
				"type":        "string",
				"description": "Email subject: '<Role> – <one proof point> | <candidate name>', or the post's required subject",
			},
			"body": map[string]any{
				"type":        "string",
				"description": "Plain text email body under ~150 words with no markdown code blocks and no emojis",
			},
		},
		"required": []string{"subject", "body"},
	}

	// Attempt generation (with 1 retry if body is near-identical to an existing email sent today)
	var lastEmail *ComposedEmail
	for attempt := 0; attempt < 2; attempt++ {
		similarityWarning := ""
		if attempt > 0 {
			similarityWarning = "CRITICAL: Your previous draft was too similar to an email already drafted today. Use a completely distinct opening sentence, alternative phrasing, and varied structure."
		}

		prompt := fmt.Sprintf(`You are writing a concise, authentic job application email on behalf of the candidate described below, to a recruiter or hiring manager.
You MUST personalize this email specifically for %[1]s and the role of %[2]s. Weave in concrete details from the job post (their product, domain, stack or requirements).
Write in the candidate's own direct voice. Do NOT write generic robotic corporate fluff.

INPUT JOB DATA:
- Target Role: %[2]s
- Target Company: %[1]s
- Work Mode: %[3]s (%[4]s)
- Job Post Context:
"""
%[5]s
"""
- Company Summary & Due Diligence:
"""
%[6]s
"""

CANDIDATE INFORMATION (the only source of facts about the candidate):
%[7]s

REQUIRED EMAIL STRUCTURE:
1. Greeting: "Hello," or "Hello <FirstName>," (if the recruiter's name is known from the post).
2. A personalized intro (1-2 sentences max): who the candidate is (their name and the title from their background that fits this role best) and why %[1]s's product, problem or opening specifically interests them. Do NOT use a generic copy-paste opener.
3. 3-4 short bullet points (•) that connect the candidate's most relevant real experience, projects, results and skills to %[1]s and the job requirements. Make the last bullet about genuine interest in what %[1]s is building and why the candidate fits.
4. End the body right after the last bullet. Do NOT write a closing line, sign-off, name, phone number or links: the candidate's signature is added automatically.

RULES:
- Use ONLY facts from CANDIDATE INFORMATION. Never invent experience, years, numbers, employers, skills, titles or links.
- %[8]s
- %[9]s
- %[10]s
- NO markdown code fences (no `+"`"+` blocks), plain text only.
- NO corporate filler like "I hope this email finds you well" or "Attached please find my resume".
- Keep the body under ~150 words.
- Make the email feel genuinely written for %[1]s, not a copy-pasted generic template.

SUBJECT (unless a subject format is mandatory):
`+subjectRules+`

Return JSON with "subject" and "body".`,
			company, role, post.WorkMode, post.Location, post.Text, companySummary,
			candidateInfo(profile), locationRule, requiredSubjectNotice, similarityWarning,
		)

		var res ComposedEmail
		if err := c.llmClient.GenerateJSON(ctx, prompt, schema, &res); err != nil {
			c.logger.Warn("llm generation failed, falling back to clean template draft", "error", err)
			return c.fallbackDraft(profile, post), nil
		}

		res.Subject = finalSubject(res.Subject, post, profile)
		res.Body = strings.TrimSpace(res.Body)

		// Sanitize any stray backticks, then add the candidate's own signature
		res.Body = withSignature(strings.ReplaceAll(res.Body, "```", ""), profile)

		lastEmail = &res

		// Similarity check against existing bodies created today
		if len(existingBodiesToday) > 0 {
			isNear, simScore := IsNearIdentical(res.Body, existingBodiesToday, 0.70)
			if isNear {
				c.logger.Warn("composed body is near-identical to existing email today, retrying with variation",
					"similarity", simScore,
					"attempt", attempt,
				)
				continue
			}
		}

		// Passed similarity check
		break
	}

	return lastEmail, nil
}

// ComposeBatch generates tailored cold emails for up to 10 posts in a single Gemini API call,
// saving API quota while keeping each email company- and role-specific.
func (c *Composer) ComposeBatch(
	ctx context.Context,
	profile model.Profile,
	items []BatchComposeItem,
	existingBodiesToday []string,
) (map[string]ComposedEmail, error) {
	results := make(map[string]ComposedEmail, len(items))
	if len(items) == 0 {
		return results, nil
	}

	if c.llmClient == nil {
		for _, item := range items {
			results[item.PostID] = *c.fallbackDraft(profile, item.Post)
		}
		return results, nil
	}

	var jobsBuilder strings.Builder
	for i, item := range items {
		role := knownRole(item.Post)
		if role == "" {
			role = "(not detected: read the exact title from post_text)"
		}
		company := strings.TrimSpace(item.Post.Company)
		if company == "" {
			company = "the hiring team"
		}
		postText := strings.TrimSpace(item.Post.Text)
		if len(postText) > 650 {
			postText = postText[:650] + "..."
		}
		// Only list a required subject when the post has one: a placeholder like "None" gets
		// copied into the subject by the model.
		subjLine := ""
		if reqSubj := strings.TrimSpace(item.Post.Extracted.RequiredSubjectLine); reqSubj != "" {
			subjLine = "required_subject: " + reqSubj + "\n"
		}
		jobsBuilder.WriteString(fmt.Sprintf(
			"--- JOB %d ---\npost_id: %s\ncompany: %s\nrole: %s\nauthor: %s\n%spost_text:\n%s\n\n",
			i+1, item.PostID, company, role, item.Post.Author, subjLine, postText,
		))
	}

	prompt := fmt.Sprintf(`You are writing concise, authentic job application emails on behalf of the candidate described below, for a batch of %d job posts.
For EACH job post below, write a distinct, company-specific cold email referencing that company's product, domain, or stack mentioned in their post.

CANDIDATE INFORMATION (the only source of facts about the candidate):
%s

REQUIRED EMAIL STRUCTURE FOR EACH:
1. Greeting: "Hello," or "Hello <FirstName>," (if the recruiter's name is known).
2. A personalized intro (1-2 sentences): who the candidate is (their name and the title from their background that fits that role best) and what that company is building, so it immediately hooks the recruiter. Do NOT reuse the same opener across companies.
3. 3-4 crisp bullet points (•) connecting the candidate's most relevant real experience, projects, results and skills to that company's post. Make the last bullet about why the candidate fits that company's product or team.
4. End the body right after the last bullet. Do NOT write a closing line, sign-off, name, phone number or links: the candidate's signature is added automatically.

RULES:
- Use ONLY facts from CANDIDATE INFORMATION. Never invent experience, years, numbers, employers, skills, titles or links.
- NEVER mention location, relocation, remote, or onsite work arrangements.
- If a job lists required_subject, use that exact subject line. Otherwise follow the SUBJECT rules below.
- Plain text only (no markdown code blocks, no emojis).
- Return JSON object {"drafts": [{"post_id": "...", "subject": "...", "body": "..."}]} containing one entry per job.

SUBJECT (for jobs without required_subject):
`+subjectRules+`

JOBS:
%s`, len(items), candidateInfo(profile), jobsBuilder.String())

	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"drafts": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"post_id": map[string]any{"type": "string"},
						"subject": map[string]any{"type": "string"},
						"body":    map[string]any{"type": "string"},
					},
					"required": []string{"post_id", "subject", "body"},
				},
			},
		},
		"required": []string{"drafts"},
	}

	var resp struct {
		Drafts []struct {
			PostID  string `json:"post_id"`
			Subject string `json:"subject"`
			Body    string `json:"body"`
		} `json:"drafts"`
	}

	if err := c.llmClient.GenerateJSON(ctx, prompt, schema, &resp); err != nil {
		c.logger.Warn("batch llm composition failed, falling back to tailored templates", "count", len(items), "error", err)
		for _, item := range items {
			results[item.PostID] = *c.fallbackDraft(profile, item.Post)
		}
		return results, nil
	}

	posts := make(map[string]model.Post, len(items))
	for _, item := range items {
		posts[item.PostID] = item.Post
	}
	for _, d := range resp.Drafts {
		post, known := posts[d.PostID]
		if !known || strings.TrimSpace(d.Body) == "" {
			continue
		}
		results[d.PostID] = ComposedEmail{
			Subject: finalSubject(d.Subject, post, profile),
			Body:    withSignature(strings.ReplaceAll(strings.TrimSpace(d.Body), "```", ""), profile),
		}
	}

	// Ensure every item has a draft even if LLM omitted one
	for _, item := range items {
		if _, ok := results[item.PostID]; !ok {
			results[item.PostID] = *c.fallbackDraft(profile, item.Post)
		}
	}

	return results, nil
}

var (
	// namePlaceholderRe matches "[Your Name]", "<name>", "Your Full Name", "Candidate Name" and similar.
	namePlaceholderRe = regexp.MustCompile(`(?i)[\[<{]\s*(?:your\s+)?(?:full\s+)?name\s*[\]>}]|\byour\s+(?:full\s+)?name\b|\bcandidate\s+name\b`)
	// badSubjectRe matches template words a subject must never contain.
	badSubjectRe = regexp.MustCompile(`(?i)position\s+title|job\s+title|your\s+(?:full\s+)?name|candidate\s+name|[\[\]<>{}]`)
)

// fillNamePlaceholders puts the candidate's name into a subject template from a job post.
func fillNamePlaceholders(subject, name string) string {
	if name = strings.TrimSpace(name); name == "" {
		return subject
	}
	return namePlaceholderRe.ReplaceAllLiteralString(subject, name)
}

// subjectRules tell the model how to write a subject that is specific and gets opened.
const subjectRules = `- Format: "<Role> – <one proof point> | <candidate name>", under 65 characters in total.
- <Role> is the exact job title from that post, singular (e.g. "AI/ML Intern", "Computer Vision Intern").
- <one proof point> is the single most relevant real result, title or credential from CANDIDATE INFORMATION for that job, in 2-6 words (a metric is best). It must be true and match a bullet in the body.
- Example of the shape (not of the content): "Data Analyst Intern – cut report time 2h → 20min | Jane Doe".
- No emojis, no ALL CAPS, no exclamation marks, no quotes. Never write None, N/A, Position Title or Your Name.`

// maxSubjectLen rejects runaway subjects.
const maxSubjectLen = 110

// knownRole is the post's job title, or "" when none was detected.
func knownRole(post model.Post) string {
	role := strings.TrimSpace(post.Role)
	if role == model.UnknownRole {
		return ""
	}
	return role
}

// defaultSubject is "<Role> Application | <Name>", used when the model's subject is unusable.
func defaultSubject(post model.Post, profile model.Profile) string {
	subject := "Job Application"
	if role := knownRole(post); role != "" {
		subject = role + " Application"
	}
	if name := strings.TrimSpace(profile.FullName); name != "" {
		subject += " | " + name
	}
	return subject
}

// finalSubject returns the subject to send: the post's required subject (with the name filled
// in), else the model's subject, else a default when the model returned a placeholder.
func finalSubject(got string, post model.Post, profile model.Profile) string {
	if req := strings.TrimSpace(post.Extracted.RequiredSubjectLine); req != "" {
		return fillNamePlaceholders(req, profile.FullName)
	}
	s := strings.TrimSpace(strings.Trim(strings.TrimSpace(got), `"'`))
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(s, "Subject:"), "subject:"))
	switch strings.ToLower(s) {
	case "", "none", "null", "nil", "n/a", "na", "no subject", "subject", "untitled":
		return defaultSubject(post, profile)
	}
	if badSubjectRe.MatchString(s) || len(s) > maxSubjectLen {
		return defaultSubject(post, profile)
	}
	return s
}

// maxResumeChars keeps the resume text in prompts to a reasonable size.
const maxResumeChars = 4000

// candidateInfo describes the candidate for the prompt, using only the saved profile.
func candidateInfo(p model.Profile) string {
	var b strings.Builder
	name := strings.TrimSpace(p.FullName)
	if name == "" {
		name = "(not provided: do not invent a name; introduce the candidate without one)"
	}
	fmt.Fprintf(&b, "- Name: %s\n", name)
	if v := strings.TrimSpace(p.Summary); v != "" {
		fmt.Fprintf(&b, "- Background:\n\"\"\"\n%s\n\"\"\"\n", v)
	}
	if v := strings.TrimSpace(p.Skills); v != "" {
		fmt.Fprintf(&b, "- Skills: %s\n", v)
	}
	if v := strings.TrimSpace(p.ResumeText); v != "" {
		if len(v) > maxResumeChars {
			v = strings.ToValidUTF8(v[:maxResumeChars], "") + "..."
		}
		fmt.Fprintf(&b, "- Resume text:\n\"\"\"\n%s\n\"\"\"\n", v)
	}
	if v := strings.TrimSpace(p.ExampleText); v != "" {
		fmt.Fprintf(&b, "- Example email written by the candidate (match its tone and style, not its content):\n\"\"\"\n%s\n\"\"\"\n", v)
	}
	return strings.TrimRight(b.String(), "\n")
}

// signatureBlock is what follows the email body: the saved signature, or a closing with the name.
func signatureBlock(p model.Profile) string {
	if s := strings.TrimSpace(p.Signature); s != "" {
		return s
	}
	if n := strings.TrimSpace(p.FullName); n != "" {
		return "Thanks for your time.\n– " + n
	}
	return "Thanks for your time."
}

// withSignature appends the candidate's signature unless the body already ends with it.
func withSignature(body string, p model.Profile) string {
	body = strings.TrimSpace(body)
	sig := signatureBlock(p)
	if strings.HasSuffix(body, sig) {
		return body
	}
	return body + "\n\n" + sig
}

// firstItems returns up to n comma-separated entries of a list.
func firstItems(list string, n int) string {
	var out []string
	for _, item := range strings.Split(list, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
		if len(out) == n {
			break
		}
	}
	return strings.Join(out, ", ")
}

// fallbackDraft is a plain template used when the LLM is unavailable. It only uses profile facts.
func (c *Composer) fallbackDraft(profile model.Profile, post model.Post) *ComposedEmail {
	role := knownRole(post)
	company := strings.TrimSpace(post.Company)
	name := strings.TrimSpace(profile.FullName)

	subject := defaultSubject(post, profile)
	if req := strings.TrimSpace(post.Extracted.RequiredSubjectLine); req != "" {
		subject = fillNamePlaceholders(req, name)
	}

	greeting := "Hello"
	if author := strings.TrimSpace(post.Author); author != "" && !strings.Contains(author, "@") {
		greeting = "Hello " + strings.Fields(author)[0]
	}

	target := "your team"
	if company != "" {
		target = company
	}
	opening := "opening"
	if role != "" {
		opening = role + " opening"
	}
	intro := fmt.Sprintf("I saw %s's %s and would love to be considered.", target, opening)
	if name != "" {
		intro = fmt.Sprintf("I'm %s. I saw %s's %s and would love to be considered.", name, target, opening)
	}

	var bullets []string
	if skills := firstItems(profile.Skills, 8); skills != "" {
		bullets = append(bullets, "• Hands-on with "+skills+".")
	}
	bullets = append(bullets, fmt.Sprintf("• I'd be glad to share more about my work and how it fits what %s is building.", target))

	body := fmt.Sprintf("%s,\n%s\n\n%s", greeting, intro, strings.Join(bullets, "\n"))
	return &ComposedEmail{Subject: subject, Body: withSignature(body, profile)}
}
