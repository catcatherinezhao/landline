import AppIntents

/// Opens the app directly in the focused typing composer with no microphone capture.
/// Member of both the app target and the controls extension.
struct TypeIntent: AppIntent {
    static let title: LocalizedStringResource = "Type"
    static let description = IntentDescription("Opens Landline ready to type a prompt.")
    static let openAppWhenRun = true

    @MainActor
    func perform() async throws -> some IntentResult {
        #if LANDLINE_APP
        AppRouter.shared.handle(.type)
        #endif
        return .result()
    }
}
