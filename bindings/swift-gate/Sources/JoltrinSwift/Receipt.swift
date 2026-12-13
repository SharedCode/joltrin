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

    /// Reads the key from `url`, or creates it there with owner-only permissions. A real app should
    /// keep the key in the Keychain. This file form keeps the example small.
    public static func loadOrCreate(at url: URL) throws -> ReceiptSigner {
        if let text = try? String(contentsOf: url, encoding: .utf8),
            let raw = Data(base64Encoded: text.trimmingCharacters(in: .whitespacesAndNewlines)),
            let key = try? Curve25519.Signing.PrivateKey(rawRepresentation: raw)
        {
            return ReceiptSigner(privateKey: key)
        }
        let key = Curve25519.Signing.PrivateKey()
        try FileManager.default.createDirectory(
            at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        try key.rawRepresentation.base64EncodedString().write(to: url, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: url.path)
        return ReceiptSigner(privateKey: key)
    }

    static let encoder: JSONEncoder = {
        let e = JSONEncoder()
        e.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        return e
    }()
}
