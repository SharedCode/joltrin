import CryptoKit
import Foundation

/// What the app recorded about one action. The app is the issuer. A receipt shows the app
/// decided and signed this. It does not show the outside system did what it was asked, and
/// it is not signed or endorsed by Apple or any platform service.
public struct ReceiptPayload: Codable, Equatable, Sendable {
    public var version: Int
    public var issuer: String
    public var action: String
    public var session: String
    public var step: String
    public var nonce: String
    public var decision: String
    public var trace: [String]
    public var confirmed: Bool
    public var outcome: String
    public var issuedAt: String

    public init(
        version: Int = 1, issuer: String, action: String, session: String, step: String,
        nonce: String, decision: String, trace: [String], confirmed: Bool, outcome: String,
        issuedAt: String
    ) {
        self.version = version
        self.issuer = issuer
        self.action = action
        self.session = session
        self.step = step
        self.nonce = nonce
        self.decision = decision
        self.trace = trace
        self.confirmed = confirmed
        self.outcome = outcome
        self.issuedAt = issuedAt
    }
}

/// A signed payload. `payload` is the exact bytes that were signed (base64), so any language
/// can check the Ed25519 signature without agreeing on a JSON layout. All fields are base64.
public struct Receipt: Codable, Equatable, Sendable {
    public var payload: String
    public var signature: String
    public var publicKey: String
}

public enum ReceiptError: Error, Equatable {
    case badEncoding
    case wrongKey
    case badSignature
    /// The file at this path is there, but it does not hold a key.
    case badKeyFile(String)
}

extension ReceiptError: LocalizedError {
    public var errorDescription: String? {
        switch self {
        case .badEncoding: return "The receipt is not in the expected format."
        case .wrongKey: return "The receipt was signed with another key."
        case .badSignature: return "The receipt was changed after it was signed."
        case .badKeyFile(let path):
            return "\(path) does not hold a receipt key. Restore it from a backup. "
                + "Or move it away to start with a new key, which will not match older receipts."
        }
    }
}

public struct ReceiptSigner: Sendable {
    private let key: Curve25519.Signing.PrivateKey

    public init(privateKey: Curve25519.Signing.PrivateKey = .init()) {
        self.key = privateKey
    }

    public var publicKey: Data { key.publicKey.rawRepresentation }

    public func sign(_ payload: ReceiptPayload) throws -> Receipt {
        let bytes = try ReceiptSigner.encoder.encode(payload)
        let signature = try key.signature(for: bytes)
        return Receipt(
            payload: bytes.base64EncodedString(),
            signature: signature.base64EncodedString(),
            publicKey: key.publicKey.rawRepresentation.base64EncodedString())
    }

    /// Checks the signature and returns the payload. Pass the public key you trust. Without
    /// `expectedPublicKey` this only shows the receipt was not altered after signing, not who signed it.
    public static func verify(_ receipt: Receipt, expectedPublicKey: Data? = nil) throws -> ReceiptPayload {
        guard let bytes = Data(base64Encoded: receipt.payload),
            let signature = Data(base64Encoded: receipt.signature),
            let keyData = Data(base64Encoded: receipt.publicKey),
            let publicKey = try? Curve25519.Signing.PublicKey(rawRepresentation: keyData)
        else { throw ReceiptError.badEncoding }
        if let expected = expectedPublicKey, expected != keyData { throw ReceiptError.wrongKey }
        guard publicKey.isValidSignature(signature, for: bytes) else { throw ReceiptError.badSignature }
        guard let payload = try? JSONDecoder().decode(ReceiptPayload.self, from: bytes) else {
            throw ReceiptError.badEncoding
        }
        return payload
    }

    /// Reads the key from `url`, or creates it there with owner-only permissions if there is no file yet.
    /// A file that is there but cannot be read, or does not hold a key, is an error and is left alone: a
    /// new key would not match the receipts signed so far. A real app should keep the key in the
    /// Keychain. This file form keeps the example small.
    public static func loadOrCreate(at url: URL) throws -> ReceiptSigner {
        do {
            return try load(from: url)
        } catch CocoaError.fileReadNoSuchFile {
            return try create(at: url)
        }
    }

    private static func load(from url: URL) throws -> ReceiptSigner {
        let text = String(decoding: try Data(contentsOf: url), as: UTF8.self)
        guard let raw = Data(base64Encoded: text.trimmingCharacters(in: .whitespacesAndNewlines)),
            let key = try? Curve25519.Signing.PrivateKey(rawRepresentation: raw)
        else { throw ReceiptError.badKeyFile(url.path) }
        return ReceiptSigner(privateKey: key)
    }

    private static func create(at url: URL) throws -> ReceiptSigner {
        let key = Curve25519.Signing.PrivateKey()
        let directory = url.deletingLastPathComponent()
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)

        // The key goes to a file that only the owner can open from the start, and gets its real name when
        // it is complete. The rename fails if another caller was first. Then their key is the one to use.
        let draft = directory.appendingPathComponent(".receipt-key-\(UUID().uuidString)")
        defer { unlink(draft.path) }
        try writeOwnerOnly(Data(key.rawRepresentation.base64EncodedString().utf8), to: draft)
        guard renamex_np(draft.path, url.path, UInt32(RENAME_EXCL)) == 0 else {
            let renameError = errno
            if renameError == EEXIST { return try load(from: url) }
            throw posixError(renameError)
        }
        return ReceiptSigner(privateKey: key)
    }

    /// Writes a new file that only the owner can open.
    private static func writeOwnerOnly(_ data: Data, to url: URL) throws {
        let descriptor = open(url.path, O_WRONLY | O_CREAT | O_EXCL, 0o600)
        guard descriptor >= 0 else { throw posixError(errno) }
        defer { close(descriptor) }
        let written = data.withUnsafeBytes { write(descriptor, $0.baseAddress, $0.count) }
        let writeError = errno
        guard written >= 0 else { throw posixError(writeError) }
        guard written == data.count else { throw POSIXError(.ENOSPC) }
        guard fsync(descriptor) == 0 else { throw posixError(errno) }
    }

    private static func posixError(_ code: Int32) -> POSIXError {
        POSIXError(POSIXErrorCode(rawValue: code) ?? .EIO)
    }

    static let encoder: JSONEncoder = {
        let e = JSONEncoder()
        e.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        return e
    }()
}
