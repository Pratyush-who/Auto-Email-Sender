# Fake and low-quality post detection

How the pipeline decides that a LinkedIn hiring post is worth an email. Each pattern below was
checked against 217 real posts scraped by the app (December 2026). The counts show how often each
one fired.

## 1. Unpaid posts: always skipped (built)

`pipeline.DetectPay(text)` returns `paid`, `unpaid` or `unknown`. Unpaid posts are always skipped:
`Settings.Validate` forces `skip_unpaid = true`, and the pipeline sets it again before filtering.
Posts that never mention pay are `unknown` and still pass.

Rules are checked in this order:

| Order | Rule | Result | Real example |
|---|---|---|---|
| 1 | Says there is no pay | unpaid | "work mode: remote(unpaid)", "stipend: unpaid", "purely for learning" |
| 2 | States an amount | paid | "₹10,000–₹15,000/month", "4–6 LPA", "$49550 – $89300 per year", "EUR 800 monthly" |
| 3 | Pay only later or only if you perform | unpaid | "stipend: based on performance", "top performers will be considered for paid roles" |
| 4 | Says paid, no amount | paid | "type: paid internship", "– paid, 3-month internship", "competitive stipend" |
| 5 | Offers only certificates, LOR or an offer letter | unpaid | "offer letter + completion certificate + LOR", "3 internship certificates" |
| 6 | Nothing about pay | unknown | |

Over the 217 posts: 37 paid, 23 unpaid, 157 unknown. 14 posts that were previously treated as paid
are now unpaid, and 4 of them had drafts (TPT Professionals, two GAO Group posts, GAO Tek writing
intern). Two traps were fixed along the way. "A passion for learning" is not "for learning only".
"Exposure to real projects" is not unpaid.

## 2. Scam and spam patterns (built: `pipeline.AssessPost` in `server/internal/pipeline/quality.go`)

### Hard signals: skip the post and show the reason

| Signal | How it is matched | Seen in the 217 posts | Notes |
|---|---|---|---|
| Asks for money | registration, training, security, certificate, kit or processing **fee / charge / deposit**, "refundable", "pay a fee" | 1, and it was a warning ("Never pay any … fee") | Ignore negations: "never pay", "no fee", "free of cost". Fees usually come after selection, so the same check also runs on replies (section 4). |
| Lead farming instead of hiring | comment "Interested", "comment your email", "drop your email below" | 4 | Pure lead or follower collection. |
| Apply only through chat | wa.me/, t.me/, "apply on WhatsApp", "Telegram channel" | 2 | Only when there is no other contact. A phone number next to an email is fine. |
| Job-list repost | "Top Jobs & Internships", "jobs alert", "vacancy checked on", or 3+ numbered items with 3+ links. Hashtags are ignored (#jobalert is common on real posts) | 1 drafted: Beastlife | The poster is not the employer, and the email belongs to someone else. |
| Job seeker's post | "I'm actively looking for … opportunities", "I'm a final-year student … looking", #OpenToWork. Ignored when the post says "we're hiring", "I'm hiring" or "join our team" | 4, and 3 of them had drafts | The regex extractor treated these as hiring posts, so the app was emailing other job seekers. |
| Hiring without a process | "no interview", "direct selection", "instant offer" | 0 | Common in scam DMs, rare in posts. Cheap to check. |
| Asks for ID or bank details | Aadhaar, PAN card, bank details, passport copy, OTP | 0 | Same as above. |

### Soft signals: lower the score

| Signal | How it is matched | Seen | Points |
|---|---|---|---|
| Many unrelated roles in one post | 5+ bullet lines with role words across unrelated fields (finance, marketing, AI…) | 21 (3 drafted: GAO Group, TPT) | −15 |
| Training sold as a job | enroll, course, bootcamp, cohort, "batch 1", limited seats | 6 | −15 |
| Hype with no detail | "golden opportunity", "big hiring alert", "hurry", "urgent hiring" | 3 | −5 |
| Influencer post | "follow me for more jobs", "follow our page for updates" | 3 | −10 (the author is usually not the employer) |
| The post never names the email's company | `recoillife.com` for a post about TenseAI; staffing agencies posting for clients | 8 | −5 (could be a parent company). The extracted company often comes from the email domain itself, so the check reads the post text instead. "Flam" counts for flamapp.com |

### Not signals (look suspicious, but real posts use them)

- **"Tag someone who'd be a fit" / "please share"**: used by Chiral AI, FortyGuard and other real employers.
- **The word "certificate"**: real posts say things like "we aren't looking for people who just want a certificate". It only counts when it is offered *instead of* pay (section 1, rule 5).
- **WhatsApp in the text**: fine when there is also an email or a form.

### Positive signals: raise the score

| Signal | Points |
|---|---|
| States an amount (from `DetectPay`) | +10 |
| Specific work: names a stack, a team, a product or a duration | +5 each, up to +15 |
| Clear process: a required subject line, a deadline, "send resume + GitHub" | +5 |
| The post names the company behind the email domain | +10 |
| Author is LinkedIn verified | +5 |

## 3. Personal email from a founder

Small startups often hire through a founder's Gmail, so a Gmail address is not suspicious on its
own. Today the verifier gives −25 for any personal email. That changes to a **consistency check**:

**Gmail is fine (0 points)** when any of these holds:
- The post is written by a person (`/in/` profile, not a `/company/` page) and the email's local
  part matches the author's name. `tulikaanand05@` matches "Tulika Anand"; a startup name in the
  local part such as `fixingdots.hr@` also counts.
- The post or author headline says founder, co-founder, CEO or CTO.
- The company has no website of its own anywhere in the post.

**Gmail is a red flag** when:
- The post names a company website or domain (`www.gaotek.com`, `@gaotek.com`) but asks you to
  email a Gmail address. −25.
- A big brand is hiring through Gmail ("Google is hiring, send to googlecareers.hr@gmail.com").
  That is impersonation, so it's a hard skip.

This needs the author's headline and profile type from the scraper (section 5).

## 4. Fee requests in replies

Fee scams usually start after a "you're selected" email, not in the post. When mailbox sync
stores a reply, run the same money and ID checks on it (fee, UPI, "pay ₹", bank details, Aadhaar).
If one matches, mark the thread **Suspicious: asks for payment** in Replies and send no automatic
follow-up.

## 5. Code (status)

| Step | Where | What |
|---|---|---|
| 1 ✅ | `server/internal/pipeline/pay.go` | `DetectPay`, tested on real phrases; unpaid always skipped |
| 2 ✅ | `server/internal/pipeline/quality.go` | `AssessPost(text, author, emails, company) Quality{Hard, Soft, Positive []string; Points int}` with every pattern above as named regexes, each with a short reason |
| 3 ✅ | `server/internal/pipeline/quality_test.go` | One test case per pattern from the real posts above, including the traps |
| 4 ✅ | `pipeline.go` step 4b | Run `AssessPost` after extraction, before the network checks. Hard signal → `status=skipped`, `skip_reason="Scam pattern: asks for a fee"`. Otherwise store the result in `extracted.quality` (JSONB, no migration) |
| 5 ✅ | `pipeline.applyQuality`, `verifier.go` | Add `Quality.Points` to the trust score. Replace the flat −25 for personal email with the consistency check (section 3) |
| 6 ✅ | `worker/src/parser.js` | Also scrape the author's headline, profile type (`/in/` or `/company/`) and LinkedIn verified badge. Pass them to the server as `author_headline`, `author_url`, `author_verified` |
| 7 ✅ | `server/internal/mailbox/sync.go`, `repo.go` | Run the money and ID checks on new replies and flag the thread (section 4) |
| 8 ✅ | `src/auto/AutoPage.jsx`, `RepliesTab.jsx` | Show the quality reasons on each post ("+ states stipend", "− 6 unrelated roles") so you can see why it passed or was skipped |
| 9 ✅ | Settings | Keep `trust_threshold`. Add nothing else: hard signals always skip, soft ones feed the score |

Also fixed: the verifier cached its result per email domain, so every gmail.com post reused the
first Gmail post's company summary and red flags. Personal domains are no longer cached.

Replaying the check over the 217 saved posts: of the 42 posts with an email, 5 are skipped as fake
(3 job seekers, 1 comment-for-leads post, 1 job list), 9 as unpaid, and 28 pass.

Optional later: domain age from RDAP (`https://rdap.org/domain/<domain>`). A domain registered in
the last 90 days that asks for applications is a common scam setup (−20).

## 6. Searching better

Search can cut fake posts before they are scraped. LinkedIn content search supports `AND`, `OR`,
`NOT`, quotes and brackets:

```
("AI intern" OR "ML intern" OR "AI engineer intern") AND (stipend OR paid) NOT certificate NOT "registration fee" NOT "top jobs"
```

Use the **Past week** or **Past 24 hours** date filter so posts are fresh.
