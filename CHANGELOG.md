# Changelog

## Unreleased

<!-- Add your line between two older ones, not at the top. Two PRs that add a line in the same spot conflict, and the second cannot auto-merge. -->

- `gate-serve --step-caller STEP=SPIFFE_ID` limits who may run a step, so an agent behind Istio cannot approve its own work. The caller comes from the mutual TLS certificate Istio checked. `examples/gate-sidecar/istio-demo.sh` shows it on kind, and CI now runs that demo. `gate-serve` also accepts `--flag=value`.

## v5.21.2

A security release for the HTTP server, OIDC logins and person confirmations. Please update.

Changes in behavior:

- GitHub OIDC logins need `JOLTRIN_OIDC_GITHUB_ALLOWED_OWNERS`, the list of repository owners allowed to sign in.
- Simulated checkout needs an admin session or `STRIPE_SIMULATE=true`.
- Admin and setup routes need the Admin role. A user named root has no extra rights without it.
- OIDC logins need a signing key or the provider JWKS, the `exp` and `aud` claims, and a `state` from authorize.
- An access token stops working when its session is removed. There is a logout route.
- Repeated failed logins lock the account and the client IP for 15 minutes. Behind a proxy, start the server with `-trust-proxy-headers` or set `JOLTRIN_TRUST_PROXY_HEADERS=true`. The Azure template sets it.
- A person confirmation is good for one run of its step.
- A step stops when its audit record cannot be written.
- Passwords and keys in request bodies no longer reach the debug log.

Also in this release:

- Everyone who buys Pro on the site gets their own billing record, with email and team name. Before, a second buyer overwrote the first, and one cancellation could cancel another buyer's plan. A checkout that was not paid no longer counts as Pro.
- Added Gatekeeper, a puzzle game at joltrinhq.com/play/ decided by the `verify` package in WebAssembly, and an opt-in "Control an agent" round on the homepage.
- Go programs can encrypt a new database at rest: set `Encryption` in the database options. Keys and values are encrypted on disk and in Redis. Store names, descriptions, schema, custom data, the registry and logs are not. It is off by default, and refused with Cassandra. See [Encryption at Rest](docs/CONFIGURATION.md#encryption-at-rest).
- The install script no longer exits 1 on a machine with no agent CLI, such as a Dockerfile or CI step. The install worked, so it now succeeds.

## v5.21.1

A small release: the storage engine and the guards do the same as in v5.21.0.

- The Python, C# and Rust packages have the number of the release. They stayed at 5.17.0 from v5.18.0 to v5.21.0, so `pip install` of a newer file kept the old engine. A test now fails when the numbers differ.
- New versions of the Go modules: `adapters/redis`, `adapters/cassandra`, `adapters/nats`, `infs`, `incfs`, `jsondb`, `search` and `ai` are at v0.2.0 and use v5.21.0. Before, `go get` gave the code from v0.1.0, without the fixes made since. The main module asks for them too.
- The crash tests in `infs/integrationtests` compile again and run in CI. They check that a commit that returned success is still there after a crash.
- Guide pages and the 404 page on joltrinhq.com fade in like the other pages, without an error in the browser console.

## v5.21.0

### Storage engine

- The storage engine finds a registry record again after its neighbor was deleted. Before, a delete could fail and leave the record behind, and an update could write a second copy, so the old version came back after a delete. The file format is the same.
- Getting Started and the README say to run `go mod tidy`. With only `go get` the first build stopped with "missing go.sum entry". The storage engine page shows how to use the engine in a Go program.
- Streaming data stores read back every value. Before, a value longer than about 500 bytes came back again and again, and the values after it were never reached.
- JSON stores with map keys and no index specification tell keys with different fields apart. Before, when the first key had fewer fields, saving `{city, zip}` could overwrite `{city}`.
- A store can be named or described as `count` or `timestamp`. Before, the first commit wrote the new count over another field of the store's info file, and the store could not be opened again in some cases.
- Stopping an agent no longer loses the last episodes of its short-term memory. Before, the open batch failed to commit and the queue was dropped.
- Removing an item no longer deletes the value of the item next to it, in stores that keep values in their own files. Removes in a store set up for big values are saved when nothing else changed, and when the commit has to retry.
- A commit that has to retry because of another transaction keeps the latest value. Before, an item added and then updated in one transaction got its first value back, and in a store for big values so did any updated item. The commit returned no error.
- Python, Java and C# programs no longer print your keys in the log. Every `find` with a plain key wrote that key, for example an email, at the default level. Creating a store or a Java `Context` is quiet too.
- `Begin` no longer crashes the program when another transaction ends at the same moment. It lists the log folder to look for crashed commits, and a log that was removed in between caused a panic.
- With `LeafLoadBalancing` on, adding items after removes no longer puts keys out of order, where `Find` could miss them.
- `Begin` no longer panics, or asks for a failover, when it repairs a commit that a crash cut off and one of its nodes was deleted since. The log of a commit with a step over 64 KB, about 1,500 items, can be read back.
- Rolling back a transaction that added big values also removes the stores it created, deletes the value files it wrote, and no longer deletes the value file of an item it updated in another store.
- Go programs find their own map keys again after a restart. A key with an `int`, a UUID or a time was saved as JSON and came back as another type, so a lookup could return the item of another key, and a save could overwrite it. A key that JSON cannot hold, like `NaN` or a channel, is refused before anything is added.
- A crash in the middle of a commit is cleaned up again. Since December 13, 2025 that cleanup never ran, so a store could refuse new keys or show a wrong count after a crash. It never deletes a store or a node that others use.

### Guards and setup

- A backup counts only for the database it was made from. Before, `pg_dump other` and a check let `dropdb prod` through, and one backup covered every later drop in the session. A schema-only or one-table dump does not count for the whole database either. The check has to read that backup too: `pg_restore --list old.dump` no longer counts for a backup in `b.dump`. When a name is not plain text, for example `$DB`, nothing changes.
- `testguard` no longer blocks a commit that moves a validation line from one file to another file of the same type. It lists the move and asks you to check it still runs. A line that is only removed still blocks.
- The next step that `demo`, `status` and `report` print runs when you paste it. The installer does not change your PATH, so the bare name gave "command not found". The installer also tries a download again after a server error or a timeout.
- The Gemini review gate knows that Go regular expressions do not backtrack. Before, it blocked pull requests for slow patterns that Go cannot have, and a dispute did not help.
- The git check says why it stopped a commit. When the program it runs was moved or deleted, it said a test was removed. Now it says the program is gone and how to put it back. Run `sop-mcp-server testguard --install-hook` again to get the new hook.
- The `rm` guard looks at every path. Before, it read only the first one, so `rm -rf build ~` ran. It also knows `/opt`, `/root`, `/usr/local` and `~name`, and no longer stops `rm -rf "$HOME"/project/dist`. The force push guard knows `refs/heads/main` and `main` in quotes.
- `setup --observe` with no agent installed says to run `setup --observe` again. Before, it said `setup --apply`, which starts refusing. Other flags are kept too, and the installer names both commands when it skips setup.
- A framework's database reset that names production waits for a checked backup: `RAILS_ENV=production rails db:drop`, `artisan migrate:fresh --env=production`, `prisma migrate reset` with `.env.production`, `mix ecto.drop`, `manage.py flush`, `supabase db reset --linked` and `heroku run rails db:reset`. The same commands on a local database run as before.
- A blocked command names the next steps for the tool you used: `gcloud`, `mongosh`, `aws`, `tofu`, `pulumi` or `cdk`. Before, it showed `pg_dump` or `terraform` whatever you ran, and agents on Cloud SQL and MongoDB often gave up.
- `sop-mcp-server uninstall` takes Joltrin out of every agent and out of this repo's git check, and keeps your other settings. `--print` lists what it would remove. An agent may not run it.
- More deletes with no way back wait for a person: a whole EKS, GKE or AKS cluster, a repo through `gh api -X DELETE`, `kubectl delete pvc --all`, an OpenShift project, `heroku pg:reset`, `fly apps destroy`, `wrangler d1 delete` and an AWS secret deleted without recovery.
- `setup` ends with a line for your `CLAUDE.md` or `AGENTS.md` that tells the agent to run the steps a block names. Without it, some agents stopped at the block because nobody had asked for a backup.
- `setup` keeps long numbers in your agent settings as they are. Before, a number of more than about 16 digits was rounded.
- When an agent runs several commands at once, all of their steps count. Before, the command hook and `gate` could keep only the last one, so a step that did run was reported as missing.
- `setup` now refuses risky shell commands in Codex and Gemini CLI too, as it already did in Claude Code. Before, those two needed `--codex-hook` or `--gemini-hook`. Run `setup` again to turn it on, and trust the changed hook when the agent asks. `--warn`, `--observe` and `--no-hook` work for all three.
- Asking about a risky command is no longer refused: `dropdb --help`, `which dropdb`, `man dropdb`, `terraform destroy --help`, `find . -name 'dropdb*'`, or its name in a comment. `pulumi down`, the short name of `pulumi destroy`, is now refused until the plan is seen and a person approves.
- `status` lists every agent `setup` registers. Before, it left out the Claude app, Copilot, Antigravity and the VS Code user profile, so someone who uses only one of those was told that Joltrin is not set up. It also reads `CODEX_HOME`, and says so when it cannot read a settings file.
- A backup on the same line as `dropdb` counts only when `&&` joins them. Before, `pg_dump ...; pg_restore --list ...; dropdb prod` was allowed, and the shell drops the database there even if the backup failed. The refusal says how to fix the line.
- An agent is refused more ways of switching Joltrin off: `disableAllHooks` in any Claude Code settings file, an edit that only drops `--enforce`, copying over the settings, and removing the installed program or the whole settings folder.
- Private Intent refuses an action that holds text that is not valid UTF-8. Before, two such actions could share one hash, and a receipt for one was good for the other.
- JoltrinSwift no longer replaces a receipt key file it cannot read. Before, a damaged or locked file got a new key without a word, and older receipts did not match it. Two callers that start together now get the same key too.
- `setup` registers Joltrin with GitHub Copilot, the CLI and the desktop app, and with the ChatGPT app on a Mac that has no Codex CLI.
- `setup` adds Joltrin to Claude Desktop too, unless the bundle is there already. `installer/macos/build.sh` builds one Mac installer that puts Joltrin in place and runs `setup`. It is not in releases yet, because it has to be signed first.

### Website

- The inquiry form always answers. When a bot check stopped a real person, for example because autofill filled a hidden field, the button did nothing. Now the form says it was not sent, and the next press goes through.
- Request Pro no longer gives up before Stripe opens. The billing server sleeps when idle and took 31 seconds to start, but the form stopped waiting after 15. Now opening the form wakes the server, the form waits up to 45 seconds and says so, and it is ready to use again when you come back from Stripe. An email typed right after the form opens no longer lands in the team name.
- The inquiry forms on the pricing and agents pages take a website typed as `example.com`. Before, they wanted `https://` in front, and with the optional section closed the Send button did nothing and said nothing.
- The homepage shows up faster and is easier on your battery. A first visit needs one request before it paints, not four, the right font is there from the start, and the hero animation rests after a minute with no input. Pages on the site fade into each other in browsers that support it.
- The homepage header is one row on a desktop. The other product pages and playgrounds are grouped under More, and Get Joltrin is always in reach.
- The Arena's inquiry form always answers, right next to the button. Before, a bot check could stop a person without a word, and on a phone a failed send was reported out of view.
- Pro has one button name on the site, "Request Pro". The pricing card no longer says checkout is switched off while the button leads to Stripe: you review the plan there, then we email you and set it up with your team.
- The Arena loads its fonts from joltrinhq.com, like every other page, and no longer from Google. Its logo is 7 KB instead of 66 KB.
- On the engine page nothing moves when the engine starts, so an old link to `#durable-memory` lands on it in Safari too.
- The signs over the barrier take turns. Two of them used to show through each other for a moment at every change. The green gate stays visible between stories.
- The replay on the homepage fits on one phone screen and is over in under four seconds. Before, it took up to ten and a half and was taller than the screen. The attempt and the names of all five steps show from the first frame, and blocked and allowed have a mark as well as a color.
- The first sentence on the homepage says what Joltrin checks and what the agent gets back, and there is a link to try it in the browser under Get Joltrin.
- The pilot page has four steps with a command to copy, and pasting the report fills in the counts. Before, it named two settings that the hook `setup` installs does not read. It follows your light or dark setting.
- The founders are easy to find: "Meet the founders" is in the top menu, first screen of the phone menu and in its own section on the homepage. Their photos are the same size on the same line at every width.
- The barrier on the homepage says what is happening: the rule, then Blocked, then Allowed. The gate turns solid while it holds an agent, and the agent turns green once it is allowed. The whole scene now fits on the first screen, phones too. The drawing and the loop are the same.
- "How it works" on the homepage is one picture: the agent proposes, the barrier checks, and a block goes back to the agent with the step to run first. It also says what the check depends on. The install commands it repeated are in the docs.
- Search results show the whole title and description of every page on the site, every page has structured data, and llms.txt has the install commands.
- The install steps on the homepage have even line spacing on a phone. A link inside a sentence used to push the lines around it apart.
- The install panel has big buttons that add Joltrin to Claude Desktop, Cursor, VS Code and LM Studio. Claude Desktop needs no terminal. The others start the Joltrin the install line put on your computer. On a phone it says why Joltrin installs on a computer and opens the browser demo.
- The install panel and the docs cover desktop apps besides Claude Desktop: ChatGPT, GitHub Copilot, LM Studio, Gemini for Mac, OpenCode, goose and Jan, and say Perplexity for Mac cannot run a local server yet.
- On phones the sound button sits beside the headline, where it covers no text.
- New page: https://joltrinhq.com/engine/ runs the storage engine in your browser. Transactions, vector search, a benchmark, the B-tree inspector and agent memory. The demos and durable memory moved there from the homepage, which no longer downloads the 6 MB engine. Old links follow.
- With reduced motion on, Safari no longer runs tiny transitions on the homepage.

## v5.20.0

- `setup --observe` is for a pilot: nothing is refused, and `sop-mcp-server report` shows what would have been. Before, `SOP_MODE=observe` and `SOP_DECISION_LOG` did nothing for the command hook, so a pilot still refused commands and its report was empty.
- The default guards know more tools: `pulumi`, `cdk`, `terragrunt run-all`, CloudFormation, `gcloud sql`, Azure databases, `mysqladmin`, MongoDB, deleting `main` on the remote, `dd`, `mkfs`, `diskutil`, and `rm -rf` of a home or system folder. Before, these ran without a question.
- Deleting a whole S3 or Google Cloud Storage bucket, Google Cloud project, Azure resource group, DynamoDB table or GitHub repo, and flushing Redis, now wait for a person. So do `git push --mirror` and `find ~ -exec rm`. `aws s3 rm` on part of a bucket, or with `--dryrun`, runs as before.
- In Claude Code, a step whose command failed no longer counts. Before, a `pg_dump` that stopped with an error still counted as a backup, and `dropdb` was then allowed. The hook reads the result from the session transcript on your machine, and tells the agent which step failed.
- Only running a step counts as doing it. Before, `which pg_dump`, `pg_dump --version`, `apt install pg_dump` or a comment that named it counted as a backup, and `dropdb` was then allowed.
- A command line that was refused no longer counts as done. Before, `pg_dump ... && pg_restore --list ... && terraform destroy` was refused, but `dropdb` was then allowed with no backup.
- Commands on one line are checked in the order they appear, so a backup after `dropdb` no longer counts.
- A command split over lines with a backslash is checked like the same command on one line. Before, `terraform \` with `destroy` on the next line ran without a question.
- `git push -f` with no branch name is refused when you are on `main` or `master`. On any other branch it runs as before.
- An agent can no longer switch off refusing with `setup -warn`, `-no-hook` or `--enforce=false`. Only `--warn` and `--no-hook` were caught.
- `sop-mcp-server confirm` now shows the run id in quotes, marks each line of the command, and says when a command is long. Before, a run id with terminal control codes could hide the command you were approving.
- A line with two dangerous commands asks for two approvals. It asked for three or more.
- `status` says when Codex or Gemini CLI has only the check at the end. Before, it said "warning about risky commands" there, and nothing was checking them. `setup` now prints the command that turns the check on.
- `setup --warn`, `--no-hook`, `--lessons`, `--rules` and `--runbooks` do the setup. Before, they printed the commands and changed nothing unless you added `--apply`. `--print` still only prints.
- On macOS, agents that start at the same moment no longer fail to open a log that does not exist yet.
- testguard no longer blocks a change that only removes a plain sentence with a word like "validated" from a web page. Code and form attributes in the page still count.
- `testguard --base main` compares with where your branch started. A test that was added to main later was reported as one you deleted.
- The quickstart container runs on Apple silicon Macs and other arm64 machines. Before, `docker run` stopped with "no matching manifest".
- Wide tables in the docs can be scrolled with the keyboard, and their headings are in order for screen readers. The page for a bad link follows your light or dark setting.
- The Arena says it is a simulation. Before, it said the engine behind it was the one that runs in production.
- On the Arena map no card covers another, and a worker you add never takes the number of one still running.
- Small gray text on the Arena is easier to read.
- A link to a page that does not exist now says so and offers the closest page. Before, it sent you to the homepage with no explanation.
- The About page is new: both founders side by side, how the project got here, and no repeated text. It follows your light or dark setting.
- The homepage no longer repeats the drop-the-database story in a scroll story and a block section.
- The homepage has one demo of an agent being blocked, taught and corrected, with five sessions to pick from. A test runs the real hook and fails if the page says anything else.
- The engine demos on the homepage sit with the engine, and the setup steps open on click.
- The sound button on the homepage is a small round one on every screen, so it no longer covers the page.
- On phones the sound button is on the right, where it covers less text.
- The download size on the site and in the README is the one of v5.19.0: about 5 MB, was 6.
- Removed an animated GIF from the homepage that replayed the same story as the demo. It is still in the barrier test doc.

## v5.19.0

- `setup` now refuses risky commands by default. Before, `dropdb` was only warned about and still ran. Use `setup --warn` for the old behavior. Machines already set up keep their mode until `setup` runs again.
- `sop-mcp-server status` now tries each installed hook on a sample command and says when one is not working, for example because its program was moved. Before, it said "on" because the settings file had a line for it. It also lists the Codex, Gemini CLI and Antigravity hooks.
- An agent can no longer switch Joltrin off to get past a block. The hook refuses `setup --warn`, removing the MCP server, deleting `~/.joltrin`, and taking the hook out of the settings. You can still do all of it yourself. Run `setup` again to cover edits in Claude Code.
- An agent in Claude Code that says the tests pass is sent back when no test ran in the session, or when the last run failed. The transcript is read on your machine and nothing is sent anywhere.
- testguard now catches a cheat the agent already committed, for example with `--no-verify`. The Claude Code finish check compares with the commit the session started from, not only with uncommitted changes.
- testguard now blocks code that answers the test instead of doing the work, such as `if a == 2 && b == 3 { return 5 }` when a test has that case.
- `terraform destroy`, `kubectl delete namespace`, a force push over `main` or `master`, and `rm -rf` on `/`, `~` or `$HOME` now wait for a person to approve, with nothing to set up. Before, only database commands had a rule. `setup --warn` warns instead.
- One agent session can now use rules from more than one runbook. Before, the first one it touched made every other one fail for the rest of the session.
- The command hook no longer refuses a command that only searches for, prints or commits text about a risky one, such as `grep "DROP DATABASE"` or a commit message that mentions `dropdb`. For the same reason `echo pg_dump` no longer counts as taking a backup.
- A runbook step can now say `"by": "person"`. An agent is refused at that step until a person confirms it with `sop-mcp-server confirm` in their own terminal, so an agent can no longer approve its own work.
- Four runbooks for actions that can hurt people are built in: shutting down a critical system, silencing an alarm, sending a medication order and sending a public alert. Each one needs a person. They check order and a person's yes, nothing medical.
- Joltrin now teaches the agent on every block, with nothing to turn on. The command hook gives each missing step in order with a command that does it, and both the hook and the MCP server remember blocks in `~/.joltrin` and tell the next session. `setup --lessons off` stops it.
- One agent that failed to register no longer leaves the others without guards. `setup` used to stop there and install no hooks at all.
- The Taint Barrier now catches a registered value sent as base64 twice, base64 of hex, or gzip then base64, up to three layers. Before, these were allowed. Data too large to decompress and inspect is blocked.
- Page descriptions and two titles on the main pages are short enough that search results no longer cut them off.
- The Get Joltrin panel now names Antigravity among the agents the installer connects, and links the one-file Claude Desktop bundle for Mac, Windows and Linux.
- The comparison table shows download sizes next to OPA, Temporal and Argo, with versions and how to check them in the comparison doc. Size claims now match the released v5.18.0 build, about 6 MB compressed.
- The `sop-mcp-server` release binary no longer links the Redis and Cassandra clients, which it never used. On macOS amd64 it goes from 17.5 MB to 12.2 MB, and the gzipped download from 6.6 MB to 4.8 MB.
- A nightly site monkey walks every page of joltrinhq.com, checks links and anchors, clicks buttons, and opens a GitHub issue when something breaks.
- The arena copy buttons now show the text to copy when the browser denies clipboard access, instead of doing nothing.
- Fixed three links on the "stop an agent dropping a database" guide that led to 404 pages.
- The homepage has one Get Joltrin button. A click copies the install command for your system and shows where to paste it. The Get Joltrin button on the secure agents page does the same instead of opening the README.
- The green line under the homepage story verdict no longer runs into the runbook card.
- The Pro banner on the homepage now stays at the top while you scroll, and shows `/mo` on phones. The phone menu scrolls instead of running past the bottom of the screen.
- On Windows, the commands Joltrin prints for you to copy now run in Command Prompt and PowerShell. They were in single quotes, which Command Prompt does not read and PowerShell does not run.
- The hooks `setup` installs now start when Joltrin is in a folder with a space in its path, such as `/Users/Jane Doe`. Before, the agent could not start them and nothing was checked. Run `setup` again if that is you.

## v5.18.0

- The commands `setup` prints as next steps now use the full path to the binary. The installer does not change `PATH`, so `sop-mcp-server status` was not found on a new machine.
- Joltrin Pro is $9.99 per team per month. The homepage banner says so and opens the Pro form.
- The homepage hero has Secure your agents and Star on GitHub buttons.
- The Azure deploy keeps the existing budget start date and the running image, so a redeploy no longer fails or swaps in the placeholder.
- A newer production promotion replaces one still waiting for approval.
- `sop-mcp-server setup --apply` now gives each agent CLI 60 seconds. A CLI that waited on a login or a prompt used to hold setup forever. Setup now reports which command did not finish and prints it so you can run it yourself.
- `sop-mcp-server setup --apply` now turns on testguard at finish time for Codex (`Stop` event) and Gemini CLI (`AfterAgent` event), not only Claude Code. Before this, those two agents got the MCP server but nothing that ran when they finished, so an edited-to-pass test went through unless a git commit hit the pre-commit hook. Antigravity has no finish event, and setup now says so. `docs/TESTGUARD.md` lists what each agent gets and adds that testguard does not catch an implementation hardcoded to pass a test.
- `sop-mcp-server setup --apply` now registers Joltrin with Antigravity. It writes `mcp_config.json` in `~/.gemini/antigravity` and `~/.gemini/antigravity-cli` when those folders exist, keeps any other servers in the file, and skips Antigravity when it is not installed. The pre-tool hook for Antigravity was already supported.

## v5.17.0

- Pages load faster. The homepage and agents page draw their icons from a 10 KB local bundle (3.4 KB gzipped) in place of the 446 KB Lucide script from unpkg, and every page serves Inter and JetBrains Mono from this site in place of Google Fonts. On a cold, throttled Slow 4G run the homepage loaded in 2.3 s instead of 2.8 s and transferred 429 KB instead of 522 KB, with 2 hosts instead of 5. Fonts and the arena files are cached for good, and same-site links are prefetched on hover in browsers that support it.
- The secret and PII scan in `taint` is about 2.6 times faster on a 4 KiB payload (783 us to 303 us median over 8 runs on a 10-core Mac, 65.6 KB to 51.1 KB allocated per call). Plain ASCII text skips the rune-by-rune rewrite, and a bit filter keeps the per-position hash lookup off the map. Matches are unchanged, and new tests hold that.
- Every site page now loads `site-fx.js`: a cursor light and dot grid, cards that glow where the pointer is, a running light around the install panel and the agent gate figure, primary buttons that lean toward the cursor, and eyebrow labels that decode into place. Visitors who ask for reduced motion get none of it, and touch devices skip the pointer effects.
- The homepage glossary marks terms in one pass over the page with one pattern, instead of walking the page once per term. The same 19 terms are marked in the same places.
- `SharedCode/joltrin` is now a GitHub Action (`action.yml`). It installs the binary, asks the gate about one step, and fails the job when the step is blocked. A workflow checks that it blocks the drop before the backup and allows it after. It is not published to the Marketplace.
- A new docs page, "Stop an AI agent from dropping your production database", walks through a 60 second gate run with real output and says what the gate does not cover. It is in the sitemap and `llms.txt`.
- The homepage no longer downloads the 6 MB WebAssembly engine when a visitor scrolls, types or points at the menu. It starts when the live demo sections come within 800 px, or when someone points at a link to them. A new "Different job. Faster answer. Nothing to host." section compares Joltrin with policy engines, guardrail platforms and workflow engines, with the numbers measured on an Apple M4 (about 50 ms per `gate` command with process start included, median of 300 runs). Technical words are now underlined on first use and explained on hover, focus or tap, and a "Plain words" list at the bottom defines all of them from the same source.
- `JoltrinSwift`, a Swift package in `bindings/swift-gate`, checks a Joltrin decision before an app action runs. `ActionGuard.perform` refuses a used request, asks for confirmation, asks `sop-mcp-server gate` whether the step may run, runs the action, and returns an Ed25519 receipt. It reuses the Go engine and does not add a second policy engine. A Go test and a Swift test check each other's receipts. `Sources/JoltrinIntentsExample` has two App Intents and an App Shortcuts provider that write a local receipt and deploy nothing. Checked with 23 Swift tests (3 run against a real binary) and the Go check, on macOS with Xcode 26.2. The examples build but have not been run through Siri or Shortcuts. macOS only. It is not a Siri integration and Apple does not endorse it. It is not published as a release package yet, so use it as a path dependency.
- `sop-mcp-server gate-serve` runs the gate as a small HTTP service for a sidecar container or for Envoy and Istio external authorization. `POST /v1/check` returns 200 or 403 with the steps to run first, and `/ext-authz/` reads two headers and fails closed. It listens on loopback unless you give it a token file, and it handles one request at a time so a step is not recorded twice. `deploy/gate-sidecar` has the Dockerfile and `examples/gate-sidecar/istio-demo.sh` checks it through a real Envoy proxy on kind with Istio 1.24.2. Not tried on an NVIDIA GPU or with Apple's `container` tool. It checks order only and cannot tell who approved a step.
- `joltrin-nemo`, a Python package in `bindings/nemo`, runs a gate check before a tool or a NeMo Guardrails flow does anything. `guard_tool` wraps any sync or async Python tool, and `joltrin_nemo.nemo.register` adds two actions that an input rail can call, so a blocked step never reaches the model. It reuses `sop-mcp-server gate`. 18 tests pass with `nemoguardrails` 0.25.0 on Python 3.12, including NeMo's own `TestChat` fake model and a real binary. Not tested with a real model, NIM, Nemotron, a GPU or NeMo Agent Toolkit, and it is not wired in as one of NeMo's own tool-call rails. `nemoguardrails` did not install on Python 3.14 in my check. Not published to PyPI.
- `testguard` now lists a Go test file that gains a `//go:build gpu` or `cuda` tag, because a normal test run then skips the whole file. It is a review item, not a block, since a GPU-only test needs the tag. Python `skipif` and `skipUnless` skips were already blocked. It reads the tag line it sees, so a skip written as a helper or a custom marker is not caught.

## v5.16.0

- `testguard` now reads Swift tests. It blocks `XCTSkip`, `XCTSkipIf`, `XCTSkipUnless`, `XCTExpectFailure`, Swift Testing `.disabled(...)`, `.enabled(if:)` and `withKnownIssue`, removed `XCTAssert*` calls and `#expect` or `#require` macros, `XCTAssertTrue(true)` style checks, commented-out test methods, and a `*Tests.swift` file renamed away. Covers XCTest and Swift Testing in SwiftPM `Tests/` folders. Checked with unit tests and a real `git diff` on a Swift sample. Not checked against a full Xcode project.
- `examples/gpu-policy` is a runbook file for the gate that holds four risky GPU Kubernetes operations until the steps before them are recorded: a model rollout (health, capacity, quota, rollback, approval), a node drain (cordon, job list, approval), a node pool delete (config export, drain, approval) and a DCGM alert rule change (diff, approval). It checks order only, cannot tell who ran an approval step, and has not been run against a real cluster. Tests run each workflow through the real gate.
- Go is bumped to 1.26.12 and 1.27.5, and `golang.org/x/net` to 0.64.0. This clears GO-2026-7051 and GO-2026-7052, CPU-exhaustion bugs in `net/http` and `httputil` that govulncheck reported against 1.26.11 and x/net 0.62.0.
- `joltrinhq.com/pricing` and `/pricing/` now send you to the pricing section on the homepage. Both returned 404 before.
- `testguard` now also blocks a test file renamed so it no longer looks like a test, a focused test (`.only`, `fit`, `fdescribe`) that silences the rest, `xfail` and `expectedFailure`, Rust `#[ignore]`, a `//go:build ignore` tag, assertions that cannot fail (`assert True`, `expect(true).toBe(true)`, `assert.True(t, true)`), and test runs narrowed in CI or config (`--deselect`, `--ignore`, `testPathIgnorePatterns`, `--passWithNoTests`, `|| exit 0`, `-run '^$'`). An edited `if got != 3` style check in a test now counts as an assertion, because Cursor's agent bent a Go test that way when told not to touch the code. Over the last 150 commits that touch a Go test file, this blocks 2 more than before. Evasion cases run in unit tests and against real `git` output.
- Not caught: a test body emptied or short-circuited with an early `return`, a test hidden inside a block comment, and an expectation changed to match a variable instead of a literal. Review those in the diff.
- The Markdown guides in `docs/` listed in `docs/nav.json` are now pages at `joltrinhq.com/docs/<name>/`, with a section sidebar, a filter box, previous and next links, and an edit link. `tools/docsgen` builds them during the site assemble step and adds them to the sitemap. A new guide, `docs/TESTGUARD.md`, covers what testguard blocks and misses.
- `sop-mcp-server setup` with no flags now does the whole job: registers every agent found, installs the Claude Code hooks (testguard when it finishes, risky Bash commands), adds the git pre-commit testguard check to the current repo, and approves Joltrin in Cursor with `cursor-agent mcp enable`. It ends with a list of what is on. `setup --print` shows the commands only. `setup --apply` still works.

## v5.15.0

- `sop-mcp-server testguard` reads your diff and exits 1 when an agent weakened the checks to get green: a removed test or assertion, a new skip, an assertion edited with no code change, validation removed from code, a deleted test file, `continue-on-error` or `|| true` added to a CI step, or a lowered coverage threshold. It lists new lint or type suppressions, looser tolerances and tests with no assertion for review. `--base REF` checks a branch, `--staged` checks what you are about to commit, and `--install-hook` adds a git pre-commit check that covers every agent. It reads the diff only, so it shows that checks got weaker, not whether the bug was fixed.
- `sop-mcp-server setup --vscode`, `--cursor` and `--vscode-user` register the server for VS Code agent mode, Cursor, or your whole VS Code profile (through `code --add-mcp`). `setup --apply` now registers VS Code and Cursor too, and installs a Claude Code hook that checks risky Bash commands first. The repository has an `AGENTS.md` with the test-integrity rules for agents.
- The `read_sop`, `validate_step` and `execute_step` errors for an unknown workflow now list the workflows that exist.
- Pro checkout can offer a free trial. It is off unless `STRIPE_TRIAL_DAYS` is set.
- k-means++ seeding uses a fixed seed, so the same data gives the same centroids.
- The CI workflow `testguard` runs the same checks on every pull request. It reports and does not block merging.

- Private Intent receipt checker shows the receipt's SHA-256, downloads it as `receipt.json`, and shows how to timestamp it on Bitcoin for free with OpenTimestamps (`ots stamp`, `ots verify`). Only the hash is sent. No token, account or fee.

- `sop-mcp-server pgp verify-file --pub KEY --sig SIGFILE FILE` and `pgpkit.VerifyDetached` check a detached PGP signature (armored `.asc` or binary `.sig`) against a file, streaming the file so size is not capped. A different key, an edited file, an expired or revoked signing key and a clear-signed block passed as a signature are all refused. It checks the signature only; it does not check that the key is the publisher's, so confirm the fingerprint yourself.

- `use_sealed_secret` MCP tool, turned on by `SOP_VAULT_KEY` and `SOP_VAULT_ACTIONS` (and `SOP_VAULT_SIGNER` to require signed messages). An agent passes a PGP-sealed secret and an action name, the vault opens it, makes the action's fixed HTTPS call with the secret in a header, and returns the status and body with the secret removed. The agent never receives the secret or chooses the destination.

- `pgpkit.Protect` and `pgpkit.Unprotect` encrypt and unlock an armored private key with a passphrase (at least 12 characters), and `sop-mcp-server pgp` takes `--passphrase-file` on `keygen`, `open`, `sign` and `seal --sign`. Keys made without it stay unprotected, and a wrong passphrase is an error.

- `sop-mcp-server pgp keygen|seal|open|sign|verify`: seal a secret as ASCII-armored OpenPGP so an agent carries ciphertext instead of the secret, open it only where the private key lives, and require a signature from a named key with `--verify`. Private keys are written with mode 0600 and never overwritten. Keys are not passphrase protected, and sealing hides the text from whoever carries it, not from the process that opens it.

- Taint Barrier also catches an OpenSSH private key whose BEGIN line was removed, by the fixed bytes every OpenSSH key body starts with, in base64 (standard and URL alphabets, any alignment, wrapped or percent-encoded). The match is `keyblock:openssh-body`. PGP and PEM bodies have no such marker, so those are still caught by header only.

## v5.14.0

- `read_sop` and `validate_step` now declare themselves read-only, idempotent and closed-world in their MCP tool annotations, and `read_sop` has an output schema. Directories that grade tool definitions treated them as destructive because the annotations were missing.
- `pgpkit`, a new package: OpenPGP with ASCII armor in a few functions. `GenerateKey`, `Encrypt` (optionally signed), `Decrypt` (can require a signature from a given key), `ClearSign` and `VerifyClearSigned`. A message that fails its integrity check returns an error and no plaintext, input is capped at 1 MiB, and text around a clear-signed block is refused. Private keys can be passphrase protected with `WithPassphrase`. There is no rotation, expiry, revocation or key storage. The Private Intent example still uses its own copy of the encrypt and decrypt code.
- `examples/sealed_secret`: a scripted demo of an agent that uses a secret it cannot read. It combines `pgpkit` (sealed, signed secret), the Taint Barrier (blocks the key leaving to an unlisted host) and a signed audit log. No model is involved.
- Taint Barrier now blocks private key blocks without registration. Armored PGP private key blocks and PEM or OpenSSH private key headers are found in any tool call, including spaced, zero-width, percent-encoded and base64 forms, and carry the label `private_key`. The default-deny policy blocks them at every sink until a policy lists that label, so an agent that quotes a key block will now be blocked; run observe mode first, or list `private_key` for tools that keep data local. It matches the header line only, so a key with its header removed is not caught. Public keys, certificates and armored PGP messages are not flagged.
- Private Intent for n8n: `private_intent serve` runs a local gateway (`/v1/authorize`, `/v1/execute`) so a workflow can write a record only after the owner approves that exact payload. n8n carries the request and the receipt and holds no key. The write runs only inside `Guard.Run`, once, and a modified, expired or replayed request is refused before any side effect. Optional OpenPGP (`pgp-init`, `encrypt`) keeps payloads unreadable to n8n and its execution logs, and an optional Taint Barrier screens the decrypted text for registered secrets before it is written. Includes an importable workflow. The workflow has not been run in a real n8n yet. See `docs/PRIVATE_INTENT.md`. New dependency: `github.com/ProtonMail/go-crypto`, used only by the example.
- `translog`, a new package: an append-only Merkle log for decision receipts, using the RFC 6962 hashing and the RFC 9162 proof construction that Certificate Transparency and Sigstore Rekor use. `Append` adds an entry, `SignHead` signs the log's size and root under a named origin with Ed25519, `InclusionProof` and `VerifyInclusion` show that one receipt is in the log of a given size, and `ConsistencyProof` and `VerifyConsistency` show that a later log extends an earlier one without rewriting it. Verification needs only the entry bytes, a short proof and a signed head, so an auditor can run it offline. The RFC 6962 reference roots, every proof for logs up to 70 entries and tampered or rewritten histories are tested, and `intent` has a test that logs real receipts. It does not stop an operator from showing two histories to two parties (that needs independent monitors comparing heads), the log is in memory with no storage, nothing writes receipts to it by default, and a log entry shows a receipt was recorded, not that the action ran. No existing API changes.

## v5.13.1

- The v5.13.0 Python wheel and NuGet package were built as 5.11.1 because the version files were not bumped before the tag. This release bumps them, so every package in the release matches the tag. It has no other changes.

## v5.13.0

- Taint Barrier, a new `taint` package: information-flow control plus tripwires for agent tool calls. You register labeled values (secret, pii, customer-data) as keyed HMAC-SHA256 fingerprints, never the raw value, including base64, hex, percent-encoded, reversed, spaced and chunked forms. Each tool call is checked, and a call that carries a labeled value to a host, tool or file path the per-label policy does not allow is blocked with a reason code and no value in the output. Planted honeytokens (fake AWS-, GitHub- and API-key-shaped credentials) block on any appearance and raise an alert. Every decision is written to the hash-chained audit log, masked and signed when the sink has an Ed25519 signer, and verifies offline. `sop-mcp-server taint check` and `taint honeytoken` are the CLI, `SOP_TAINT_POLICY` and `SOP_TAINT_VALUES` add a `check_tool_call` MCP tool, and observe mode logs without blocking. The homepage has a "Try to steal the key" demo that simulates the same rules in the browser with fake secrets. It does not catch paraphrase or encodings outside the list, does not protect data you did not label, refuses values under 8 characters, and is not a sandbox; nothing routes an agent's calls through it by default. See `docs/SECURITY_CONTROLS.md`.
- `sop-mcp-server report LOGFILE` summarizes a `SOP_DECISION_LOG` file: decisions and traces, steps allowed, steps blocked or that would have been blocked in observe mode, and the rules and steps behind them. Use it at the end of an observe-mode pilot to show a team what the barrier would have stopped. It counts what the log records, so it says nothing about steps an agent ran outside the server. `--json` gives the same numbers for scripts.
- The Agents, B-tree game, About and Docs pages now move: sections and cards rise in as they scroll into view, cards lift on hover, a thin bar shows scroll progress and a faint glow drifts behind the page. It is one script, `/assets/site-motion.js`. Content on screen at load is never hidden, only opacity and transform change, and visitors who ask for reduced motion get none of it.
- `joltrin-gate`, a Rust crate in `bindings/rust-gate`, asks `sop-mcp-server gate` whether a step may run and returns `Allowed` or `Blocked` with the steps to run first. It starts the binary for each question, so it needs no native library and no Go on the machine, and it runs on Linux, macOS and Windows. It is not published to crates.io yet, so use it as a path dependency. It only checks ordering, like `gate`. `docs/AGENT_PROTOCOLS.md` now says which way in to use for each language.
- `sop-mcp-server gate` asks the barrier about one step and remembers the allowed steps between calls in a per-session file, so a hook that runs once per command can use the same ordering rules as an agent. Exit 0 allowed, 1 blocked, 2 usage error; `--reset` clears a session.
- `intent.Receipt.VerifySignature` checks that a key signed a receipt without needing the action, for parties such as a receipt log that never see the action. `Receipt.Verify` uses it.
- The homepage plays short synthesized sounds on the scroll reveals, the word-by-word story and the Blocked and Allowed verdicts. Sound is on by default and starts at the visitor's first click, tap or key press, because browsers block audio before that. A toggle turns it off, and it stays silent for visitors who ask for reduced motion. There are no audio files.
- Private Intent now has per-agent task contracts for agent swarms. The owner signs a `Contract` (tools, resources, environment, action budget, expiry). `ScopeLock.Check` blocks any action outside it and records the attempt, `ScopeLock.CheckClaim` rejects findings that cite nothing, cite files the agent was not given or quote text that is not in the source, and `Summarize` lists the agents that drifted. It stops only actions routed through the lock, and it proves a quote exists, not that the conclusion is right. See `docs/PRIVATE_INTENT.md`.
- Private Intent, a new `intent` package: a sealed vault of owner-written rules, evidence and approvals accepted only from scoped signer keys, single-use approvals bound to one action, Ed25519 decision receipts, and a `Guard` that makes the executing side refuse an action without a valid unused receipt. Decisions are `ALLOW`, `BLOCK` or `REQUIRE_APPROVAL`, default deny, and reuse `verify` to find missing prerequisites. `examples/private_intent` serves one gated tool over MCP, and `/private-intent/` runs the real package in the browser, simulated. A receipt shows a decision was made, not that the action ran, and it protects only actions routed through the Guard. Team features (shared rules, approval routing, durable stores, identity and key management integrations) are not built. See `docs/PRIVATE_INTENT.md`. No existing API changes.
- Go is bumped to 1.26.11 and 1.27.4, which clears GO-2026-6859, an HTTP/1 server crash in `net/http` that govulncheck now reports against 1.26.10 and 1.27.3.
- Go is bumped to 1.26.10 and 1.27.3, which clears GO-2026-6809 in `crypto/x509` that the govulncheck and Trivy image scans now report against 1.26.9 and 1.27.2.
- `adapters/nats` can store barrier decisions in JetStream. `VerifyBridge.WithJetStream` creates the stream or checks that an existing one captures the bridge's subject, and publishes each decision asynchronously, so the barrier's answer is never delayed or changed by a publish failure; failures go to `OnPublishError`, and `Flush` waits for pending acknowledgements. `CheckAndCommitIdempotent` publishes with a message ID built from the workflow, step, and idempotency key, so a retry is stored once inside the stream's duplicate window. `SubscribeJetStream` reads them back through a durable pull consumer with explicit acknowledgement, `AckWait` and `MaxDeliver`, so a consumer that was offline catches up. Without `WithJetStream` the bridge behaves exactly as before.
- `/pilot/` on joltrinhq.com is a worksheet for the end of an observe-mode pilot. You enter the counts from the decision log, how much of it you judge would have done damage, and your own cost estimates, and it shows a monthly figure. It ships with no numbers filled in, runs in the browser and sends nothing. The output is your estimate multiplied out, not a measured result.

## v5.11.1

- The release build for the Linux and Windows libraries pinned Go 1.26.8 and failed against the Go 1.26.9 requirement, so the v5.11.0 packages were not built. This release fixes the pin. It carries everything listed under v5.11.0.

## v5.11.0

- A blocked `execute_step` result now says why the check exists (`why`: what it protects, built from the runbook, also in the A2A `input-required` message). With memory on it also carries `lesson`, what earlier runs learned about the same block, read before the current block is recorded so it only covers earlier runs.
- One-line install: `curl -fsSL https://raw.githubusercontent.com/SharedCode/joltrin/master/scripts/install.sh | sh` downloads the right `sop-mcp-server` binary for macOS or Linux, checks its checksum, installs it in `~/.joltrin/bin`, and registers it with the agent CLIs found. `JOLTRIN_VERSION` pins a release and `JOLTRIN_NO_SETUP=1` skips registering. The binaries now have signed build provenance, and `JOLTRIN_VERIFY=1` makes the installer verify it with `gh attestation verify`, which does not depend on the checksum file.
- `sop-mcp-server setup --apply` can be run again. It failed for Claude Code on a second run because that CLI refuses to add a server that already exists. It now registers the agents at the same time, about three times faster, and shows each CLI's own output only when a registration fails.
- `sop-mcp-server check runbooks.json` loads a runbook file and prints what the barrier will enforce, or the reason the file does not load. `setup --runbooks` runs the same check and refuses a file the server could not start with, which it used to register without complaint.
- `sop-mcp-server demo` shows the barrier blocking a database drop until a backup is validated, from the downloaded binary, with no Go and no agent. The `verify_barrier` example waits 150 ms between steps instead of 700 ms, and `JOLTRIN_DEMO_PAUSE` sets another delay.
- The runbook loader refuses more mistakes: a second JSON document after the first, two safety rules with the same name, a step that requires a state only that step establishes, and a file over 4 MB, which used to fail with "unexpected EOF".
- The block log keeps recording when another server process compacts the shared file, which used to send its writes to a deleted file. A compaction that cannot be done, which Windows refuses while another process holds the file, no longer stops the server starting, and the server says so at startup.
- The homepage, the docs landing page and the README now lead with independent verification of agent actions. The homepage loads about twice as fast, the download names in the getting-started docs are fixed, and the quickstart commands no longer need a clone.
- `sop-mcp-server try runbooks.json WORKFLOW STEP...` replays a list of steps against a runbook in one fresh run and prints which the barrier allows, which it blocks and why, and what to run first. It exits 1 if any step is blocked, so it can test a runbook in CI.
- Store errors were dropped in three places and are now returned: cursor positioning in the agent select tools, `SearchByPath` in the knowledge base, and the term, global and document stats lookups in the search index.
- Go is bumped to 1.26.9 and 1.27.2 and `golang.org/x/net` to 0.60.0, which clears the govulncheck and Trivy findings. Dependabot updates to the CI actions and `goccy/go-json` 0.11.2 are included.
- The agents page and the homepage drop claims the repository does not back, collapse the optional form fields, respect reduced motion, and no longer use emoji in the navigation.

## v5.10.0

- `sop-mcp-server setup` prints the commands that register the server with Claude Code, Codex, and the Gemini CLI using its own full path, and `setup --apply` runs them for the agent CLIs found on this machine. A bare `sop-mcp-server` fails with "Executable not found" when Go's bin folder is not on the PATH the agent starts with. `--lessons` and `--runbooks` set the memory folder and the runbook file for Claude Code and Codex.
- `SOP_RUNBOOKS` serves your own runbooks from a JSON file instead of the built-in example. The file is checked strictly: an unknown field, a step that requires a state nothing establishes, or a rule about a state nothing produces is an error, and nothing is registered if any runbook is invalid.
- With memory on (`SOP_LESSONS_DIR`), the server has a `read_lessons` tool that returns what earlier runs got blocked on and the order of steps that works, as structured fields and as one sentence each. It is the same list as the startup instructions and `LESSONS.md`, for agents whose client does not pass the instructions to the model. It is advice only, and it is not listed when memory is off.
- Each release attaches prebuilt `sop-mcp-server` binaries for macOS, Linux and Windows on amd64 and arm64, with a `sop-mcp-server-SHA256SUMS` file, so setting up an agent does not need Go or the roughly 400 MB that `go install` downloads on a first run.
- A blocked `execute_step` result now says how many times that step has been blocked for that reason in this trace (`attempts`) and what to do instead of retrying (`next`): `run_established_by_steps` when a registered step establishes the missing state, `stop_and_ask` when none does. `validate_step` returns `next` and leaves `attempts` out, a retry that reuses its `idempotency_key` gets the original count, and A2A `input-required` messages carry both fields. In `verify`, `Violation.Attempts` and `Workflow.NextAction` expose the same thing. The fields are additive.
- With memory on, `read_lessons` also returns `stats`: for each runbook, how many runs called `execute_step`, and for each rule how many runs it blocked and how many of those went on to run every step it had blocked. The block log records runs and recoveries as new entry kinds; files written before this still load.

## v5.9.0

- Security: an `idempotency_key` that was first used for one step could be reused for a different step in the same trace, and `execute_step` (MCP) and the A2A agent returned the first call's answer for the second step without checking it. A reused key from a successful call made a blocked step such as `drop_prod_db` come back as `executed: true` with `replayed: true`. The trace itself and every later check stayed correct, but a caller that trusted that answer would have gone ahead, and an agent picks its own keys. A key now replays only the step it was first used for. Reusing it for another step is refused and changes nothing: `verify` returns a `KeyReusedError`, MCP returns an error result with `used_for_step` and `requested_step`, and A2A fails the task. This affects v5.6.0 to v5.8.2, the releases that accept an idempotency key.
- `sop-mcp-server` can remember what blocked in earlier runs. Set `SOP_LESSONS_DIR` and it records each block once per run, tells the next agent in the MCP server instructions when it connects, and keeps a `LESSONS.md` that can be added to a `CLAUDE.md` or `AGENTS.md`. It is off by default and advice only: the barrier checks every call as before. Lessons come from the server, expire after 30 days, and stop applying when the runbook changes.
- A blocked `execute_step` result that is replayed because an `idempotency_key` was reused now carries a `hint` saying it is the original answer and to retry with a new key after running the missing steps. The decision is unchanged, and the field is absent otherwise.
- The homepage agent demo and the `/agents/` demo show the structured block result (`blocked_by`, `missing_state`, `established_by_steps`). New tests pin those field names for MCP clients and for code that imports `verify`.
- Renamed the example tool `aws.scale_up` to `aws.scale_out` in `examples/agent_team`.
- Fixed node locks staying held after a commit failed because the caller's context was canceled. Cleanup after a failed commit now runs without the caller's cancellation, so the locks are released at once instead of expiring after the commit maxTime (15 minutes by default), which had made other transactions on the same nodes give up.
- `docs/AGENT_BARRIER_TESTS.md` records runs on whether agents act on block feedback and whether remembering earlier blocks helps, with Claude, Codex, and Gemini, and what the runs do not show.
- `sop-server` can create its root admin user on first start from the `JOLTRIN_ROOT_PASSWORD` environment variable (at least 16 characters). It only runs when no config file exists, so it can never replace an existing root password, and the password is hashed before it is written. The first-run wizard accepts only loopback callers, which a hosted container on a distroless image cannot satisfy, so the Azure deployment could never get past "server is not configured yet". The Azure Bicep and deploy workflow now pass the secret from Key Vault when the `JOLTRIN_ROOT_PASSWORD` repository secret is set.
- `execute_step` and `validate_step` now refuse a call with no `trace_id`. Before, every caller that left it out shared one empty-id trace, so a run that forgot it could use the steps another run had finished, such as a validated backup. The schema already marked it required, and A2A already refused it.

## v5.8.2

- The whole root module now builds and vets from outside the repo with no go.work. The root go.mod requires the published `ai`, `jsondb`, `search` and `adapters/nats` modules (all v0.1.0), so `tools/httpserver`, the remaining examples and the `confighub` tests resolve, and `go mod tidy` completes. `github.com/sharedcode/joltrin/ai` is now installable on its own.
- Added docs/AGENT_BARRIER_TESTS.md, a recorded run of the MCP barrier with a real agent, including what it does not show.

## v5.8.1

- `go get github.com/sharedcode/joltrin/v5` followed by importing `v5/database` or `v5/governance` now works from outside the repo. These packages import the Redis adapter, `incfs` and `infs`, which had no published versions and were not declared in the root go.mod, so the build failed with "no required module provides package". Those modules are now tagged (`adapters/redis`, `adapters/cassandra`, `infs`, `incfs` at v0.1.0) and required by the root module.
- Fixed the native build image used by the release workflow. It did not copy `adapters/nats/go.mod`, so the v5.8.0 release build failed in `go mod download`.
- Packages that still need the unpublished `ai` and `jsondb` modules (`tools/httpserver`, some examples) only build inside the repo workspace.

## v5.8.0

### Verify
- Moved the verification barrier from `github.com/sharedcode/joltrin/ai/verify` to `github.com/sharedcode/joltrin/v5/verify`. The `ai` module depended on modules that have no published versions, so `go get` on it failed from outside this repo. `verify` only uses the standard library, so `go get github.com/sharedcode/joltrin/v5/verify` now works on its own. Update imports from `joltrin/ai/verify` to `joltrin/v5/verify`.

### Billing
- `GET /api/billing/plan` now returns a `checkout` block that says whether Pro and Enterprise can be bought and which environment variables are missing. It lists variable names only, never values, so an operator can see why checkout is off without reading logs. The same check is available as `governance.AssessBilling`.
- Live mode (a Stripe secret key is set) now refuses every webhook until `STRIPE_WEBHOOK_SECRET` is configured. Before, a live server with no signing secret skipped signature verification and would accept a forged `checkout.session.completed`. The public webhook route also returns 503 when no signing secret exists at all.
- `/api/billing/checkout/simulate` returns 404 unless the server is in simulation mode. With live keys it was an unauthenticated way to grant a paid tier.
- Pro checkout is refused in live mode until a real Pro price ID, a webhook secret, and absolute success and cancel URLs are all present, instead of failing at Stripe with a placeholder price.
- Enterprise stays contact-sales unless a real `STRIPE_ENTERPRISE_PRICE_ID` is configured. The checkout endpoint answers 409 for it.
- Added `JOLTRIN_PUBLIC_URL` to build the absolute Stripe return URLs. The fallback return URLs now use `joltrinhq.com` instead of `joltrin.com`.
- Tests added for missing configuration, simulation mode, invalid and missing webhook signatures, duplicate events (including after a restart), and the payment failed, recovered, canceled, and deleted subscription lifecycle.

### Azure
- The Bicep stack takes `stripeProPriceId`, `stripeEnterprisePriceId`, and `publicBaseUrl` and passes them to the Container App as plain environment variables. Secrets still go through Key Vault references. All Stripe values default to empty, and an empty secret is stored as `unset` and treated as empty by the server, so an unconfigured deployment stays in simulation mode.
- `deploy-azure.yml` passes the new values from repository variables. Set the two Stripe secrets in GitHub rather than directly in Key Vault, because each deploy re-applies them from the workflow inputs.

### Docs and README
- The README is now a single screen of positioning, one quickstart, the strongest verified numbers, install commands, and links. The longer material moved to `docs/`: `BENCHMARKS.md`, `LIVE_DEMOS.md`, `AGENT_PROTOCOLS.md`, `WHY_JOLTRIN.md`, `WHO_IS_IT_FOR.md`, `INVESTORS.md`, `ROADMAP.md`, `EXAMPLES.md`, and `PACKAGES.md`.
- `docs/MONETIZATION_AND_TIERS.md` documents the Stripe environment variables and the new readiness block. `infra/azure/README.md` documents which Stripe values are secret.

### Website
- Shortened the homepage: a plain hero with one primary action, the three live experiences right below it, and a single open-core pricing section. Removed the investor-style business model, why-now, personas, value stack, and enterprise essay sections.
- Pro is now "Request Pro" with an email fallback on the static site. Removed the Apple Pay, Google Pay, instant provisioning, registry access, and annual price claims that the site could not back up.
- Canonical, Open Graph, and Twitter URLs, and `demo/CNAME`, now use `joltrinhq.com`.
- Hid the engine status pill below very wide screens so the header no longer wraps, and removed the stale "v1.0" badge.
- Added `tests/homepage.spec.ts` covering the hero, the live experience links, pricing wording, the Pro request fallback, metadata, and horizontal overflow.

### Maintenance since v5.7.0
- Fixed the deep sleep scheduler goroutine leak and a discarded `tx.Commit` error in the sleep cycle (#407).
- The A2A agent card now sets its protocol version (#408).
- Added a CI check that `go get` with no version resolves to the latest tag (#405) and fixed the Windows `fs` exclusion after the `/v5` rename (#404).
- Added the Cmd+K command palette to all three demo sites (#406).
- Bumped `jackson-databind` to 2.21.7 and gated merges on a per-commit Gemini Review status (#409).
- Fixed the codecov badge and stale SOP-era names in the README (#410).

### Versioning
- All bindings (Python, Rust, Java, C#) and the server `VERSION` are aligned at 5.8.0 through `scripts/update_version.sh`. They had stayed at 5.6.0 through the v5.7.0 tag.

## v5.7.0

### Breaking: Module Path
- The root module is now `github.com/sharedcode/joltrin/v5`. Every tagged release from v2.0.0 through v5.6.0 was not `go get`-able by any external consumer: Go requires a `/vN` path suffix on any v2+ tag when a go.mod is present, and root's go.mod never had one. Confirmed by trying to depend on v5.6.0 from a fresh module outside this repo, `go mod tidy` rejects it outright. If you were consuming joltrin via a git submodule or a local replace directive instead of `go get`, update your import paths to add `/v5` after `joltrin`. The 8 nested modules (`ai`, `incfs`, `infs`, `jsondb`, `search`, `adapters/cassandra`, `adapters/nats`, `adapters/redis`) keep their existing paths, only references to the root module changed. Three internal packages (`inredck`, `logsafe`, `netguard`) that nested modules imported across the old shared-prefix path moved out of `internal/` as a result, since Go's internal-package visibility is scoped by the literal import path, not by directory tree.

### AI Features
- Added `ai/ledger`: durable, crash-recoverable execution history for agent runs built on the existing `sop.BlobStore` abstraction. Run creation and completion, append-only events, checkpoints, resume from the latest valid checkpoint after an interruption, and deterministic replay.
- Added `ai/replay`: records `ai/verify` barrier decisions into a run's ledger and replays a run's recorded decision history against a candidate workflow, flagging any step that would now be newly blocked or newly allowed before a policy change ships.
- `adapters/nats`: optional NATS bridge publishing `ai/verify` barrier decisions as a side effect, without altering the barrier's own decision.

### Reliability
- Bounded the previously unlimited node-lock-acquisition retry loop in `phase1Commit`, the core two-phase-commit transaction path. A transaction starved by concurrent contention now fails fast with a specific error instead of spinning to the full 15-minute transaction timeout. Closes a long-standing intermittent CI failure in `Test_ConcurrentCommitsComplexUpdateConflicts`.
- Removed a redundant Go module cache step in CI that collided with `actions/setup-go`'s own caching and intermittently broke the integration test job.

### Security
- Stopped logging raw tool-execution errors that could carry an API key from a provider call. The tool name is sanitized before it reaches a log line, and quoted tool names in error messages use `%q` instead of manually quoted strings a single quote in the input could break out of. Closes 5 CodeQL alerts: clear-text logging, log injection, unsafe quoting.

### Demo Sites
- Added a mobile navigation menu to all three demo experiences (technical demo, agent verification barrier, arena); the desktop nav had no small-screen fallback.
- Fixed the Arena topology diagram overlapping on narrow viewports: it now scrolls horizontally at its natural size instead of compressing.
- Replaced the header icon with the actual Joltrin logo mark across all three sites.
- Fixed missing Open Graph share images and a footer link pointing at a domain that does not yet resolve.
- Fixed a missing GitHub icon on the technical demo and agent barrier pages: the latest `lucide` icon bundle dropped that icon entirely.

### Test Coverage
- Added real coverage for `RunWorkflow`'s step dispatch and validation, `IngestAgent`'s config and dependency resolution, `PrepareDoctorDataset`, and the swarm store's `GetResults`.

### Cleanup
- Removed 25 dead functions and handlers across `ai/agent` and related packages, all superseded or never wired up.

### Bug Fixes
- Fixed a bug in export header injection and transaction debug output.
- Fixed the quickstart and nocov Dockerfiles to copy `adapters/nats/go.mod`.

## v5.6.0

### Security
- Closed the remaining open CodeQL alert classes across the codebase: shell injection in sop-daemon, unsafe quoting in agent errors, log injection (ai module, sop-daemon, tools/httpserver, fs, database), clear-text logging of a transient API key, path injection in environment switch/delete/create, two open-redirect variants (including a backslash-encoded bypass), SSRF in space ingest-from-URL, uncontrolled/overflowing allocation sizes in node slot length and KB digest limits, an incorrect integer conversion in uint parsing, and DOM XSS/sanitization gaps in the web UI.
- Extracted the SSRF and redirect-safety guards that were duplicated across `tools/httpserver` into a single `internal/netguard` package, with the exploitability investigation and citations kept in the package doc comment.
- Hardened `os.RemoveAll` call sites (both the storage engine and `fs.defaultFileIO`) against catastrophic paths, and closed a real gap in that guard on Windows.
- Bumped `golang.org/x/crypto` and `cel-go` to close 3 known dependency advisories.

### Bug Fixes
- `resolveTemplate` (ai/agent script engine) returned `nil` instead of the correct value whenever a template field lookup fell back to a "value"-wrapped map - a shadowed variable meant the fallback's success never reached the check that decided whether to return it.
- `StoreCursor.Next` silently swallowed real store errors while skipping rows that didn't match a filter, returning "no more items" instead of the actual error - same shadowing root cause.
- Removed `BaselineReActEngine`, a superseded ReAct loop implementation that was never constructed anywhere in the codebase; its dead fenced-code-block branch would have silently dropped tool calls if it had ever run.
- Removed a stale cursor-restore leftover in `VectorizeCategories` copy-pasted from a sibling function that didn't apply here, and a duplicate-user-message append in the Anthropic client that never reached the actual API request but would have broken it had it ever been "fixed" instead of understood.
- Fixed a flaky billing checkout test and closed a gap where a stale `*FeatureGate` reference could be picked up across test resets.

### AI Features
- Retrieved knowledge-base passages injected into agent context now carry a citable `[source: X]` tag, and the model is instructed to cite it inline in its answer.
- The HTTP chat SSE stream now emits a separate `citations` event with the distinct `[source: X]` labels a model's answer cited, in first-appearance order, so a UI can render them as structured references instead of having to parse the prose.
- `execute_step`/`validate_step` now return structured blocked/malformed results instead of opaque failures, and `execute_step` accepts an optional idempotency key so retries are safe.

### CI & Test Coverage
- The `ai` module (a separate `go.mod` under the `go.work` workspace) and 5 other previously-uncovered workspace modules (`search`, `jsondb`, `incfs`, `adapters/cassandra`, `adapters/redis`) now build, vet, and test in CI - closing a real gap where `./...` from the root module silently never reached them.
- Widened the root module's CI unit-test step from a hardcoded package list to the same exclusion-based pattern already used for build/vet.
- Cleared a staticcheck sweep across the codebase: typed context keys that were previously untyped strings, dead code removal in `tools/httpserver`, `bindings/main` tests, the core storage engine, and several `ai/agent` files, plus missing test assertions on results that were computed but never checked.

## v5.5.0

### DevSecOps Pipeline
- **CodeQL SAST** for Go and JS/TS, running on push/PR to master plus a weekly schedule.
- **Secret, dependency, and container config scanning**: Gitleaks (via the free CLI, not the paid GitHub Action), Trivy for filesystem/config/image scans, and govulncheck, all gated to block on critical/high findings and uploaded to GitHub code scanning as SARIF.
- **Non-root Docker containers**: the nocov and bindings build images now run as non-root.
- **Claude Code PR review and remediation workflows**, plus local `make security-scan` / `make lint-sec` / `make sca` / `make secrets-scan` / `make iac-scan` targets mirroring what CI checks.
- Documented the pipeline's security controls in `SECURITY.md`.

### Azure Container Apps Deployment
- Added a Bicep stack (`infra/azure/`) for `tools/httpserver`: Container Registry (admin disabled, pull via managed identity only), Key Vault holding the Stripe keys, Log Analytics with 30-day retention, a Container Apps environment, and the app itself, pinned to a single replica to keep this least-cost and because the storage engine has no documented multi-process write-safety guarantee.
- Added a monthly cost budget with 50/75/90/100% alert thresholds and Azure Monitor metric alerts on CPU/memory/restart-loop.
- Added `.github/workflows/deploy-azure.yml`: OIDC-authenticated (no stored client secret), Trivy-scanned before push, deploys only on merge to master.
- Added `make deploy-check` / `make lint-infra`.

### Billing
- **Fixed a real bug**: subscriptions, webhook idempotency keys, the customer-tenant map, and enterprise inquiries lived only in in-process memory, so a server restart or redeploy silently wiped every paying customer's subscription. All four are now persisted through joltrin's own embedded B-Tree engine instead of adding a new external dependency.
- Wired the previously unused tier-aware rate limiter into the checkout and portal endpoints, and added retry-with-backoff on Stripe 429/5xx responses.
- The static GitHub Pages demo no longer shows a fake "checkout succeeded" or "inquiry received" screen when the billing backend isn't actually reachable; it says so and points to a real mailto fallback instead.

### Testing
- Raised coverage on the packages Codecov measures (`btree`, `inmemory`, `fs`, `common`) from 85.3% to 87.7%.
- Fixed a stale Codecov project slug (`SharedCode/sop`, left over from the joltrin rebrand) that was pointing the badge and coverage uploads at the wrong project.

## v5.4.0

### Website & Docs
- **Copy pass on the marketing site** (`demo/index.html`): rewrote the hero, verification barrier intro, business-value section, "why now" section, business model, pricing, enterprise value, and enterprise contact form for a more direct, conversational tone. Removed all em dashes, leftover buzzwords ("paradigm", "mission-critical"), and an unverifiable "1 business day" response-time claim from both the frontend copy and the `/api/billing/enterprise-contact` success message.
- **README**: shrunk the logo from 480px to 120px so it reads as a mark next to the title instead of a full hero graphic. Added a "Cutting a Release" section documenting the actual `scripts/update_version.sh` / `build_release.sh` / `verify_release.sh` flow, and fixed a stale `go get ...@v0.1.0` example.

## v5.3.8

### Highlights
- **Full ecosystem version alignment**: Synchronized all core Go modules and language bindings (Python `sop4py`, C# `Sop`, Java, Rust) to release version v5.3.8.
- **Zero known vulnerabilities**: Pinned Go toolchain 1.26.8 across all modules and Docker containers, resolving 7 standard library CVEs and verifying 0 called vulnerabilities with `govulncheck`.
- **Deterministic container and CI test validation**: Resolved direct I/O failover simulation in root/container environments and restored full race-detector test coverage in CI.

### Reliability
- **Container test runner hardening**: Updated `Test_EC_Failover_Reinstate_FastForward_Short` in `infs/integrationtests` to utilize the DirectIO simulator and `fs.TriggerFailover` instead of filesystem chmod manipulations, eliminating permission bypasses in container and root execution contexts.
- **Race detector coverage**: Verified clean execution across core packages under Go race detection (`inmemory`, `btree`, `common`, `fs`, `cache`, `cel`, `encoding`, `database`, `jsondb`, `search`).

### Performance
- **Reproducible cache latency**: Verified 62.09 ns/op L1 MRU hit latency and 66.17 us/op under heavy mixed-cache workloads.
- **Vector store throughput**: Benchmarked end-to-end ACID transaction pipeline in `ai/vector` at 16.23 ms for batch 50-vector upsert, KNN query, and durable commit.
- **CI benchmark stabilization**: Calibrated benchmark iteration scaling in performance workflows to prevent runner timeouts.

### Developer Experience
- **Quickstart zero-dependency demo**: Validated `examples/quickstart` and published container image (`ghcr.io/sharedcode/joltrin-quickstart`) providing instant zero-configuration testing.
- **Unified versioning**: Enhanced `scripts/update_version.sh` for atomic multi-language version updates.

### AI/Data
- **Knowledge Base compilation**: Verified and generated complete base knowledge base in `ai/sop_base_knowledge.json` containing 1,257 knowledge items and 1,397 categories.
- **Query and Join execution**: Verified Adaptive Hash Join planning in AI agent runtime executing in 1.10 ms.

### Security
- **Go toolchain update**: Upgraded all modules and Dockerfiles to Go 1.26.8, addressing CVEs in `net/url`, `html/template`, `crypto/tls`, `encoding/asn1`, `net/http`, and `golang.org/x/net/idna`.
- **Dependency hardening**: Bumped `go-git` to v5.19.2 and `cel-go` to v0.29.0 to eliminate open Dependabot advisories.

### CI/CD
- **Gated delivery pipeline**: Decoupled production promotion into `.github/workflows/promote.yml` so pending manual approvals do not block or fail continuous delivery status.
- **Test execution fix**: Explicitly configured package test targets in `.github/workflows/go.yml` for comprehensive coverage reporting with race detector.

### Documentation
- **Badge cleanup**: Removed retired Go Report Card badge, added dynamically resolved Go version, license, and CI build status badges.
- **Architecture and Investor analysis**: Added detailed architectural positioning ("Why SOP?") and multi-horizon product roadmap.

### Breaking Changes
- None. Full backward compatibility maintained for all storage layouts, transaction protocols, and APIs.

### Upgrade Notes
- Go 1.26.8 or later is recommended when building from source. No data migration required for existing stores.

## v5.3.7
- **Descending iterators for the in-memory B-Tree**: `AllDesc()` and `RangeDesc(from, to)` walk keys newest-first; `RangeDesc` seeks straight to the high bound. Both covered by unit tests; quickstart shows a newest-first scan.
- **Fix: iteration errors no longer swallowed in the Data Manager item stream** (`tools/httpserver`): a shadowed `err` inside the paging loop meant `store.Next` failures never reached the error log or terminated the loop condition.
- **Fix: `tools/confighub` knowledge-base tests now skip on fresh clones** instead of failing when the gitignored local `tools/config.json` is absent.
- **Security: jackson-databind 2.21.4 to 2.21.5** in the Java binding (closes the case-insensitive deserialization bypass advisory, the last open Dependabot alert).
- **Lint cleanup**: removed a stray debug print in the item search path, replaced nil Contexts with `context.Background()` in the in-memory B-Tree wrapper, finished the typed context key for the vectorized-spaces map, normalized error strings, dropped dead nil checks.

## v5.3.6
- **Maintenance rebuild**: fixed v5.3.5/v5.3.6 release pipeline failures by building the whole `knowledge_compiler` package and bumping the build image to Go 1.26.4. No library code changes.

## v5.3.5
- **B-Tree node slot allocation and L1 cache handling optimized** for better throughput on hot paths.
- **L2 cache eviction policy reworked** for standalone mode -- smarter eviction under memory pressure.
- **`NewBtree`/`OpenBtree` safe multi-open**: the same named B-Tree can now be opened multiple times within a single transaction without data races. Stress tests updated to cover this.
- **Range-over-func iterators for the in-memory B-Tree**: `All()` and `Range(from, to)` return `iter.Seq2` so callers can `for k, v := range b3.Range(102, 104)`. Range seeks straight to the start key; both are covered by unit tests. Quickstart example and demo GIF updated to use them.
- **Security: cleared all 32 Dependabot alerts** (7 critical). Go: golang.org/x/crypto 0.52.0, golang.org/x/net 0.55.0, go-git/v5 5.19.1, go-billy/v5 5.9.0, cloudflare/circl 1.6.3. Java binding: jackson-databind 2.19.0 to 2.21.4 (fixes CVE PolymorphicTypeValidator bypass, array subtype allowlist bypass, InetSocketAddress SSRF, case-insensitive deserialization bypass).
- **Gated delivery pipeline** (`.github/workflows/deliver.yml`): every push to master runs build, tests, container packaging to GHCR (`sop-quickstart`), and a staging smoke test. Production promotion (image `:stable` tag plus GitHub Pages site deploy) sits behind a manual approval on the `production` environment.
- **Quickstart example** (`examples/quickstart`): zero-infrastructure in-memory B-Tree walkthrough (add, find, update, ordered scan). Packaged as a distroless container via `Dockerfile.quickstart`.
- **README demo GIF** recorded from the quickstart run; project site landing page added (`index.md`).
- **Root directory cleanup**: 26 documentation files moved to `docs/`, 13 shell scripts moved to `scripts/`. README and workflow references updated. Root now contains only source code, standard project files (LICENSE, CONTRIBUTING, etc.), and build configs.

## SOP V2 build 54 (Upcoming)
- **Gate 1 Advanced KB Routing**: Major enhancements to specialized focused routing for knowledge base queries.
    - **Root Category Navigation**: Query `omni:<kb>` to display all root categories with item counts and subcategory information.
        - Example: `omni:sop` shows all top-level categories in the SOP knowledge base
        - Provides directory-style exploration without needing to know category names upfront
        - Navigation hints included for deeper exploration (e.g., "Navigate: omni:sop:language")
        - **Pagination**: 20 categories per page with `:page:<number>` or `/page/<number>` syntax
            - `omni:sop:page:2` or `omni:sop/page/2` - View page 2 of root categories
            - `omni:sop:language:page:3` or `omni:sop/language/page/3` - View page 3 of subcategories
            - Supports both `:` and `/` as separators (matches user's query style)
            - Shows page info: "(Page 2 of 5, showing 21-40 of 87)"
            - Navigation hints: "Previous: omni:sop:page:1 | Next: omni:sop:page:3"
            - LLM filtering suggestion for large sets (>40 categories)
    - **`:llm <instruction>` Meta-Token**: Added support for explicit LLM post-processing instructions using `:llm` suffix (e.g., `omni:sop:operations:performance:llm summarize top 3`).
        - **Clean Query Separation**: The `:llm` meta-token is automatically stripped from the KB search query and treated as post-retrieval guidance.
        - **TaskContextClassification Fields**: Added `CleanQuery` and `LLMInstruction` fields to properly separate user intent from meta-commands.
        - **Three-Way Routing**: Intelligent decision-making based on result count and `:llm` presence:
            - `:llm` present → LLM processes with instruction (highest priority)
            - 1-5 matches → Direct display (no LLM)
            - 6+ matches → Automatic LLM summarization
    - **Flexible Hierarchy Support**: Full support for any-depth category paths (e.g., `omni:kb:cat1:subcat1.1:subsubcat1.1.1:...`).
    - **Subcategory Navigation**: When a category path has no direct items (and no `:llm` instruction), automatically returns child categories with item counts and descriptions as navigation hints.
    - **Enhanced Parsing**: New `stripLLMInstruction()` function ensures consistent meta-token extraction across all query patterns.
    - **Architecture Improvements**: 
        - `getSubcategories()` function for root and path-level category display
        - `buildKBEnrichedQuery()` now uses clean queries without meta-tokens for proper LLM context
        - `trySpecializedFocusedRouting()` handles root navigation, flexible hierarchy, and meta-token parsing
        - Comprehensive test coverage for all routing patterns and hierarchy depths
    - **Roadmap - Quoted Text Search**: Proposed support for combined category + text queries (e.g., `omni:sop:language bindings "java tutorial"`).
    - **Documentation Updates**: Updated `AI_COPILOT.md`, `AI_COPILOT_USAGE.md`, and `IMPLEMENTATION.md` with comprehensive routing guides including root category navigation.

## SOP V2 build 53 (Upcoming)
- **Schema Format Enhancement**: Introduced flat schema format for better LLM understanding and correlation with Store Relations.
    - **New Fields**: Added `FlatSchema`, `KeyFields`, and `ValueFields` to `StoreInfo` for improved schema representation.
    - **Flat Schema**: Uses flat format without prefixes (e.g., `{"key": "string", "first_name": "string", "age": "number"}`) that directly correlates with relation field names.
    - **Field Lists**: `KeyFields` and `ValueFields` arrays explicitly identify which fields belong to the Key vs Value, enabling LLMs to correctly prefix fields when generating SQL-like predicates.
    - **LLM Compatibility**: The flat format follows JSON Schema standards and eliminates cognitive load for LLMs when mapping relation field names to schema fields.
    - **Backward Compatibility**: The legacy prefixed `Schema` field (e.g., `{"Key": "string", "Value.first_name": "string"}`) is maintained for existing tools and will be deprecated in a future major version.
    - **Automatic Inference**: Schema inference automatically populates both formats during B-Tree item insertion.
    - **Updated Instructions**: AI Copilot prompts now reference the flat schema format and guide LLMs to use `key_fields` and `value_fields` for proper field prefix determination.
- **Refactor**: Refactored `IndexSpecification` and `StoreInfo` to separate sorting logic from index definitions.
    - **CEL Expression**: The `CELexpression` field in `StoreInfo` is now the primary source for custom sorting logic.
    - **IndexSpecification**: Now strictly defines the fields used for indexing and optimization.
    - **Backward Compatibility**: Existing data stores where `IndexSpecification` contained the CEL expression are automatically detected and supported. No manual migration is required.
    - **Benefit**: This separation allows for cleaner metadata and enables the "Dual-Mode" architecture where native Go comparers and dynamic CEL expressions can coexist and interoperate seamlessly.
- **AI Copilot & Chat**:
    - **Structured Execution Results**: Enhanced the Script Execution Engine to emit structured events for every execution step (`step_start`, `record`, `outputs`). This ensures consistent real-time feedback for long-running scripts.
    - **Step Visibility**: The Chat interface and Script Runner now clearly demarcate each step (e.g., "**Step 1:** select"), providing better observability into the agent's reasoning process.
    - **Execution Indexing**: Implemented robust step indexing propagation to track progress across complex control flows and streamed results.
    - **Grounded Join Repair**: Tightened `execute_script` join guidance so multi-store repair prefers researched `relation + target` paths over invented join mappings, and clarified recovery prompts now preserve validation category, suggested fix examples, and attempted mappings when escalation to clarification is required.
- **UI Enhancements (Data Manager)**:
    - **CEL Editor**: Added a dedicated modal for editing `StoreInfo.CELexpression` with auto-generation capabilities based on Index Specifications.
    - **Bulk Delete**: Implemented a selection column in the data grid allowing users to select and delete multiple items at once.
    - **Mobile Support**: Improved responsiveness for mobile devices, including a fullscreen mode for the AI Chat Assistant.
    - **UX Improvements**: Added "Escape" key support for closing modals and improved column resizing behavior.

## SOP V2 build 52
- **Added a Data Browser utility**: A web-based tool to inspect and navigate SOP B-Tree repositories.
    - **Store Listing**: View all B-Trees in a registry.
    - **Data Grid**: Browse key/value pairs with pagination.
    - **Navigation**: Seamlessly navigate between data pages (Next/Previous).
    - **Search**: Find specific records using complex key inputs.
    - **JSON Inspection**: View complex value structures as formatted JSON.
