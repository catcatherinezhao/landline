import AppIntents

/// Background recording intents. Members of the app target and the controls extension:
/// the control and the Live Activity buttons name these intents, and the system runs them in the app.

/// Starts a recording, or routes the recording that is in progress. It works on a locked iPhone.
///
/// The type exists on iOS 17 so that `LandlineShortcuts` can name it with no availability check:
/// `AppShortcutsBuilder` has no `if #available`, and the build reads the phrases only from the builder.
/// The `AudioRecordingIntent` conformance, which permits background audio, starts with iOS 18.
struct RecordVoiceIntent: AppIntent {
    static let title: LocalizedStringResource = "Quick Record"
    static let description = IntentDescription("Starts or routes a voice prompt to Landline in the background, even when locked.")
    static let openAppWhenRun = false
    static let authenticationPolicy: IntentAuthenticationPolicy = .alwaysAllowed

    @MainActor
    func perform() async throws -> some IntentResult {
        guard #available(iOS 18.0, *) else { throw QuickRecordUnavailable() }
        #if LANDLINE_APP
        try await BackgroundRecorder.shared.toggle()
        #endif
        return .result()
    }
}

@available(iOS 18.0, *)
extension RecordVoiceIntent: AudioRecordingIntent {}

/// iOS 17 cannot start audio from the background.
struct QuickRecordUnavailable: Error, CustomLocalizedStringResourceConvertible {
    var localizedStringResource: LocalizedStringResource {
        "Quick Record needs iOS 18 or later. Say Talk to Landline to open the microphone."
    }
}

/// The Route button of the Live Activity.
@available(iOS 17.0, *)
struct RouteRecordingIntent: LiveActivityIntent {
    static let title: LocalizedStringResource = "Route Recording"
    static let openAppWhenRun = false
    static let authenticationPolicy: IntentAuthenticationPolicy = .alwaysAllowed

    @MainActor
    func perform() async throws -> some IntentResult {
        #if LANDLINE_APP
        await BackgroundRecorder.shared.commitAndRoute()
        #endif
        return .result()
    }
}

/// The Cancel button of the Live Activity.
@available(iOS 17.0, *)
struct CancelRecordingIntent: LiveActivityIntent {
    static let title: LocalizedStringResource = "Cancel Recording"
    static let openAppWhenRun = false
    static let authenticationPolicy: IntentAuthenticationPolicy = .alwaysAllowed

    @MainActor
    func perform() async throws -> some IntentResult {
        #if LANDLINE_APP
        await BackgroundRecorder.shared.cancel()
        #endif
        return .result()
    }
}
