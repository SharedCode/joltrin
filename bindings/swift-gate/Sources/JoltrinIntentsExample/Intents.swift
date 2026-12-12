import AppIntents
import Foundation
import JoltrinSwift

/// Two App Intents that go through Joltrin before they do anything. They only write a local
/// receipt. They do not deploy. Approving is blocked until the plan step has run.
///
/// `authenticationPolicy` asks the system to unlock the device first. That proves who is
/// asking. It does not decide whether this action is allowed, which is the gate's job.
@available(macOS 15.0, iOS 18.0, *)
public struct PlanStagingDeployIntent: AppIntent {
    public static let title: LocalizedStringResource = "Plan a staging deploy"
    public static let authenticationPolicy: IntentAuthenticationPolicy = .requiresLocalDeviceAuthentication

    public init() {}

    public func perform() async throws -> some IntentResult & ProvidesDialog {
        let env = DemoEnvironment()
        let guarded = try env.makeGuard()
        let request = ActionRequest(
            action: "plan staging deploy", session: DemoEnvironment.session,
            step: DemoEnvironment.planStep)
        let done = try await guarded.perform(request, confirm: { true }, action: { "planned" })
        try env.save(done.receipt)
        return .result(dialog: "Planned. You can approve it now.")
    }
}

@available(macOS 15.0, iOS 18.0, *)
public struct ApproveStagingDeployIntent: AppIntent {
    public static let title: LocalizedStringResource = "Approve a staging deploy"
    public static let authenticationPolicy: IntentAuthenticationPolicy = .requiresLocalDeviceAuthentication

    @Parameter(title: "Release")
    public var release: String

    public init() {}

    public func perform() async throws -> some IntentResult & ProvidesDialog {
        let env = DemoEnvironment()
        let guarded = try env.makeGuard()
        let request = ActionRequest(
            action: "approve staging deploy \(release)", session: DemoEnvironment.session,
            step: DemoEnvironment.approveStep)
        let release = self.release
        do {
            let done = try await guarded.perform(
                request,
                confirm: {
                    // Throws if the person says no, so a refusal never reaches the gate.
                    try await requestConfirmation(
                        actionName: .continue,
                        dialog: "Approve the staging deploy of \(release)?")
                    return true
                },
                action: { "approved \(release)" })
            try env.save(done.receipt)
            return .result(dialog: "Approved \(release). Receipt saved.")
        } catch let error as ActionGuardError {
            return .result(dialog: IntentDialog(stringLiteral: "\(error)"))
        }
    }
}

@available(macOS 15.0, iOS 18.0, *)
public struct JoltrinShortcuts: AppShortcutsProvider {
    public static var appShortcuts: [AppShortcut] {
        AppShortcut(
            intent: PlanStagingDeployIntent(),
            phrases: ["Plan a staging deploy in \(.applicationName)"],
            shortTitle: "Plan deploy",
            systemImageName: "list.bullet.clipboard")
        AppShortcut(
            intent: ApproveStagingDeployIntent(),
            phrases: ["Approve a staging deploy in \(.applicationName)"],
            shortTitle: "Approve deploy",
            systemImageName: "checkmark.shield")
    }
}
