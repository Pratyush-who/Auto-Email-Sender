package pipeline

import (
	"strings"
	"testing"
)

// Snippets from real LinkedIn posts.
func TestAssessPostHardSignals(t *testing.T) {
	hard := map[string]string{
		"Pay a one-time registration fee of ₹999 to confirm your internship slot. Mail hr@acme.com": "asks candidates to pay",
		"Refundable security deposit required at joining. Send CV to hr@acme.com":                   "asks candidates to pay",
		`Interested candidates can comment "Interested" or DM me for the application link.`:         "collects leads",
		"✨ Like and comment your email below for referral":                                          "collects leads",
		"Direct selection, no interview! Send resume to jobs@acme.com":                              "without a real process",
		"Share your Aadhaar card and bank details with hr@acme.com to get the offer":                "ID or bank details",
		"Top Jobs & Internships for Students and Freshers | 9 December 1. Vecmocon":                 "job-list repost",
		"*Apply on WhatsApp:* +91 9087570336":                                                       "only through WhatsApp",
	}
	for text, want := range hard {
		q := AssessPost(text, AuthorInfo{}, emailsIn(text), "Acme")
		if !strings.Contains(strings.Join(q.Hard, "; "), want) {
			t.Errorf("%q: hard = %v, want %q", text, q.Hard, want)
		}
	}
}

func TestAssessPostTraps(t *testing.T) {
	fine := []string{
		"Never pay any recruitment or application fee. Apply on official employer portals.",
		"Please share with your network or tag someone who might be a great fit! jobs@chiralai.ai",
		"We aren't looking for people who just want a certificate. Send work to careers@zave.app",
		"Batch - 2026/2027/2028. Stipend - 30,000 - 50,000/month. Mail hr@acme.com",
		"Of course, you'll get feedback. There is no registration fee. hr@acme.com",
	}
	for _, text := range fine {
		if q := AssessPost(text, AuthorInfo{}, emailsIn(text), "Acme"); len(q.Hard) > 0 {
			t.Errorf("%q: unexpected hard signals %v", text, q.Hard)
		}
	}
}

func TestAssessPostSoftAndPositive(t *testing.T) {
	roles := "Open roles:\n• Finance Intern\n• Investment Research Intern\n• Tech Support Intern\n• AI & IoT Research Intern\n• HR Intern\nMail hr@gaorfid.com"
	q := AssessPost(roles, AuthorInfo{}, []string{"hr@gaorfid.com"}, "GAO Group")
	if q.Points >= 0 || !strings.Contains(strings.Join(q.Minus, ";"), "5 roles") {
		t.Errorf("many roles: %+v", q)
	}
	good := "Hiring AI Engineer Intern. Team: Core Engineering. 6 months, ₹30,000/month. Python, PyTorch, FastAPI. Subject: AI Intern - Name. Join Flam, mail careers@flamapp.com"
	q = AssessPost(good, AuthorInfo{Verified: true}, []string{"careers@flamapp.com"}, "Flam")
	if q.Points < 30 || len(q.Minus) > 0 {
		t.Errorf("good post: %+v", q)
	}
	q = AssessPost("Training program with placement assistance. Limited seats! hr@acme.com", AuthorInfo{}, []string{"hr@acme.com"}, "Acme")
	if !strings.Contains(strings.Join(q.Minus, ";"), "training program") {
		t.Errorf("training: %+v", q)
	}
}

func TestPersonalEmail(t *testing.T) {
	cases := []struct {
		name, text, email, company string
		author                     AuthorInfo
		ok                         bool
	}{
		{"name match", "We're hiring an AI intern. Mail me.", "tulikaanand05@gmail.com", "Acme", AuthorInfo{Name: "Tulika Anand"}, true},
		{"founder headline", "We're hiring. Check www.fixingdots.com", "random.hr22@gmail.com", "Fixing Dots", AuthorInfo{Name: "A B", Headline: "Founder at Fixing Dots"}, true},
		{"founder in text", "I'm the founder of a small AI startup, see acme.ai", "xyz123@gmail.com", "", AuthorInfo{}, true},
		{"company in local part", "We're hiring at Duopreneur, visit duopreneur.com", "support.duopreneur@gmail.com", "Duopreneur", AuthorInfo{}, true},
		{"no website", "Hiring interns for our AI startup.", "xyz123@gmail.com", "", AuthorInfo{}, true},
		{"names a site but gmail", "GAO Tek is hiring, see www.gaotek.com", "praiseo123@gmail.com", "GAO Tek", AuthorInfo{Name: "Someone Else"}, false},
	}
	for _, c := range cases {
		q := AssessPost(c.text, c.author, []string{c.email}, c.company)
		if q.PersonalEmailOK != c.ok {
			t.Errorf("%s: ok=%v note=%q", c.name, q.PersonalEmailOK, q.PersonalEmailNote)
		}
	}
	q := AssessPost("Google is hiring interns! Send CV", AuthorInfo{}, []string{"googlecareers.hr@gmail.com"}, "Google")
	if len(q.Hard) == 0 {
		t.Error("brand on gmail should be a hard signal")
	}
}

func emailsIn(text string) []string {
	var out []string
	for _, w := range strings.Fields(text) {
		if strings.Contains(w, "@") {
			out = append(out, strings.Trim(w, ".,"))
		}
	}
	return out
}

func TestApplyQuality(t *testing.T) {
	v := &VerificationResult{IsPersonal: true, TrustScore: 45, TrustReasons: []string{"Valid MX", personalEmailReason}}
	applyQuality(v, AssessPost("Hiring an AI intern, 3 months", AuthorInfo{Name: "Tulika Anand"}, []string{"tulikaanand05@gmail.com"}, ""))
	if v.TrustScore != 75 || !strings.Contains(strings.Join(v.TrustReasons, ";"), "matches the author") {
		t.Errorf("founder gmail: %+v", v)
	}
	v = &VerificationResult{IsPersonal: true, TrustScore: 45, TrustReasons: []string{"Valid MX", personalEmailReason}}
	applyQuality(v, AssessPost("GAO Tek is hiring, see www.gaotek.com", AuthorInfo{Name: "X Y"}, []string{"praiseo123@gmail.com"}, "GAO Tek"))
	if v.TrustScore != 45 || !strings.Contains(strings.Join(v.TrustReasons, ";"), "suspicious") {
		t.Errorf("mismatched gmail: %+v", v)
	}
}

func TestPaymentRequest(t *testing.T) {
	scam := []string{
		"Congratulations, you are selected! Please pay the registration fee of Rs 1499 to confirm.",
		"Kindly transfer ₹999 for the certificate and onboarding kit.",
		"Send the amount to UPI ID: hr.acme@okaxis",
		"Please share your Aadhaar card and PAN card copy for verification.",
		"Complete the payment link below within 24 hours.",
	}
	for _, s := range scam {
		if PaymentRequest(s) == "" {
			t.Errorf("missed payment request: %q", s)
		}
	}
	fine := []string{
		"Thanks for applying! The stipend is ₹15,000 per month. Can you join a call on Monday?",
		"There is no fee at any stage of our process. Please send your GitHub.",
		"We'd like to schedule an interview. Please share your availability.",
	}
	for _, s := range fine {
		if r := PaymentRequest(s); r != "" {
			t.Errorf("false alarm %q: %s", s, r)
		}
	}
}

func TestJobSeekerAndDomainNaming(t *testing.T) {
	seekers := []string{
		"🚀 I'm actively looking for an AI/ML Engineer, Generative AI Developer or Python Developer opportunity",
		"I’m looking for a Flutter Developer role with remote flexibility. Reach out at dev@gmail.com",
		"Hello everyone! I'm Ankita Sharma, a final-year BCA student, currently looking for a 45-day internship",
		"I'm actively seeking full-time opportunities as an AI/ML Engineer.",
		"I am currently seeking new opportunities in Software Engineering and would appreciate your support.",
		"#OpenToWork Python developer, 1 year of experience",
		"I'm actively seeking full-time opportunities as an AI/ML Engineer. If your organization is hiring for AI/ML roles, connect with me.",
		"Immediate joiner | 2 years experience in React & Node.js. Feel free to reach out to me at john@gmail.com",
		"Hi connections, I'm a B.Tech CSE student eager to start my career in backend development. Any leads would be appreciated!",
		"I recently graduated in 2026 and am happy to share my resume. Drop me a mail at me@gmail.com",
		"Available to join immediately. Please refer me if there is any opening for Golang developers.",
		"Open to remote freelance or full-time positions. Attached is my CV: candidate@gmail.com",
	}
	for _, s := range seekers {
		if q := AssessPost(s+" me@gmail.com", AuthorInfo{}, []string{"me@gmail.com"}, ""); !strings.Contains(strings.Join(q.Hard, ";"), "job seeker") {
			t.Errorf("job seeker post not caught: %q", s)
		}
		if res := ExtractPostWithRegex(s + " me@gmail.com"); res.IsHiringPost {
			t.Errorf("ExtractPostWithRegex marked job seeker as hiring: %q", s)
		}
	}
	for _, s := range []string{
		"I'm looking for an intern to join my startup.",
		"We are looking for interns!",
		"I am seeking talented interns for my AI startup.",
		"We're hiring! Final-year students looking for internships can apply.",
		"I'm hiring: I'm a founder and final-year students looking for opportunities should apply.",
		"Hiring Backend Engineer (Immediate joiner preferred). Email careers@acme.com",
		"Looking for an immediate joiner to build our Flutter app. Send your resume to hr@acme.com",
		"We're hiring a Software Engineer at Acme. Immediate joiners welcome!",
	} {
		if q := AssessPost(s, AuthorInfo{}, nil, ""); len(q.Hard) > 0 {
			t.Errorf("hiring post flagged as job seeker: %q %v", s, q.Hard)
		}
	}
	if q := AssessPost("WE'RE HIRING: AI DEVELOPER INTERN | TenseAI. Mail hr@recoillife.com", AuthorInfo{}, []string{"hr@recoillife.com"}, "Recoillife"); !strings.Contains(strings.Join(q.Minus, ";"), "never names recoillife.com") {
		t.Errorf("domain not named in post: %+v", q)
	}
	if q := AssessPost("Hiring | AI Intern at Flam Bangalore. careers@flamapp.com", AuthorInfo{}, []string{"careers@flamapp.com"}, "Flamapp"); len(q.Minus) > 0 {
		t.Errorf("Flam should match flamapp.com: %+v", q)
	}
	if isJobList("Hiring an AI intern. Mail hr@acme.com #Jobalert #Hiring") {
		t.Error("hashtags alone should not make a job list")
	}
}
