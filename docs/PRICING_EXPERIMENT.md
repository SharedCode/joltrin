# Pricing and trial experiment plan

Status: proposal. Nothing here is shipped. Self-serve checkout is switched off on the public site, and Pro Governance is offered to design partners by request (see [MONETIZATION_AND_TIERS.md](MONETIZATION_AND_TIERS.md)).

## The idea

Offer a free trial to everyone, then charge a small recurring amount, and test a lower entry price than $49 per team per month.

## What the card fees say about weekly billing

Stripe's standard US card pricing is 2.9% plus $0.30 per charge (confirm the current rate in the Stripe dashboard before relying on it). On a weekly plan that fixed $0.30 is charged every week.

| Plan | Charge | Fee | Share of revenue lost to fees |
|---|---|---|---|
| $1 per week | $1.00 | $0.33 | 33% |
| $2 per week | $2.00 | $0.36 | 18% |
| $9 per month | $9.00 | $0.56 | 6% |
| $49 per month | $49.00 | $1.72 | 3.5% |

Weekly billing at $1 to $2 gives away a fifth to a third of revenue before hosting or support. A monthly price in the single digits keeps most of the revenue and still reads as a low-risk purchase. Recommendation: test monthly plans, not weekly.

## Variants to test

| Variant | Trial | Price after trial | Question it answers |
|---|---|---|---|
| Control | none | $49 per team per month | Baseline conversion from the current page |
| A | 14 days, card required | $49 per team per month | Does a trial lift paid conversion? |
| B | 14 days, card required | $9 per month for one user, $49 per team | Does a low entry plan pull in individuals who later grow into teams? |

Card required at trial start (Stripe `trial_period_days`) keeps trial abuse and support load down. A no-card trial can be a fourth variant if A shows low trial starts.

The checkout code supports variant A. Set `STRIPE_TRIAL_DAYS` (1 to 90) and new Pro checkouts get that many free days, with the card collected up front. Unset or invalid means no trial, which is the control. The page copy does not mention a trial yet, so change it in the same release that sets the variable.

## Hypotheses and the numbers to record

Fill each cell from real traffic. Do not publish targets or results until they are measured.

| Metric | Definition | Source |
|---|---|---|
| Visitor to signup | trial or checkout starts / unique visitors | site analytics plus Stripe |
| Signup to activation | accounts that run a first gated step / signups | product events (to be added) |
| Trial to paid | paid subscriptions / trial starts | Stripe |
| Paid retention | paid at month 3 / paid at month 0 | Stripe |
| Cost per account | hosting plus support minutes per active account | infra bills (to be measured) |
| Gross margin | (revenue - fees - cost per account) / revenue | derived |

Decision rule: ship a variant only if its trial-to-paid rate times price beats the control on revenue per visitor over the same period, with enough traffic to tell the difference. Until there is traffic, run the design-partner path and talk to buyers.

## Gates before any billing change goes live

1. Entitlement enforcement: a trial account gets exactly the Pro capabilities, and a lapsed trial loses them (tests in `governance/`).
2. Webhook handling for `customer.subscription.trial_will_end`, `invoice.payment_failed`, `customer.subscription.updated` and `customer.subscription.deleted`, each with a signed-event test.
3. Upgrade, downgrade and cancel behavior through the Customer Portal.
4. Clear pricing, trial length and cancel path on the page, and a trial-end email.
5. Gerard approves the price and trial terms. No Stripe product, price or live-mode change happens without that.

## Not claimed

No conversion rates, revenue, user counts or willingness-to-pay figures exist yet. This plan is how to get them.
