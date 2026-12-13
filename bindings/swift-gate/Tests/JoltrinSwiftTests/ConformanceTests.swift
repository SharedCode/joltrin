import CryptoKit
import XCTest

@testable import JoltrinSwift

/// The Go side of this check is bindings/swift-gate/conformance_test.go. Each language verifies the
/// receipt the other one wrote, with the same key seed, so a drift in either shows up as a failure.
final class ConformanceTests: XCTestCase {
    static let seed = Data((1...32).map { UInt8($0) })

    static var payload: ReceiptPayload {
        ReceiptPayload(
            issuer: "conformance", action: "approve staging deploy", session: "demo",
            step: "approve-deploy", nonce: "fixed-nonce", decision: "allowed",
            trace: ["plan-deploy", "approve-deploy"], confirmed: true, outcome: "succeeded",
            issuedAt: "2026-01-01T00:00:00Z")
    }

    func fixture(_ name: String) throws -> Data {
        let url = try XCTUnwrap(Bundle.module.url(forResource: name, withExtension: "json", subdirectory: "Fixtures"))
        return try Data(contentsOf: url)
    }

    func testSwiftVerifiesTheReceiptGoWrote() throws {
        let receipt = try JSONDecoder().decode(Receipt.self, from: fixture("go-receipt"))
        let key = try Curve25519.Signing.PrivateKey(rawRepresentation: Self.seed)
        let payload = try ReceiptSigner.verify(receipt, expectedPublicKey: key.publicKey.rawRepresentation)
        XCTAssertEqual(payload, Self.payload)
    }

    func testSwiftReceiptFixtureIsValidAndIsWhatGoChecks() throws {
        let signer = ReceiptSigner(privateKey: try Curve25519.Signing.PrivateKey(rawRepresentation: Self.seed))
        if ProcessInfo.processInfo.environment["JOLTRIN_WRITE_FIXTURES"] == "1" {
            // CryptoKit signatures are randomized, so the file changes on every refresh.
            let enc = JSONEncoder()
            enc.outputFormatting = [.sortedKeys, .prettyPrinted, .withoutEscapingSlashes]
            let json = try enc.encode(try signer.sign(Self.payload)) + Data("\n".utf8)
            let dir = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Fixtures")
            try json.write(to: dir.appendingPathComponent("swift-receipt.json"))
        }
        let committed = try JSONDecoder().decode(Receipt.self, from: fixture("swift-receipt"))
        let payload = try ReceiptSigner.verify(committed, expectedPublicKey: signer.publicKey)
        XCTAssertEqual(payload, Self.payload, "refresh with JOLTRIN_WRITE_FIXTURES=1 (twice), then run the Go test")
    }
}
