package pipeline

import (
	"regexp"
	"strings"
	"unicode"
)

// roleWord is a word that ends a job title.
const roleWord = `(?:internships?|interns?|engineers?|developers?|scientists?|analysts?|researchers?|trainees?|architects?|writers?|designers?|specialists?|associates?)\b`

var (
	// "Position: AI & IoT Research Intern", "Role - ML Engineer"
	roleLabelRe = regexp.MustCompile(`(?im)\b(?:position|role|job\s*title|opening|designation)\s*[:：\-–—]\s*([^\n|•,;!()\[\]]{3,70})`)
	// "We're hiring | AI/ML Intern", "Hiring for AI Engineer Intern / Trainee", "is hiring Python Interns"
	hiringRoleRe = regexp.MustCompile(`(?i)\bhiring\b\s*(?:for\s+)?(?:[:：\-–—|!]\s*)*(?:an?\s+|the\s+|our\s+)?((?:[\p{L}\d/&+.#'’-]+\s+){0,5}?` + roleWord + `(?:\s*[/–-]?\s*` + roleWord + `)*)`)
	roleWordRe   = regexp.MustCompile(`(?i)^` + roleWord + `$`)
	spacesRe     = regexp.MustCompile(`\s+`)
	// Short asides inside titles: "Machine Learning (ML) Intern".
	asideRe = regexp.MustCompile(`\s*\([A-Za-z/&]{1,8}\)`)
)

// Leading words that describe the candidate or the offer, not the job title.
var roleFiller = map[string]bool{
	"female": true, "male": true, "paid": true, "unpaid": true, "remote": true, "virtual": true,
	"new": true, "talented": true, "passionate": true, "fresher": true, "freshers": true,
	"multiple": true, "our": true, "a": true, "an": true, "the": true, "two": true, "three": true,
	"four": true, "five": true, "enthusiastic": true, "motivated": true, "role": true, "job": true,
	"position": true, "opening": true, "designation": true, "for": true, "hiring": true,
}

// Words that show a match is part of a sentence, not a job title.
var roleSentenceWords = map[string]bool{
	"looking": true, "seeking": true, "for": true, "we": true, "our": true, "is": true, "are": true,
	"to": true, "with": true, "who": true, "you": true, "your": true, "join": true,
}

// Words that show the match is a heading, not a title ("Internship Opportunities", "Big hiring alert").
var roleJunk = []string{"opportunit", "priority", "alert", "erasmus", "program", "exciting", "urgent", "openings", "roles"}

var roleAcronyms = map[string]string{
	"ai": "AI", "ml": "ML", "llm": "LLM", "nlp": "NLP", "cv": "CV", "iot": "IoT", "ui": "UI", "ux": "UX",
	"qa": "QA", "ios": "iOS", "genai": "GenAI", "mlops": "MLOps", "r&d": "R&D", "seo": "SEO", "api": "API",
	"devops": "DevOps", "sde": "SDE", "it": "IT", "hr": "HR",
}

var roleSingular = map[string]string{
	"interns": "Intern", "internships": "Intern", "internship": "Intern", "engineers": "Engineer",
	"developers": "Developer", "scientists": "Scientist", "analysts": "Analyst", "researchers": "Researcher",
	"trainees": "Trainee", "architects": "Architect", "writers": "Writer", "designers": "Designer",
	"specialists": "Specialist", "associates": "Associate",
}

// DetectRole reads a job title such as "AI/ML Intern" from a hiring post. It returns "" when the
// post names no specific title (for example only "we're hiring interns").
func DetectRole(text string) string {
	text = asideRe.ReplaceAllString(text, "")
	for _, re := range []*regexp.Regexp{roleLabelRe, hiringRoleRe} {
		for _, m := range re.FindAllStringSubmatch(text, 5) {
			if role := cleanRole(m[1]); role != "" {
				return role
			}
		}
	}
	return ""
}

func cleanRole(raw string) string {
	raw = strings.TrimFunc(raw, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	words := strings.Fields(spacesRe.ReplaceAllString(raw, " "))
	for len(words) > 0 && (roleFiller[strings.ToLower(words[0])] || isNumber(words[0])) {
		words = words[1:]
	}
	for _, w := range words {
		if roleSentenceWords[strings.ToLower(w)] {
			return ""
		}
	}
	// A label match can run past the title ("Data Analyst Location"): stop at the last role word.
	last := -1
	for i, w := range words {
		if roleWordRe.MatchString(strings.Trim(w, ".,!:;")) {
			last = i
		}
	}
	if last < 0 || len(words) > 8 {
		return ""
	}
	words = words[:last+1]
	if len(words) == 1 {
		return "" // just "Interns" or "Engineer": not specific enough
	}
	lower := strings.ToLower(strings.Join(words, " "))
	for _, j := range roleJunk {
		if strings.Contains(lower, j) {
			return ""
		}
	}
	for i, w := range words {
		words[i] = roleCase(w)
	}
	if s, ok := roleSingular[strings.ToLower(words[len(words)-1])]; ok {
		words[len(words)-1] = s
	}
	return strings.Join(words, " ")
}

// roleCase fixes the case of one title word: "AI/ML", "Engineer", "IoT".
func roleCase(w string) string {
	parts := strings.Split(w, "/")
	for i, p := range parts {
		lp := strings.ToLower(p)
		if a, ok := roleAcronyms[lp]; ok {
			parts[i] = a
			continue
		}
		if p == strings.ToUpper(p) || p == lp {
			r := []rune(lp)
			if len(r) > 0 {
				r[0] = unicode.ToUpper(r[0])
			}
			parts[i] = string(r)
		}
	}
	return strings.Join(parts, "/")
}

func isNumber(w string) bool {
	w = strings.Trim(w, "()+#.")
	if w == "" {
		return false
	}
	for _, r := range w {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
