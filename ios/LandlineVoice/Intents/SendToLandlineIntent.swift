import AppIntents

/// Sends a spoken message as text to the Landline inbox without opening the app.
/// Siri asks for the message as a second turn.
struct SendToLandlineIntent: AppIntent {
    static let title: LocalizedStringResource = "Send to Landline"
    static let description = IntentDescription("Sends a message to Landline on your Mac.")
    static let openAppWhenRun = false

    @Parameter(title: "Message", requestValueDialog: "What do you want to send?")
    var message: String

    func perform() async throws -> some IntentResult & ProvidesDialog {
        let text = message.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else {
            throw $message.needsValueError("What do you want to send?")
        }
        do {
            let sent = try await LandlineClient.fromKeychain().dispatch(text: text, target: .inbox)
            if sent.status == .routed || sent.status == .transcribed {
                return .result(dialog: "Sent to \(sent.target.displayTitle).")
            }
            return .result(dialog: "Queued.")
        } catch let error as LandlineError {
            return .result(dialog: IntentDialog(stringLiteral: error.spoken))
        } catch {
            return .result(dialog: IntentDialog(stringLiteral: LandlineError.offline.spoken))
        }
    }
}
