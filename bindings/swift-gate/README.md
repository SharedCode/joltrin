# JoltrinSwift

Swift package that checks a Joltrin decision before an app action runs, and writes a signed receipt afterwards. It wraps `sop-mcp-server gate` the same way `bindings/rust-gate` does, so the ordering rules come from the Go engine. There is no second policy engine.

It is for apps that expose actions to people or agents, such as an App Intent, and want "may this run now?" answered outside the code that runs it.

## What it does

`ActionGuard.perform` runs four checks in this order, then the action:

1. The request has not been used before (single-use nonce, kept in a file so it survives a restart).
2. The person confirmed.
3. The gate allows the step, given the steps already recorded in this session.
4. The action runs, and a signed receipt records the outcome, success or failure.

Signing in is not permission. For an App Intent, set `authenticationPolicy` so the system unlocks the device, and keep the runbook as the rule for what is allowed.

## Try it

You need macOS 15 or later, Xcode 16 or later, and Go to build the binary (this repo's `gate` command is newer than the latest release).

```bash
go build -o /tmp/sop-mcp-server ./cmd/sop-mcp-server
cd bindings/swift-gate
JOLTRIN_BIN=/tmp/sop-mcp-server swift test
```

Without `JOLTRIN_BIN` the tests that need the real binary print a note and pass, and the rest still run.

## Use it

Add a path dependency, then:

```swift
import JoltrinSwift

let gate = Gate(runbooks: runbookURL, workflow: "staging-deploy")
let guarded = ActionGuard(
    gate: gate,
    signer: try ReceiptSigner.loadOrCreate(at: keyURL),
    nonces: try FileNonceStore(url: noncesURL),
    issuer: "my-app")

let request = ActionRequest(action: "approve v1.2", session: "demo", step: "approve-deploy")
let done = try await guarded.perform(request, confirm: { await askThePerson() }, action: { try await approve() })
```

Errors say what to do: `blocked` lists the steps to run first, `replayed` names the used request, `notConfirmed` means nothing ran.

`Sources/JoltrinIntentsExample` has two App Intents (plan, then approve a staging deploy) and an `AppShortcutsProvider`. They only write a local receipt. They deploy nothing.

## Receipts

A receipt is `{payload, signature, publicKey}`, all base64. `payload` is the exact JSON that was signed, and the signature is Ed25519 over those bytes, so any language can check it. `bindings/swift-gate/conformance_test.go` does that in Go against a receipt Swift wrote, and the Swift tests check one Go wrote.

A receipt shows that this app decided and signed. It does not show the outside system did what was asked, and it is not signed or endorsed by Apple or any platform service. Pass the public key you trust to `ReceiptSigner.verify`, or it only proves the receipt was not changed after signing.

## What is verified

- Unit tests with a fake gate, tests against a real `sop-mcp-server`, and a Go and Swift receipt check, on macOS with Xcode 26.2 and Swift 6.2.
- The App Intents example builds. It has not been run through Siri or the Shortcuts app, and Siri needs a real device and an app bundle, which this package does not include.

## Limits

- macOS only for now. The package starts a process, which iOS does not allow.
- The gate records a step as allowed when it answers, before the action runs. A failed action still counts as done in the gate's session, so reset the session if you retry.
- The signing key is a file with owner-only permissions. A real app should keep it in the Keychain.
- It starts the `sop-mcp-server` binary for every check. That is fine for a person approving actions. For many checks a second, run `sop-mcp-server gate-serve` and call it over HTTP instead (see `examples/gate-sidecar`).
- It only guards actions you route through it.
