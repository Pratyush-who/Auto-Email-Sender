package pipeline

import "testing"

func TestDetectRole(t *testing.T) {
	cases := map[string]string{
		"🚀 WE’RE HIRING | AI/ML INTERN 🤖 Are you passionate":                          "AI/ML Intern",
		"🚀 WE ARE HIRING – AI INTERN! Company Name: Fixing Dots":                      "AI Intern",
		"A golden opportunity! Position: AI Interns (3) Location: Ahmedabad":          "AI Intern",
		"🚀 We’re Hiring | Full-Stack AI Engineer Intern Want to build":                "Full-Stack AI Engineer Intern",
		"🚀HIRING | MACHINE LEARNING (ML) INTERN | 2026":                               "Machine Learning Intern",
		"🚀 We’re Hiring: AI/ML Engineer Intern 📍 Location: Austin":                    "AI/ML Engineer Intern",
		"Hiring | AI Intern at Flam Bangalore | Work From Office":                     "AI Intern",
		"Burnett Brucke Pvt. Ltd. is hiring Python Interns & AI/ML Interns in Indore": "Python Intern",
		"📢 We're Hiring | Founder's Office Intern (AI & Business Operations)":         "Founder's Office Intern",
		"We’re Hiring: Virtual AI Technical Writing Intern! 💻":                        "AI Technical Writing Intern",
		"Hiring for AI Engineer Intern / Trainee Team: Core Engineering":              "AI Engineer Intern / Trainee",
		"🚀 We’re Hiring: AI Agent Development Interns | CrazyChiefs":                  "AI Agent Development Intern",
		"WE'RE HIRING: AI DEVELOPER INTERN | TenseAI":                                 "AI Developer Intern",
		"🚀 WE'RE HIRING | AI DATA ENGINEER INTERNS Gaura Nitai":                       "AI Data Engineer Intern",
		"🚀 WE'RE HIRING! | AI & IoT RESEARCH INTERN 🌍 Company: GAO":                   "AI & IoT Research Intern",
		"🚀 We're Hiring: AI/ML Engineer 2 – Intern 📍 Location":                        "AI/ML Engineer",
		"🚀 We're hiring female interns at Aqvero Technologies!":                       "",
		"The Bubble AI is hiring interns for multiple roles in WordPress, SEO":        "",
		"🚀 We’re Hiring at Growth Nova AI | Internship Opportunities":                 "",
		"WE'RE HIRING! | HIGH-PRIORITY INTERNSHIP OPPORTUNITIES The GAO Group":        "",
		"📢 We're Hiring - Erasmus+ Internship Opportunities at SkyHarvest!":           "",
		"We're hiring 4 ML Interns for our lab":                                       "ML Intern",
		"Hiring | Role: AI/ML Intern | Remote":                                        "AI/ML Intern",
		"Hiring Manager looking for talented intern for our team":                     "",
		"Looking for a great teammate. DM me.":                                        "",
	}
	for in, want := range cases {
		if got := DetectRole(in); got != want {
			t.Errorf("DetectRole(%q) = %q, want %q", in, got, want)
		}
	}
}
