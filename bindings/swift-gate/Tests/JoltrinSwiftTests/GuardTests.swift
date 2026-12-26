import CryptoKit
import XCTest

@testable import JoltrinSwift

actor Counter {
    private(set) var value = 0
    func bump() { value += 1 }
}

let allowedJSON = #"{"decision":"allowed","trace":["plan","apply"]}"#
let blockedJSON =
    #"{"decision":"blocked","reason":"apply needs plan","next":"apply","run_first":["plan"],"trace":[]}"#

func fakeGate(_ json: String, calls: Counter = Counter()) -> Gate {
    Gate(
        runbooks: URL(fileURLWithPath: "/runbooks.json"), workflow: "infra",
        runner: { _ in
            await calls.bump()
            return ProcessResult(stdout: json, stderr: "", status: json.contains("blocked") ? 1 : 0)
        })
}

func makeGuard(_ gate: Gate, nonces: any NonceStore = InMemoryNonceStore()) -> (ActionGuard, ReceiptSigner) {
    let signer = ReceiptSigner()
    return (ActionGuard(gate: gate, signer: signer, nonces: nonces, issuer: "test-app"), signer)
}

final class GateParsingTests: XCTestCase {
    func testParsesAllowed() throws {
        XCTAssertEqual(try Gate.parseDecision(allowedJSON), .allowed(trace: ["plan", "apply"]))
    }

    func testParsesBlockedWithWhatToRunFirst() throws {
        guard case .blocked(let reason, _, let first, _) = try Gate.parseDecision(blockedJSON) else {
            return XCTFail("want blocked")
        }
        XCTAssertEqual(reason, "apply needs plan")
        XCTAssertEqual(first, ["plan"])
    }

    func testRejectsUnknownDecisionAndBadJSON() {
        XCTAssertThrowsError(try Gate.parseDecision(#"{"decision":"maybe"}"#))
        XCTAssertThrowsError(try Gate.parseDecision("not json"))
    }

    func testValuesThatLookLikeFlagsNeverReachTheBinary() async {
        let calls = Counter()
        let gate = fakeGate(allowedJSON, calls: calls)
        for (session, step) in [("s1", "--reset"), ("s1", "--json"), ("--reset", "plan"), ("../x", "plan"), ("a b", "plan"), ("s1", "")] {
            do {
                _ = try await gate.check(session: session, step: step)
                XCTFail("expected \(session) \(step) to be refused")
            } catch {}
        }
        let count = await calls.value
        XCTAssertEqual(count, 0)
    }

    func testMissingBinaryGivesAClearError() async {
        setenv("JOLTRIN_BIN", "/nonexistent/sop-mcp-server", 1)
        defer { unsetenv("JOLTRIN_BIN") }
        let gate = Gate(runbooks: URL(fileURLWithPath: "/r.json"), workflow: "w")
        do {
            _ = try await gate.check(session: "s", step: "x")
            XCTFail("expected an error")
        } catch let error as GateError {
            XCTAssertTrue("\(error)".contains("JOLTRIN_BIN"), "\(error)")
        } catch {
            XCTFail("\(error)")
        }
    }
}

final class ActionGuardTests: XCTestCase {
    func testAllowedActionRunsAndReturnsAVerifiableReceipt() async throws {
        let (guarded, signer) = makeGuard(fakeGate(allowedJSON))
        let request = ActionRequest(action: "apply infra", session: "s1", step: "apply")
        let done = try await guarded.perform(request, confirm: { true }, action: { "done" })
        XCTAssertEqual(done.result, "done")
        let payload = try ReceiptSigner.verify(done.receipt, expectedPublicKey: signer.publicKey)
        XCTAssertEqual(payload.step, "apply")
        XCTAssertEqual(payload.outcome, "succeeded")
        XCTAssertEqual(payload.trace, ["plan", "apply"])
        XCTAssertTrue(payload.confirmed)
        XCTAssertEqual(payload.issuer, "test-app")
    }

    func testBlockedStepNeverRuns() async throws {
        let (guarded, _) = makeGuard(fakeGate(blockedJSON))
        let ran = Counter()
        do {
            _ = try await guarded.perform(
                ActionRequest(action: "apply", session: "s1", step: "apply"),
                confirm: { true }, action: { await ran.bump() })
            XCTFail("expected blocked")
        } catch ActionGuardError.blocked(_, let first) {
            XCTAssertEqual(first, ["plan"])
        }
        let count = await ran.value
        XCTAssertEqual(count, 0)
    }

    func testDeclinedConfirmationNeverReachesTheGateOrTheAction() async throws {
        let calls = Counter()
        let ran = Counter()
        let (guarded, _) = makeGuard(fakeGate(allowedJSON, calls: calls))
        do {
            _ = try await guarded.perform(
                ActionRequest(action: "apply", session: "s1", step: "apply"),
                confirm: { false }, action: { await ran.bump() })
            XCTFail("expected notConfirmed")
        } catch ActionGuardError.notConfirmed {}
        let gateCalls = await calls.value
        let actionRuns = await ran.value
        XCTAssertEqual(gateCalls, 0)
        XCTAssertEqual(actionRuns, 0)
    }

    func testSameRequestCannotRunTwice() async throws {
        let (guarded, _) = makeGuard(fakeGate(allowedJSON))
        let ran = Counter()
        let request = ActionRequest(action: "apply", session: "s1", step: "apply")
        _ = try await guarded.perform(request, confirm: { true }, action: { await ran.bump() })
        do {
            _ = try await guarded.perform(request, confirm: { true }, action: { await ran.bump() })
            XCTFail("expected replayed")
        } catch ActionGuardError.replayed {}
        let count = await ran.value
        XCTAssertEqual(count, 1)
    }

    func testTwoAtOnceWithTheSameNonceRunOnce() async throws {
        let (guarded, _) = makeGuard(fakeGate(allowedJSON))
        let ran = Counter()
        let request = ActionRequest(action: "apply", session: "s1", step: "apply", nonce: "same")
        await withTaskGroup(of: Void.self) { group in
            for _ in 0..<8 {
                group.addTask {
                    _ = try? await guarded.perform(request, confirm: { true }, action: { await ran.bump() })
                }
            }
        }
        let count = await ran.value
        XCTAssertEqual(count, 1)
    }

    func testFailedActionThrowsWithASignedFailureReceipt() async throws {
        struct Boom: Error {}
        let (guarded, signer) = makeGuard(fakeGate(allowedJSON))
        do {
            _ = try await guarded.perform(
                ActionRequest(action: "apply", session: "s1", step: "apply"),
                confirm: { true }, action: { () async throws -> Int in throw Boom() })
            XCTFail("expected executionFailed")
        } catch ActionGuardError.executionFailed(_, let receipt) {
            let payload = try ReceiptSigner.verify(receipt, expectedPublicKey: signer.publicKey)
            XCTAssertEqual(payload.outcome, "failed")
        }
    }

    func testTwoStoresOnTheSameFileAcceptANonceOnce() async throws {
        let url = FileManager.default.temporaryDirectory
            .appendingPathComponent("nonces-\(UUID().uuidString)/nonces.txt")
        let a = try FileNonceStore(url: url)
        let b = try FileNonceStore(url: url)
        let accepted = await withTaskGroup(of: Bool.self) { group -> Int in
            for i in 0..<40 {
                group.addTask { (try? await (i % 2 == 0 ? a : b).insert("same")) ?? false }
            }
            var n = 0
            for await ok in group where ok { n += 1 }
            return n
        }
        XCTAssertEqual(accepted, 1)
    }

    func testTwoStoresDoNotLoseEachOthersNonces() async throws {
        let url = FileManager.default.temporaryDirectory
            .appendingPathComponent("nonces-\(UUID().uuidString)/nonces.txt")
        let a = try FileNonceStore(url: url)
        let b = try FileNonceStore(url: url)
        await withTaskGroup(of: Void.self) { group in
            for i in 0..<40 {
                group.addTask { _ = try? await (i % 2 == 0 ? a : b).insert("n\(i)") }
            }
        }
        let fresh = try FileNonceStore(url: url)
        for i in 0..<40 {
            let again = try await fresh.insert("n\(i)")
            XCTAssertFalse(again, "n\(i) was lost")
        }
    }

    func testNonceFileSurvivesARestart() async throws {
        let url = FileManager.default.temporaryDirectory
            .appendingPathComponent("nonces-\(UUID().uuidString)/nonces.txt")
        let first = try FileNonceStore(url: url)
        let a = try await first.insert("n1")
        XCTAssertTrue(a)
        let second = try FileNonceStore(url: url)
        let b = try await second.insert("n1")
        XCTAssertFalse(b)
        let c = try await second.insert("n2")
        XCTAssertTrue(c)
    }

    func testNonceContainingNewlineIsRejected() async throws {
        let url = FileManager.default.temporaryDirectory
            .appendingPathComponent("nonces-\(UUID().uuidString)/nonces.txt")
        let store = try FileNonceStore(url: url)
        do {
            _ = try await store.insert("first\nsecond")
            XCTFail("expected newline nonce to be rejected")
        } catch {
            XCTAssertEqual(
                (error as? LocalizedError)?.errorDescription,
                "nonce must not contain a newline")
        }
    }
}

final class ReceiptTests: XCTestCase {
    func testChangedPayloadFailsVerification() throws {
        let signer = ReceiptSigner()
        var receipt = try signer.sign(sample())
        var bytes = Data(base64Encoded: receipt.payload)!
        bytes[bytes.startIndex + 5] ^= 0x01
        receipt.payload = bytes.base64EncodedString()
        XCTAssertThrowsError(try ReceiptSigner.verify(receipt)) {
            XCTAssertEqual($0 as? ReceiptError, .badSignature)
        }
    }

    func testReceiptFromAnotherKeyIsRejectedWhenYouNameYourKey() throws {
        let receipt = try ReceiptSigner().sign(sample())
        XCTAssertThrowsError(try ReceiptSigner.verify(receipt, expectedPublicKey: ReceiptSigner().publicKey)) {
            XCTAssertEqual($0 as? ReceiptError, .wrongKey)
        }
    }

    func testKeyFileIsStableAndOwnerOnly() throws {
        let url = FileManager.default.temporaryDirectory
            .appendingPathComponent("key-\(UUID().uuidString)/receipt.key")
        let a = try ReceiptSigner.loadOrCreate(at: url)
        let b = try ReceiptSigner.loadOrCreate(at: url)
        XCTAssertEqual(a.publicKey, b.publicKey)
        let mode = try FileManager.default.attributesOfItem(atPath: url.path)[.posixPermissions] as? Int
        XCTAssertEqual(mode, 0o600)
    }

    /// A new key in place of a damaged one would leave every older receipt with a key the app no longer has.
    func testDamagedKeyFileIsAnErrorAndIsKept() throws {
        let url = FileManager.default.temporaryDirectory
            .appendingPathComponent("key-\(UUID().uuidString)/receipt.key")
        try FileManager.default.createDirectory(
            at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        for damaged in [Data(), Data("not a key".utf8), Data([0xff, 0xfe])] {
            try damaged.write(to: url)
            XCTAssertThrowsError(try ReceiptSigner.loadOrCreate(at: url)) {
                XCTAssertEqual($0 as? ReceiptError, .badKeyFile(url.path))
                XCTAssertTrue($0.localizedDescription.contains(url.path))
            }
            XCTAssertEqual(try Data(contentsOf: url), damaged)
        }
    }

    func testUnreadableKeyFileIsAnErrorAndIsKept() throws {
        let url = FileManager.default.temporaryDirectory
            .appendingPathComponent("key-\(UUID().uuidString)/receipt.key")
        let first = try ReceiptSigner.loadOrCreate(at: url)
        try FileManager.default.setAttributes([.posixPermissions: 0], ofItemAtPath: url.path)
        XCTAssertThrowsError(try ReceiptSigner.loadOrCreate(at: url))
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
        XCTAssertEqual(try ReceiptSigner.loadOrCreate(at: url).publicKey, first.publicKey)
    }

    /// Everyone who starts at the same time has to end up with the key that is in the file.
    func testConcurrentFirstUseGivesOneKey() throws {
        for _ in 0..<20 {
            let url = FileManager.default.temporaryDirectory
                .appendingPathComponent("key-\(UUID().uuidString)/receipt.key")
            let lock = NSLock()
            nonisolated(unsafe) var keys: [Data?] = []
            DispatchQueue.concurrentPerform(iterations: 8) { _ in
                let key = try? ReceiptSigner.loadOrCreate(at: url).publicKey
                lock.withLock { keys.append(key) }
            }
            XCTAssertEqual(Set(keys), [try ReceiptSigner.loadOrCreate(at: url).publicKey])
            let files = try FileManager.default.contentsOfDirectory(atPath: url.deletingLastPathComponent().path)
            XCTAssertEqual(files, ["receipt.key"])
        }
    }

    func sample() -> ReceiptPayload {
        ReceiptPayload(
            issuer: "test-app", action: "a", session: "s", step: "x", nonce: "n", decision: "allowed",
            trace: ["x"], confirmed: true, outcome: "succeeded", issuedAt: "2026-01-01T00:00:00Z")
    }
}

final class ProcessRunnerTests: XCTestCase {
    /// A child that writes far more than a pipe buffer to stderr before it writes to stdout must not hang us.
    func testLargeStderrDoesNotBlockTheRunner() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("fake-bin-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let script = dir.appendingPathComponent("noisy")
        let body = "#!/bin/sh\nhead -c 300000 /dev/zero | tr '\\0' x >&2\necho '{\"decision\":\"allowed\",\"trace\":[]}'\n"
        try body.write(to: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: script.path)
        setenv("JOLTRIN_BIN", script.path, 1)
        defer { unsetenv("JOLTRIN_BIN") }
        let gate = Gate(runbooks: URL(fileURLWithPath: "/r.json"), workflow: "w")
        let decision = try await gate.check(session: "s", step: "x")
        XCTAssertEqual(decision, .allowed(trace: []))
    }
}
