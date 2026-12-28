package pipeline

import "testing"

// Phrases taken from real LinkedIn posts.
func TestDetectPay(t *testing.T) {
	cases := map[string]string{
		"work mode: remote(unpaid) job type: internship":                                  PayUnpaid,
		"internship type: virtual & unpaid ⏰ working hours: flexible":                     PayUnpaid,
		"role: ai content creator intern location: pan india stipend: unpaid":             PayUnpaid,
		"3 months (extendable) 💰 unpaid 🎓 final-year students":                            PayUnpaid,
		"duration: 3 months • stipend: based on performance • working days: 6":            PayUnpaid,
		"possibility of paid continuation based on performance and business requirements": PayUnpaid,
		"top performers will be considered for paid roles as the company grows":           PayUnpaid,
		"duration: 1 month 📜 offer letter + completion certificate + lor":                 PayUnpaid,
		"perks: real-world ai writing experience + 3 internship certificates":             PayUnpaid,
		"remote working flexibility. internship completion certificate.":                  PayUnpaid,
		"5 openings • fully remote • ₹10,000–₹15,000/month built a full-stack app":        PayPaid,
		"– in person, bengaluru – paid, 3-month internship – 2 openings":                  PayPaid,
		"duration: 3–6 months type: paid internship you'll work with":                     PayPaid,
		"💰 stipend: up to ₹30,000/month, based on candidature":                            PayPaid,
		"stipend - 30,000 - 50,000/month location - bengaluru":                            PayPaid,
		"paid onsite role with a eur 800 monthly net stipend":                             PayPaid,
		"💰 salary: $49550 - $89300 per year":                                              PayPaid,
		"💰 salary: 4–6 lpa":                                                               PayPaid,
		"paid, with a fixed stipend, milestone-based incentives and a certificate":        PayPaid,
		"perks competitive stipend hands-on experience with live projects":                PayPaid,
		"we're hiring 10 paid interns to join haeli-x":                                    PayPaid,
		"compensation: ₹15,000 per month key responsibilities":                            PayPaid,
		"looking for interns with python skills. send your resume to jobs@acme.com":       PayUnknown,
		"a passion for learning and building. who can apply? students":                    PayUnknown,
		"this internship is purely for learning and exposure":                             PayUnpaid,
		"you will get exposure to real client projects":                                   PayUnknown,
	}
	for in, want := range cases {
		if got := DetectPay(in); got != want {
			t.Errorf("DetectPay(%q) = %q, want %q", in, got, want)
		}
	}
}
