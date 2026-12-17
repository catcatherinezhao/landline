import AppIntents

/// Opens the app with a hot mic. Member of the app target and the controls extension:
/// the control and the Action Button run this intent, and the system then runs it in the app.
struct ListenIntent: AppIntent {
    static let title: LocalizedStringResource = "Listen"
    static let description = IntentDescription("Opens Landline with the microphone on.")
    static let openAppWhenRun = true

    @MainActor
    func perform() async throws -> some IntentResult {
        #if LANDLINE_APP
        AppRouter.shared.handle(.listen)
        #endif
        return .result()
    }
}
