package pipeline

import (
	"fmt"
	"regexp"
	"strings"

	"emailauto-server/internal/model"
)

// Fake-post patterns. See docs/fake-post-detection.md for where each one came from.
var (
	// Asks the candidate for money. Matches are ignored when a negation comes just before them
	// ("Never pay any registration fee").
	feeRe      = regexp.MustCompile(`(?i)\b(?:registration|training|security|joining|enrol+ment|certificate|certification|processing|onboarding|kit|application|recruitment|interview|refundable|verification|document(?:ation)?)\s+(?:fee|fees|charges?|deposit|amount)\b|\brefundable\b|\bpay\s+(?:a|an|the|us)?\s*(?:small\s+|nominal\s+|one[- ]time\s+)?(?:fee|amount|deposit)\b|\b(?:fee|deposit)\s+of\s+(?:₹|rs\.?|inr|\$)\s?\d`)
	negationRe = regexp.MustCompile(`(?i)\b(?:never|no|not|don'?t|do\s+not|without|zero|free|avoid|beware|scam|fraud|nor)\b[^.!?\n]{0,30}$`)

	leadFarmRe     = regexp.MustCompile(`(?i)\bcomment\s+["“'‘]?(?:interested|yes|me|done|hi)\b|\bcomment\s+(?:your|ur)\s+(?:email|mail|e-mail|number|mobile)|\bdrop\s+(?:your\s+)?(?:email|mail|cv|resume|number)\s+(?:id\s+)?(?:in|below)\b|\bdrop\s+(?:an?\s+)?["“']?interested`)
	chatApplyRe    = regexp.MustCompile(`(?i)wa\.me/|t\.me/|chat\.whatsapp\.com|\b(?:apply|join|message|contact|ping|reach|text)\s+(?:us\s+|me\s+)?(?:on|via|through|at)\s+(?:whatsapp|telegram)\b|\btelegram\s+(?:group|channel)\b`)
	jobListRe      = regexp.MustCompile(`(?i)\btop\s+\d*\s*(?:jobs|internships|openings|opportunities)\b|\bjobs?\s*(?:&\s*internships?\s*)?(?:alert|update)s?\b|\bvacanc(?:y|ies)\s+checked\s+on\b|\bdaily\s+job\s+updates?\b`)
	listItemRe     = regexp.MustCompile(`(?m)^\s*(?:\d{1,2}[.)]|\d\x{FE0F}?\x{20E3})\s*\S`)
	linkRe         = regexp.MustCompile(`(?i)\blnkd\.in/|https?://`)
	noInterviewRe  = regexp.MustCompile(`(?i)\bno\s+interviews?\b|\bdirect\s+(?:selection|joining|offer)\b|\binstant\s+(?:offer|selection|joining)\b|\bselected\s+without\b|\bguaranteed\s+(?:job|placement|offer)\b`)
	personalDataRe = regexp.MustCompile(`(?i)\b(?:send|share|submit|provide|upload|attach)\b[^.\n]{0,40}\b(?:aadhaa?r|pan\s+card|bank\s+(?:details|account)|passport|otp|upi\s+id)\b`)

	roleLineRe   = regexp.MustCompile(`(?im)^\s*(?:[•▪◦●➡➤►✅✔🔹🔸💼👉*\-–]|\d{1,2}[.)]|\d\x{FE0F}?\x{20E3})[^\n]{0,80}\b(?:intern|engineer|developer|executive|analyst|designer|manager|associate|writer|specialist|marketer|consultant)s?\b`)
	trainingRe   = regexp.MustCompile(`(?i)\benrol+(?:ment)?\b|\bbootcamp\b|\b(?:paid|online|certification|training)\s+courses?\b|\bcourse\s+fee\b|\btraining\s+(?:program|programme)\b|\blimited\s+seats\b|\bbatch\s*(?:no\.?\s*)?[1-9]\b|\bcohort\b|\bplacement\s+(?:assistance|guarantee)\b`)
	hypeRe       = regexp.MustCompile(`(?i)\bgolden\s+opportunity\b|\bbig\s+hiring\s+alert\b|\bdon'?t\s+miss\b|\bhurry\b|\bgrab\s+this\b|\bonce\s+in\s+a\s+lifetime\b|\burgent(?:ly)?\s+hiring\b|\blast\s+few\s+seats\b`)
	influencerRe = regexp.MustCompile(`(?i)\bfollow\s+(?:me|us|our\s+page|this\s+page)\s+for\b|\bfollow\s+(?:me|us)\s+to\s+get\b`)

	durationRe = regexp.MustCompile(`(?i)\b\d+\s*(?:[-–]|to)?\s*\d*\s*(?:months?|weeks?)\b`)
	teamRe     = regexp.MustCompile(`(?i)\bteam\s*[:\-–]|\bjoin\s+(?:our|the)\s+\w+(?:\s+\w+)?\s+team\b|\breport(?:ing)?\s+to\b`)
	stackRe    = regexp.MustCompile(`(?i)\b(?:python|pytorch|tensorflow|fastapi|django|flask|react|node\.?js|typescript|golang|rust|java|kotlin|swift|flutter|sql|postgres|mongodb|docker|kubernetes|aws|gcp|azure|langchain|llms?|rag|opencv|yolo|hugging\s?face|transformers|spark|airflow)\b`)
	processRe  = regexp.MustCompile(`(?i)\bsubject\s*(?:line)?\s*[:\-–]|\bdeadline\b|\bapply\s+by\b|\blast\s+date\b|\b(?:github|portfolio)\b`)

	// Payment requests that show up in replies after a "you're selected" message.
	payRequestRe = regexp.MustCompile(`(?i)\b(?:pay|deposit|transfer|send|remit)\b[^.\n]{0,30}(?:₹|rs\.?\s?|inr\s?|\$|usd\s?)\s?\d|\bupi\s*(?:id|number)?\s*[:\-]|\bpayment\s+link\b|\b(?:gpay|google\s+pay|phonepe|paytm)\s+(?:to|on|number|at)\b|\bbuy\b[^.\n]{0,30}\b(?:laptop|kit|software|equipment)\b[^.\n]{0,30}\b(?:from|through)\s+(?:our|the)\s+(?:vendor|partner|store)`)

	// Posts by people looking for work, not offering it.
	jobSeekerHashtagRe = regexp.MustCompile(`(?i)#(?:opentowork|openforwork|jobseeker|lookingforajob|lookingforjob|lookingforinternship|lookingforwork|lookingforopportunities|hireme|availableforhire|immediatejoiner|availableimmediately|readytowork|jobsearch|jobhunt|opentoroles|openforopportunities)\b`)
	jobSeekerRe        = regexp.MustCompile(`(?i)\b(?:i'm|i\s+am)\s+(?:actively\s+|currently\s+|now\s+)?(?:looking|seeking|searching|hunting|exploring|open)\s+(?:for\s+|to\s+)?(?:[^.\n!?]{0,110}\s+)?(?:jobs?|roles?|opportunit\w*|internships?|positions?|openings?|referrals?|work|full[- ]time|part[- ]time|freelance|contract)\b|\b(?:currently|actively)\s+(?:looking\s+for|seeking|searching\s+for|exploring|open\s+to)\s+(?:(?:new|full[- ]time|part[- ]time|remote|hybrid|onsite|entry[- ]level|exciting|paid|summer|any|my\s+next|my\s+first)\s+)*(?:[^.\n!?]{0,80}\s+)?(?:opportunit\w*|roles?|internships?|jobs?|positions?|openings?|referrals?)\b`)
	jobSeekerStudentRe = regexp.MustCompile(`(?i)\b(?:i'm|i\s+am|my\s+name\s+is)\b[^.\n!?]{0,70}\b(?:final[- ]year|pre[- ]final|recent\s+graduate|fresh(?:er|\s+graduate)|undergraduate|b\.?\s?tech|b\.?\s?e\.?\b|bca|mca|m\.?\s?tech|cs\s+student|computer\s+science\s+student|self[- ]taught)\b[^.\n!?]{0,90}\b(?:looking|seeking|searching|open\s+to|exploring|eager\s+to|hoping\s+to|available)\b`)
	jobSeekerContactRe = regexp.MustCompile(`(?i)\b(?:happy|glad|ready|available)\s+to\s+share\s+my\s+(?:resume|cv)\b|\b(?:here\s+is|attached\s+is|i\s+have\s+attached|i'?ve\s+attached|find\s+attached)\s+my\s+(?:resume|cv)\b|\b(?:feel\s+free\s+to\s+)?(?:reach\s+out\s+to\s+me|you\s+can\s+reach\s+me|contact\s+me)\s+(?:at|via|on)\b|\b(?:drop|send)\s+me\s+(?:a|an)\s+(?:mail|email|e-?mail|dm|message)\b|\b(?:email|mail|dm|message)\s+me\s+if\s+(?:you|your\s+(?:team|company|org|organization))\b|\blet\s+me\s+know\s+if\s+(?:you're|you\s+are|your\s+(?:team|company|org|organization)\s+is)\s+(?:hiring|looking)\b|\bif\s+(?:your|you\s+know\s+any)\s+(?:company|team|org|organization|startup|network)\s+is\s+(?:hiring|looking)\b|\bif\s+(?:you\s+have|there\s+(?:is|are))\s+any\s+(?:openings?|vacanc\w*|roles?|opportunit\w*|internships?|positions?)\b|\b(?:please\s+)?refer\s+me\b|\b(?:looking|seeking)\s+(?:for\s+)?(?:a\s+)?referral\b|\b(?:any|all)\s+(?:leads|referrals|recommendations)\s+(?:would\s+be|are)\s+(?:greatly\s+)?appreciated\b|\bplease\s+consider\s+me\b|\b(?:open|willing)\s+to\s+relocate\b|\b(?:serving|my)\s+notice\s+period\b|\bavailable\s+(?:to\s+join\s+immediately|for\s+immediate\s+(?:joining|start))\b|\bcan\s+join\s+immediately\b`)
	jobSeekerIntroRe   = regexp.MustCompile(`(?i)\bopen\s+to\s+work\b|\bopen\s+to\s+(?:full[- ]time|part[- ]time|remote|hybrid|onsite|internships?|freelance|contract|new\s+roles?|new\s+opportunit\w*|entry[- ]level|software)\b|\bexploring\s+new\s+(?:career\s+)?(?:opportunit\w*|roles?)\b|\bcurrently\s+exploring\b|\b(?:looking|seeking)\s+for\s+my\s+next\s+(?:role|opportunity|chapter|challenge|position|move|adventure)\b|\bmy\s+project\s+experience\b|\bmy\s+skills\s+include\b|\bi\s+recently\s+graduated\b|\bi\s+graduated\s+in\b`)
	immediateJoinerRe  = regexp.MustCompile(`(?i)\bimmediate\s+joiner\b`)
	immediateHiringRe  = regexp.MustCompile(`(?i)\b(?:looking\s+for|need|hiring|seeking|prefer|want)\s+(?:an?\s+)?immediate\s+joiner\b|\bimmediate\s+joiners?\s+(?:preferred|required|only|welcome|are\s+preferred|can\s+apply)\b`)
	hiringSelfRe       = regexp.MustCompile(`(?i)\b(?:we're|we\s+are|i'm|i\s+am|our\s+(?:team|company|startup)\s+is)\s+(?:now\s+|currently\s+|actively\s+|urgently\s+)?hiring\b|\bjoin\s+(?:our|my)\s+(?:team|startup|company)\b|\bwe\s+are\s+(?:currently\s+|actively\s+)?looking\s+for\b|\bsend\s+(?:your|ur)\s+(?:resume|cv|portfolio)\b|\bshare\s+(?:your|ur)\s+(?:resume|cv|portfolio)\b|\bdrop\s+(?:your|ur)\s+(?:resume|cv)\s+(?:at|to)\b`)
	hiringOfferPhraseRe = regexp.MustCompile(`(?i)\b(?:to\s+join|for\s+(?:our|my)\s+(?:team|startup|company|org|organization|client|agency|product))\b`)
	hashtagRe          = regexp.MustCompile(`#[\p{L}\d_]+`)
	emailAddrRe        = regexp.MustCompile(`[\w.+-]+@[\w-]+(?:\.[\w-]+)+`)

	websiteRe            = regexp.MustCompile(`(?i)\b(?:https?://)?(?:www\.)?([a-z0-9-]{2,63}\.(?:com|in|io|ai|co|tech|org|net|app|dev|de|eu|uk|us|xyz))\b`)
	founderRe            = regexp.MustCompile(`(?i)\b(?:co-?founder|founder|ceo|cto|owner|managing\s+director)\b`)
	firstPersonFounderRe = regexp.MustCompile(`(?i)\b(?:i'?m|i\s+am|as)\s+(?:the\s+|a\s+)?(?:co-?founder|founder|ceo|cto)\b|\bmy\s+(?:startup|company)\b`)
)

// Sites that appear in posts but are not a company's own website.
var notCompanySite = map[string]bool{
	"linkedin.com": true, "lnkd.in": true, "forms.gle": true, "google.com": true, "github.com": true,
	"gmail.com": true, "yahoo.com": true, "outlook.com": true, "hotmail.com": true, "bit.ly": true,
	"wa.me": true, "t.me": true, "instagram.com": true, "youtube.com": true, "x.com": true,
	"twitter.com": true, "notion.so": true, "typeform.com": true, "calendly.com": true,
	"wellfound.com": true, "naukri.com": true, "internshala.com": true, "unstop.com": true,
	"indeed.com": true, "glassdoor.com": true, "tally.so": true, "airtable.com": true, "medium.com": true,
}

// Big employers that never hire through a personal mailbox. A personal address that names one
// of them is impersonation.
var bigBrands = []string{
	"google", "microsoft", "amazon", "meta", "apple", "netflix", "nvidia", "openai", "adobe",
	"oracle", "ibm", "infosys", "tcs", "wipro", "accenture", "deloitte", "cognizant", "capgemini",
	"hcl", "salesforce", "flipkart", "paytm", "zomato", "swiggy", "reliance", "jio", "intel", "cisco",
}

// AuthorInfo is what the scraper knows about who wrote the post.
type AuthorInfo struct {
	Name     string
	Headline string
	URL      string // /in/ for a person, /company/ for a company page
	Verified bool
}

// AssessPost runs the fake-post patterns over a hiring post. emails are the application
// addresses found in it and company is the extracted company name.
func AssessPost(text string, author AuthorInfo, emails []string, company string) model.PostQuality {
	var q model.PostQuality
	lower := strings.ToLower(text)
	minus := func(points int, reason string) {
		q.Points -= points
		q.Minus = append(q.Minus, fmt.Sprintf("%s (−%d)", reason, points))
	}
	plus := func(points int, reason string) {
		q.Points += points
		q.Plus = append(q.Plus, fmt.Sprintf("%s (+%d)", reason, points))
	}

	// Hard signals
	if m := firstUnnegated(feeRe, text); m != "" {
		q.Hard = append(q.Hard, fmt.Sprintf("asks candidates to pay (%q)", m))
	}
	if m := leadFarmRe.FindString(text); m != "" {
		q.Hard = append(q.Hard, fmt.Sprintf("collects leads through comments (%q)", m))
	}
	if m := noInterviewRe.FindString(text); m != "" {
		q.Hard = append(q.Hard, fmt.Sprintf("promises a job without a real process (%q)", m))
	}
	if m := personalDataRe.FindString(text); m != "" {
		q.Hard = append(q.Hard, "asks for ID or bank details")
	}
	if m := DetectJobSeeker(text); m != "" {
		q.Hard = append(q.Hard, fmt.Sprintf("job seeker's post, not an opening (%q)", m))
	}
	if isJobList(text) {
		q.Hard = append(q.Hard, "job-list repost: the author is not the employer")
	}
	if m := chatApplyRe.FindString(text); m != "" {
		if len(emails) == 0 {
			q.Hard = append(q.Hard, "applications only through WhatsApp or Telegram")
		} else {
			minus(10, "asks to apply on WhatsApp or Telegram")
		}
	}

	// Soft signals
	if n := len(roleLineRe.FindAllString(text, -1)); n >= 5 {
		minus(15, fmt.Sprintf("lists %d roles in one post", n))
	}
	if m := trainingRe.FindString(text); m != "" {
		minus(15, fmt.Sprintf("reads like a paid training program (%q)", strings.TrimSpace(m)))
	}
	if m := hypeRe.FindString(text); m != "" {
		minus(5, "hype wording")
	}
	if influencerRe.MatchString(text) {
		minus(10, "job-feed account asking for follows")
	}

	// Positive signals
	if payAmountRe.MatchString(lower) {
		plus(10, "states the pay")
	}
	specifics := 0
	for _, re := range []*regexp.Regexp{durationRe, teamRe} {
		if re.MatchString(text) {
			specifics++
		}
	}
	if len(uniqueLower(stackRe.FindAllString(text, -1))) >= 2 {
		specifics++
	}
	if specifics > 0 {
		plus(5*specifics, "specific about the work")
	}
	if processRe.MatchString(text) {
		plus(5, "clear application process")
	}
	if author.Verified {
		plus(5, "author is LinkedIn verified")
	}

	// Contact checks
	sites := companySites(text)
	for _, e := range emails {
		local, domain, ok := strings.Cut(strings.ToLower(e), "@")
		if !ok {
			continue
		}
		if IsPersonalDomain(domain) {
			if brand := brandIn(local, lower); brand != "" {
				q.Hard = append(q.Hard, fmt.Sprintf("claims to be %s but uses a personal %s address", brand, domain))
				continue
			}
			q.PersonalEmailOK, q.PersonalEmailNote = personalEmailFits(local, author, company, text, sites)
			continue
		}
		// The extracted company often comes from the email domain itself, so compare the domain
		// with what the post says instead.
		if label := domainLabel(domain); len(label) >= 4 {
			if postNames(emailAddrRe.ReplaceAllString(text, " "), lettersOnly(label)) || siteListed(domain, sites) {
				plus(10, "post names the company behind the email domain")
			} else {
				minus(5, fmt.Sprintf("the post never names %s", domain))
			}
		}
		break // only the primary address counts
	}
	return q
}

// firstUnnegated returns the first match of re in text that is not preceded by a negation.
func firstUnnegated(re *regexp.Regexp, text string) string {
	for _, loc := range re.FindAllStringIndex(text, -1) {
		if !negationRe.MatchString(text[:loc[0]]) {
			return strings.TrimSpace(text[loc[0]:loc[1]])
		}
	}
	return ""
}

// isJobList spots posts that list openings at several companies, each with its own link.
func isJobList(text string) bool {
	text = hashtagRe.ReplaceAllString(text, "") // #jobalert is used by real employers too
	if jobListRe.MatchString(text) {
		return true
	}
	return len(listItemRe.FindAllString(text, -1)) >= 3 && len(linkRe.FindAllString(text, -1)) >= 3
}

// personalEmailFits decides whether a Gmail-style address is believable for this post.
func personalEmailFits(local string, author AuthorInfo, company, text string, sites []string) (bool, string) {
	letters := lettersOnly(local)
	for _, tok := range strings.Fields(strings.ToLower(author.Name)) {
		if t := lettersOnly(tok); len(t) >= 3 && strings.Contains(letters, t) {
			return true, "personal email matches the author's name"
		}
	}
	if c := lettersOnly(strings.ToLower(company)); len(c) >= 4 && strings.Contains(letters, c) {
		return true, "personal email carries the company name"
	}
	if founderRe.MatchString(author.Headline) || firstPersonFounderRe.MatchString(text) {
		return true, "posted by a founder"
	}
	if len(sites) == 0 {
		return true, "small company without its own website"
	}
	return false, fmt.Sprintf("post names %s but asks for a personal email", sites[0])
}

// companySites lists company websites named in the post, skipping job boards and social sites.
func companySites(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range websiteRe.FindAllStringSubmatch(text, -1) {
		site := strings.ToLower(m[1])
		if notCompanySite[site] || seen[site] {
			continue
		}
		seen[site] = true
		out = append(out, site)
	}
	// Drop domains that only appear inside an email address.
	var real []string
	for _, s := range out {
		if strings.Contains(strings.ReplaceAll(strings.ToLower(text), "@"+s, ""), s) {
			real = append(real, s)
		}
	}
	return real
}

func siteListed(domain string, sites []string) bool {
	for _, s := range sites {
		if s == domain || strings.HasSuffix(domain, "."+s) {
			return true
		}
	}
	return false
}

func brandIn(local, text string) string {
	for _, b := range bigBrands {
		if strings.Contains(local, b) || strings.Contains(text, b+" is hiring") {
			return strings.ToUpper(b[:1]) + b[1:]
		}
	}
	return ""
}

// domainLabel is the name part of a domain: hr.atomity.de -> atomity.
func domainLabel(domain string) string {
	parts := strings.Split(domain, ".")
	if len(parts) >= 2 {
		return parts[len(parts)-2]
	}
	return domain
}

// postNames reports whether the post mentions the company behind a domain label: the label
// itself ("aidastech" in "AIDAS Tech"), or a word that starts it and covers at least half of it
// ("Flam" for flamapp).
func postNames(text, label string) bool {
	lower := strings.ToLower(text)
	if strings.Contains(lettersOnly(lower), label) {
		return true
	}
	for _, w := range strings.FieldsFunc(lower, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') }) {
		if len(w) >= 4 && strings.HasPrefix(label, w) && len(w)*2 >= len(label) {
			return true
		}
	}
	return false
}

func lettersOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func uniqueLower(list []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range list {
		s = strings.ToLower(s)
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// DetectJobSeeker returns the matched job-seeker phrase if the post appears to be written by
// someone looking for a job rather than recruiting, or "" if it does not.
func DetectJobSeeker(text string) string {
	// Normalize curly apostrophes so "I’m" matches "I'm".
	normalized := strings.ReplaceAll(strings.ReplaceAll(text, "’", "'"), "‘", "'")

	if hiringSelfRe.MatchString(normalized) {
		return ""
	}

	// #OpenToWork and related self-promo hashtags are always job-seeker signals when not actively hiring.
	if m := jobSeekerHashtagRe.FindString(normalized); m != "" {
		return strings.TrimSpace(m)
	}

	if m := jobSeekerStudentRe.FindString(normalized); m != "" {
		return strings.TrimSpace(m)
	}

	if m := jobSeekerContactRe.FindString(normalized); m != "" {
		return strings.TrimSpace(m)
	}

	if m := jobSeekerIntroRe.FindString(normalized); m != "" {
		return strings.TrimSpace(m)
	}

	// Only flag "immediate joiner" when it is not a hiring post asking for one.
	if m := immediateJoinerRe.FindString(normalized); m != "" && !immediateHiringRe.MatchString(normalized) {
		return strings.TrimSpace(m)
	}

	// First-person "I'm looking for a <role>" unless it clearly offers a role ("to join", "for our team").
	if m := jobSeekerRe.FindString(normalized); m != "" && !hiringOfferPhraseRe.MatchString(normalized) {
		return strings.TrimSpace(m)
	}

	return ""
}

// PaymentRequest returns why a reply looks like a fee scam ("asks for a registration fee"), or ""
// when it does not ask the candidate for money or ID documents.
func PaymentRequest(text string) string {
	if m := firstUnnegated(feeRe, text); m != "" {
		return fmt.Sprintf("asks for a fee (%q)", m)
	}
	if m := firstUnnegated(payRequestRe, text); m != "" {
		return fmt.Sprintf("asks for a payment (%q)", m)
	}
	if personalDataRe.MatchString(text) {
		return "asks for ID or bank details"
	}
	return ""
}
