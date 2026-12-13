import Foundation
import JoltrinSwift

/// Where the sample keeps its runbook, key, used nonces, gate state and receipts.
/// Everything is local. Nothing here talks to a network or deploys anything.
public struct DemoEnvironment: Sendable {
    public static let workflow = "staging-deploy"
    public static let planStep = "plan-deploy"
    public static let approveStep = "approve-deploy"
    public static let session = "demo"

    /// plan-deploy must be recorded before approve-deploy is allowed.
    public static let runbook = """
        {"workflows":{"staging-deploy":{
         "steps":[
          {"id":"plan-deploy","establishes":["planned"]},
          {"id":"approve-deploy","requires":["planned"],"establishes":["approved"]}],
         "safety":[{"name":"no-approve-without-plan","forbidden":"approved","requires":"planned"}]}}}
        """

    public let directory: URL

    public init(directory: URL? = nil) {
        self.directory = directory
            ?? FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("JoltrinSwiftDemo", isDirectory: true)
    }

    public func makeGuard() throws -> ActionGuard {
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        let runbookURL = directory.appendingPathComponent("runbooks.json")
        if !FileManager.default.fileExists(atPath: runbookURL.path) {
            try DemoEnvironment.runbook.write(to: runbookURL, atomically: true, encoding: .utf8)
        }
        let gate = Gate(
            runbooks: runbookURL, workflow: DemoEnvironment.workflow,
            stateDirectory: directory.appendingPathComponent("gate-state"))
        return ActionGuard(
            gate: gate,
            signer: try ReceiptSigner.loadOrCreate(at: directory.appendingPathComponent("receipt.key")),
            nonces: try FileNonceStore(url: directory.appendingPathComponent("nonces.txt")),
            issuer: "joltrin-swift-demo")
    }

    /// Appends the receipt to receipts.jsonl so you can inspect it afterwards.
    public func save(_ receipt: Receipt) throws {
        let line = try JSONEncoder().encode(receipt) + Data("\n".utf8)
        let url = directory.appendingPathComponent("receipts.jsonl")
        if let handle = try? FileHandle(forWritingTo: url) {
            defer { try? handle.close() }
            try handle.seekToEnd()
            try handle.write(contentsOf: line)
        } else {
            try line.write(to: url)
        }
    }
}
