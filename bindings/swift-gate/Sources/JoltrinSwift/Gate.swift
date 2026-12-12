import Foundation

/// The answer from `sop-mcp-server gate`.
public enum Decision: Equatable, Sendable {
    case allowed(trace: [String])
    case blocked(reason: String, next: String, runFirst: [String], trace: [String])

    public var isAllowed: Bool {
        if case .allowed = self { return true }
        return false
    }
}

public enum GateError: Error, Equatable, CustomStringConvertible {
    case binaryNotFound(String)
    case usage(String)
    case failed(String)
    case badOutput(String)

    public var description: String {
        switch self {
        case .binaryNotFound(let why):
            return "could not start sop-mcp-server (\(why)). Install it or set JOLTRIN_BIN to its path"
        case .usage(let m): return "gate rejected the request: \(m)"
        case .failed(let m): return "gate failed: \(m)"
        case .badOutput(let m): return "unexpected gate output: \(m)"
        }
    }
}

public struct ProcessResult: Sendable {
    public var stdout: String
    public var stderr: String
    public var status: Int32
    public init(stdout: String, stderr: String, status: Int32) {
        self.stdout = stdout
        self.stderr = stderr
        self.status = status
    }
}

private final class DataBox: @unchecked Sendable {
    var data = Data()
}

/// Asks `sop-mcp-server gate` whether an agent step may run, given the steps already
/// allowed in this session. It starts the binary for each question, like the Rust
/// `joltrin-gate` crate. It checks ordering only. It does not run the step.
public struct Gate: Sendable {
    public typealias Runner = @Sendable (_ arguments: [String]) async throws -> ProcessResult

    public static let binaryEnvironmentVariable = "JOLTRIN_BIN"

    let runbooks: String
    let workflow: String
    let stateDirectory: String?
    let run: Runner

    /// - Parameter runner: replace how the binary is started. Tests use this; apps normally leave it.
    public init(runbooks: URL, workflow: String, stateDirectory: URL? = nil, runner: Runner? = nil) {
        self.runbooks = runbooks.path
        self.workflow = workflow
        self.stateDirectory = stateDirectory?.path
        self.run = runner ?? Gate.processRunner()
    }

    public func check(session: String, step: String) async throws -> Decision {
        try Gate.validate(session: session, step: step)
        let out = try await run(["gate", "--json"] + stateArguments + [runbooks, workflow, session, step])
        if !out.stdout.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return try Gate.parseDecision(out.stdout)
        }
        throw Gate.failure(out)
    }

    /// Forget the steps recorded for a session.
    public func reset(session: String) async throws {
        try Gate.validate(session: session, step: "x")
        let out = try await run(["gate", "--reset"] + stateArguments + [runbooks, workflow, session])
        if out.status != 0 { throw Gate.failure(out) }
    }

    /// The gate reads any "--json" or "--reset" among its arguments as a flag, so a value that starts
    /// with a dash could change what a call does. Sessions follow the gate's own naming rule.
    static func validate(session: String, step: String) throws {
        let ok = session.range(of: "^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$", options: .regularExpression) != nil
        if !ok {
            throw GateError.usage("session must be 1 to 128 letters, digits, dots, dashes or underscores, and start with a letter or digit")
        }
        if step.isEmpty || step.hasPrefix("-") {
            throw GateError.usage("step must not be empty or start with a dash")
        }
    }

    var stateArguments: [String] {
        stateDirectory.map { ["--state-dir", $0] } ?? []
    }

    static func failure(_ out: ProcessResult) -> GateError {
        let text = out.stderr.trimmingCharacters(in: .whitespacesAndNewlines)
        return out.status == 2 ? .usage(text) : .failed(text.isEmpty ? "exit status \(out.status)" : text)
    }

    private struct Wire: Decodable {
        var decision: String
        var reason: String?
        var next: String?
        var run_first: [String]?
        var trace: [String]?
    }

    public static func parseDecision(_ json: String) throws -> Decision {
        let wire: Wire
        do {
            wire = try JSONDecoder().decode(Wire.self, from: Data(json.utf8))
        } catch {
            throw GateError.badOutput("\(error)")
        }
        switch wire.decision {
        case "allowed":
            return .allowed(trace: wire.trace ?? [])
        case "blocked":
            return .blocked(
                reason: wire.reason ?? "", next: wire.next ?? "",
                runFirst: wire.run_first ?? [], trace: wire.trace ?? [])
        default:
            throw GateError.badOutput("unknown decision \"\(wire.decision)\"")
        }
    }

    /// Starts `$JOLTRIN_BIN`, or `sop-mcp-server` from PATH.
    public static func processRunner() -> Runner {
        return { arguments in
            let env = ProcessInfo.processInfo.environment
            let process = Process()
            if let bin = env[binaryEnvironmentVariable], !bin.isEmpty {
                process.executableURL = URL(fileURLWithPath: bin)
                process.arguments = arguments
            } else {
                process.executableURL = URL(fileURLWithPath: "/usr/bin/env")
                process.arguments = ["sop-mcp-server"] + arguments
            }
            let outPipe = Pipe()
            let errPipe = Pipe()
            process.standardOutput = outPipe
            process.standardError = errPipe
            return try await withCheckedThrowingContinuation { continuation in
                DispatchQueue.global().async {
                    do {
                        try process.run()
                    } catch {
                        continuation.resume(throwing: GateError.binaryNotFound("\(error.localizedDescription)"))
                        return
                    }
                    // Close our copy of the write ends, so end of file arrives when the child exits.
                    try? outPipe.fileHandleForWriting.close()
                    try? errPipe.fileHandleForWriting.close()
                    // Read both pipes at once. Reading one to the end first could block forever
                    // if the other filled its buffer.
                    let errBox = DataBox()
                    let errRead = DispatchGroup()
                    errRead.enter()
                    DispatchQueue.global().async {
                        errBox.data = errPipe.fileHandleForReading.readDataToEndOfFile()
                        errRead.leave()
                    }
                    let outData = outPipe.fileHandleForReading.readDataToEndOfFile()
                    errRead.wait()
                    let errData = errBox.data
                    process.waitUntilExit()
                    // `env` exits 127 when the program is not on PATH.
                    if process.terminationStatus == 127 && outData.isEmpty {
                        continuation.resume(throwing: GateError.binaryNotFound("not found on PATH"))
                        return
                    }
                    continuation.resume(returning: ProcessResult(
                        stdout: String(decoding: outData, as: UTF8.self),
                        stderr: String(decoding: errData, as: UTF8.self),
                        status: process.terminationStatus))
                }
            }
        }
    }
}
