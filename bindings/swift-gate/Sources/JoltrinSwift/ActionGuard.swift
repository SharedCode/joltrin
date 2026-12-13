import Foundation

public struct ActionRequest: Sendable {
    public var action: String
    public var session: String
    public var step: String
    /// Single use. A second request with the same nonce is refused.
    public var nonce: String

    public init(action: String, session: String, step: String, nonce: String = UUID().uuidString) {
        self.action = action
        self.session = session
        self.step = step
        self.nonce = nonce
    }
}

public enum ActionGuardError: Error, CustomStringConvertible {
    case replayed(nonce: String)
    case notConfirmed
    case blocked(reason: String, runFirst: [String])
    /// The action started and threw. `receipt` records the failure.
    case executionFailed(message: String, receipt: Receipt)

    public var description: String {
        switch self {
        case .replayed(let n): return "request \(n) was already used"
        case .notConfirmed: return "the user did not confirm"
        case .blocked(let reason, let first):
            return first.isEmpty ? "blocked: \(reason)" : "blocked: \(reason). Run \(first.joined(separator: ", ")) first"
        case .executionFailed(let m, _): return "the action failed: \(m)"
        }
    }
}

/// Remembers which nonces were used. The file form survives a restart, which matters because an
/// App Intent can run in a short-lived process.
public protocol NonceStore: Sendable {
    /// Returns false when the nonce was already used. Records it either way.
    func insert(_ nonce: String) async throws -> Bool
}

private struct InvalidNonceError: LocalizedError {
    var errorDescription: String? { "nonce must not contain a newline" }
}

public actor InMemoryNonceStore: NonceStore {
    private var seen: Set<String> = []
    public init() {}
    public func insert(_ nonce: String) async throws -> Bool { seen.insert(nonce).inserted }
}

/// Keeps used nonces in a file. The check and the write happen under an exclusive file lock, so two
/// app processes, such as two App Intent runs, cannot both accept the same nonce, and neither can
/// lose the other's entry.
public actor FileNonceStore: NonceStore {
    private let url: URL

    public init(url: URL) throws {
        self.url = url
        try FileManager.default.createDirectory(
            at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
    }

    public func insert(_ nonce: String) async throws -> Bool {
        guard !nonce.contains("\n") else { throw InvalidNonceError() }
        let fd = open(url.path, O_RDWR | O_CREAT | O_APPEND, 0o600)
        guard fd >= 0 else { throw CocoaError(.fileWriteUnknown) }
        defer { close(fd) }
        guard flock(fd, LOCK_EX) == 0 else { throw CocoaError(.fileWriteUnknown) }
        defer { flock(fd, LOCK_UN) }

        // Read through the locked descriptor. O_APPEND sends every write to the end of the file
        // whatever the read offset is, so the check and the append see the same file.
        var existing = Data()
        var chunk = [UInt8](repeating: 0, count: 4096)
        lseek(fd, 0, SEEK_SET)
        while true {
            let n = chunk.withUnsafeMutableBytes { read(fd, $0.baseAddress, $0.count) }
            if n < 0 { throw CocoaError(.fileReadUnknown) }
            if n == 0 { break }
            existing.append(contentsOf: chunk[0..<n])
        }
        let seen = String(decoding: existing, as: UTF8.self)
        if seen.split(separator: "\n").contains(where: { $0 == nonce }) { return false }
        let line = Array((nonce + "\n").utf8)
        let written = line.withUnsafeBytes { write(fd, $0.baseAddress, $0.count) }
        guard written == line.count else { throw CocoaError(.fileWriteUnknown) }
        guard fsync(fd) == 0 else { throw CocoaError(.fileWriteUnknown) }
        return true
    }
}

/// Runs an action only after four checks, in this order: the request has not been used, the
/// user confirmed, the Joltrin gate allows the step, then the action runs. A signed receipt
/// records the result.
///
/// Signing in is not permission. Pair this with the system's authentication (for an App Intent,
/// `authenticationPolicy`) and keep the gate's runbook as the authorization rule.
///
/// Two limits to know. The gate records a step as allowed when it answers, before the action runs,
/// so a failed action still counts as done in the gate's session. And this only guards actions you
/// route through it.
public actor ActionGuard {
    private let gate: Gate
    private let signer: ReceiptSigner
    private let nonces: any NonceStore
    private let issuer: String
    private let now: @Sendable () -> Date

    public init(
        gate: Gate, signer: ReceiptSigner, nonces: any NonceStore, issuer: String,
        now: @escaping @Sendable () -> Date = { Date() }
    ) {
        self.gate = gate
        self.signer = signer
        self.nonces = nonces
        self.issuer = issuer
        self.now = now
    }

    public func perform<T: Sendable>(
        _ request: ActionRequest,
        confirm: @Sendable () async throws -> Bool,
        action: @Sendable () async throws -> T
    ) async throws -> (result: T, receipt: Receipt) {
        guard try await nonces.insert(request.nonce) else {
            throw ActionGuardError.replayed(nonce: request.nonce)
        }
        guard try await confirm() else { throw ActionGuardError.notConfirmed }

        let trace: [String]
        switch try await gate.check(session: request.session, step: request.step) {
        case .blocked(let reason, _, let runFirst, _):
            throw ActionGuardError.blocked(reason: reason, runFirst: runFirst)
        case .allowed(let t):
            trace = t
        }

        do {
            let result = try await action()
            return (result, try receipt(for: request, trace: trace, outcome: "succeeded"))
        } catch {
            let failed = try receipt(for: request, trace: trace, outcome: "failed")
            throw ActionGuardError.executionFailed(message: "\(error)", receipt: failed)
        }
    }

    private func receipt(for request: ActionRequest, trace: [String], outcome: String) throws -> Receipt {
        try signer.sign(
            ReceiptPayload(
                issuer: issuer, action: request.action, session: request.session, step: request.step,
                nonce: request.nonce, decision: "allowed", trace: trace, confirmed: true,
                outcome: outcome, issuedAt: ActionGuard.timestamp(now())))
    }

    static func timestamp(_ date: Date) -> String {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime]
        f.timeZone = TimeZone(identifier: "UTC")
        return f.string(from: date)
    }
}
