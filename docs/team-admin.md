# Morana Manifold Ops: team admin guide

For the person who buys the Team plan and sets it up for everyone else. Seller: Rift Root LLC. Everything below is at https://manifold.riftroot.com.

Team is $39 per seat per month or $390 per seat per year. Every seat gets the Pro features plus Ops (the shared queue and lessons), and 250 research credits a month per seat, pooled on the team account. Nonprofits get Team at half price: ask for the discount before you buy.

## 1. Buy seats

1. Open `https://manifold.riftroot.com/checkout/team?seats=N`, with `N` the number of people. You can start with fewer seats than people and add more later.
2. Pay in the checkout. You land on a page that shows your licence key and the install steps. The same key is in the receipt email and the billing portal. You are the team's admin: keep the key, it is the team account's own licence.
3. Change the seat count, the plan or the payment details at any time from the billing portal (`morana portal` or the link in the receipt).

Seats are the cap. The team cannot have more members than paid seats. Until the first Team order is processed, the seat list refuses with "no paid seats".

## 2. Add members

Only an admin can manage seats: the account owner, or a member added with the `admin` role. Members cannot.

```sh
# add a seat by email (role is member by default; admin can manage seats too)
curl -sS -X POST https://manifold.riftroot.com/v1/team/members \
  -H "Authorization: Bearer $TEAM_LICENCE" -H 'content-type: application/json' \
  -d '{"email":"ann@example.com"}'

# list seats and the seat limit
curl -sS https://manifold.riftroot.com/v1/team/members -H "Authorization: Bearer $TEAM_LICENCE"

# remove a seat, which frees it for someone else
curl -sS -X DELETE https://manifold.riftroot.com/v1/team/members/ann%40example.com \
  -H "Authorization: Bearer $TEAM_LICENCE"
```

`$TEAM_LICENCE` is the licence key from step 1. Emails are stored in lower case. Adding past the seat limit answers 409 `seat_limit`; add seats in the billing portal first.

The member list is the record of who may hold a seat. Each member gets their own licence by signing in on their machine once: the plugin or `morana` shows a code, they open the link, and confirm. Their licence belongs to your team, so their queue and lessons are your team's.

## 3. Install the plugin for the team

### Claude Cowork

1. In Cowork, open the plugin marketplace settings and add the marketplace `riftroot/morana-manifold`.
2. Install **Morana Manifold Ops**. Admins can make it available to the whole organisation from the same screen.
3. Each member signs in once when Cowork asks to connect to Morana Manifold (an OAuth sign-in in the browser).

### Claude Code

Each person runs, once:

```
/plugin marketplace add riftroot/morana-manifold
/plugin install morana-manifold-ops
```

To install it for everyone who opens a project, commit this to the project's `.claude/settings.json`:

```json
{
  "extraKnownMarketplaces": {
    "morana-manifold": { "source": { "source": "github", "repo": "riftroot/morana-manifold" } }
  },
  "enabledPlugins": { "morana-manifold-ops@morana-manifold": true }
}
```

On first use Claude Code opens the browser for the sign-in. Check it worked with `/mcp`: the `morana-manifold` server shows as connected.

## 4. What the team gets

- `/morana-manifold-ops:next` claims the oldest open task in the repository, atomically, so two people never get the same one.
- `/morana-manifold-ops:done <id> <proof>` closes it. Proof is required: a commit, a pull request, test output or a URL.
- `/morana-manifold-ops:lesson add <title>` records a lesson; `/morana-manifold-ops:lesson <words>` searches them.
- Tasks are added with the `queue_add` tool (ask Claude to add one), and appear for every seat.
- `/morana-manifold-ops:run [n]` works up to n tasks (default 1) with nobody watching: it claims each one, does it, and closes it with proof, or files what is left.

### Scheduled runs

To have the queue worked on a schedule, schedule `/morana-manifold-ops:run` in your own Claude account: a scheduled task in Claude Cowork, or `/schedule` in Claude Code. The run uses the seat of the person who scheduled it and counts against that account's Claude usage. Morana Manifold keeps the queue and the lessons; it does not start runs itself and has no timer of its own.

Everyone on the team sees one queue and one lesson library per team. A solo or Pro licence has its own and never sees yours.

## Problems

- "no paid seats" when adding a member: the Team order has not been processed yet, or the plan lapsed. Check the billing portal.
- 403 `not_admin`: only the account owner or an admin member can manage seats.
- A member sees an empty queue: their licence is not on your team. Remove the seat, add it again, and have them sign in again.
