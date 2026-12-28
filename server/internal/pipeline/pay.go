package pipeline

import (
	"regexp"
	"strings"
)

// Pay status values stored on a post.
const (
	PayPaid    = "paid"
	PayUnpaid  = "unpaid"
	PayUnknown = "unknown"
)

var (
	// Says outright that there is no pay.
	unpaidRe = regexp.MustCompile(`(?i)\bunpaid\b|\bno\s+stipend\b|\bwithout\s+(?:any\s+)?(?:pay|stipend)\b|\bzero\s+stipend\b|\bnon[- ]paid\b|\bvolunteer(?:ing)?\s+(?:role|position|basis|internship)\b|\b(?:purely|only|just)\s+for\s+(?:the\s+)?(?:exposure|experience|learning)\b|\bfor\s+(?:the\s+)?(?:exposure|experience|learning)\s+(?:only|purposes?)\b|\bstipend\s*[:\-–]?\s*(?:nil|none|n/?a|0)\b`)
	// Pay only later or only if you perform: treated as unpaid.
	conditionalPayRe = regexp.MustCompile(`(?i)\bstipend\s*[:\-–]?\s*(?:will\s+be\s+)?(?:based\s+on|depending\s+on|subject\s+to)\s+(?:your\s+)?performance|\bperformance[- ]based\s+(?:stipend|pay)|\b(?:considered|eligible|chance|possibility|opportunity)\s+(?:for|of)\s+(?:a\s+)?paid\b|\bpaid\s+(?:continuation|roles?|positions?|opportunit\w*)\b[^.\n]{0,60}\b(?:based\s+on|after|depending|as\s+the\s+company)`)
	// A stated amount: ₹10,000/month, $49550, 4–6 LPA, EUR 800 monthly.
	payAmountRe = regexp.MustCompile(`(?i)(?:₹|\brs\.?\s?|\binr\s?|\$|€|£|\beur\s?|\busd\s?)\s?\d|\b\d[\d,.]*\s?k?\s*(?:/|per\s+|a\s+)(?:month|mo|year|yr|annum)\b|\b\d+(?:\.\d+)?\s?(?:–|-|to)?\s?\d*(?:\.\d+)?\s?lpa\b|\bctc\b`)
	// Says it is paid without an amount.
	paidRe = regexp.MustCompile(`(?i)\bpaid\s+(?:internships?|interns?|roles?|positions?|onsite|remote|opportunity|program)\b|\btype\s*[:\-–]\s*paid\b|[–•|-]\s*paid\s*[,–•|]|\bpaid\s*,\s*\d|\b(?:competitive|fixed|monthly|attractive|good)\s+(?:stipend|pay|salary|compensation)\b|\bstipend\s*[:\-–]?\s*(?:up\s+to|upto|of)?\s*(?:₹|rs|inr|\$|\d)|\bstipend\s+(?:provided|offered|included)\b|💰\s*paid\b`)
	// Perks that stand in for pay in internship mills.
	certificatePerkRe = regexp.MustCompile(`(?i)\b(?:internship\s+|completion\s+|training\s+)?certificates?\b|\bletter\s+of\s+recommendation\b|\blor\b|\bexperience\s+letter\b`)
)

// DetectPay reads whether a hiring post pays. Explicitly unpaid posts, pay that depends on
// performance or comes later, and posts that offer only certificates or an LOR are unpaid. Posts
// that never mention pay are unknown.
func DetectPay(text string) string {
	t := strings.ToLower(text)
	switch {
	case unpaidRe.MatchString(t):
		return PayUnpaid
	case payAmountRe.MatchString(t):
		return PayPaid
	case conditionalPayRe.MatchString(t):
		return PayUnpaid
	case paidRe.MatchString(t):
		return PayPaid
	case certificatePerkRe.MatchString(t):
		return PayUnpaid
	}
	return PayUnknown
}
