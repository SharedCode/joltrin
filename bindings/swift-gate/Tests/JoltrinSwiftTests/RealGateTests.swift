import XCTest

@testable import JoltrinSwift

/// Runs against a real sop-mcp-server. Set JOLTRIN_BIN to a built binary.
/// Without it these tests print a note and pass, so `swift test` works anywhere.
final class RealGateTests: XCTestCase {
    static let runbook = """
        {"workflows":{"infra":{
         "steps":[
          {"id":"plan","establishes":["planned"]},
          {"id":"apply","requires":["planned"],"establishes":["applied"]}],
         "safety":[{"name":"no-apply-without-plan","forbidden":"applied","requires":"planned"}]}}}
        """

    func makeGate() throws -> Gate? {
        guard let bin = ProcessInfo.processInfo.environment[Gate.binaryEnvironmentVariable], !bin.isEmpty else {
            print("note: set JOLTRIN_BIN to a built sop-mcp-server to run \(name)")
            return nil
        }
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("joltrin-swift-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let runbooks = dir.appendingPathComponent("runbooks.json")
        try Self.runbook.write(to: runbooks, atomically: true, encoding: .utf8)
        return Gate(runbooks: runbooks, workflow: "infra", stateDirectory: dir.appendingPathComponent("state"))
    }

    func testApplyIsBlockedUntilPlanIsRecorded() async throws {
        guard let gate = try makeGate() else { return }
        guard case .blocked(_, _, let first, _) = try await gate.check(session: "s1", step: "apply") else {
            return XCTFail("want blocked")
        }
        XCTAssertEqual(first, ["plan"])
        let plan = try await gate.check(session: "s1", step: "plan")
        XCTAssertTrue(plan.isAllowed)
        let apply = try await gate.check(session: "s1", step: "apply")
        XCTAssertEqual(apply, .allowed(trace: ["plan", "apply"]))
    }

    func testGuardWithTheRealGateRefusesOutOfOrderThenAllowsInOrder() async throws {
        guard let gate = try makeGate() else { return }
        let guarded = ActionGuard(
            gate: gate, signer: ReceiptSigner(), nonces: InMemoryNonceStore(), issuer: "real-gate-test")
        do {
            _ = try await guarded.perform(
                ActionRequest(action: "apply", session: "g1", step: "apply"), confirm: { true }, action: { 1 })
            XCTFail("apply must be blocked before plan")
        } catch ActionGuardError.blocked(_, let first) {
            XCTAssertEqual(first, ["plan"])
        }
        _ = try await guarded.perform(
            ActionRequest(action: "plan", session: "g1", step: "plan"), confirm: { true }, action: { 1 })
        let done = try await guarded.perform(
            ActionRequest(action: "apply", session: "g1", step: "apply"), confirm: { true }, action: { 2 })
        XCTAssertEqual(done.result, 2)
    }

    func testResetForgetsTheSession() async throws {
        guard let gate = try makeGate() else { return }
        _ = try await gate.check(session: "r1", step: "plan")
        try await gate.reset(session: "r1")
        guard case .blocked = try await gate.check(session: "r1", step: "apply") else {
            return XCTFail("after reset apply must be blocked again")
        }
    }
}
