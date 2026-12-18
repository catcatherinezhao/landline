import AppIntents
import os

/// Background recording intents. Members of the app target and the controls extension:
/// the controls, widgets and Live Activity buttons name these intents, and `LiveActivityIntent`
/// guarantees the system runs them in the main app process with permission to start a Live Activity.

/// Starts a recording, or routes the recording that is in progress. Works on a locked iPhone with no unlock.
///
/// Conforms to `LiveActivityIntent` (iOS 17+, main-app execution + background `Activity.request`)
/// and `AudioRecordingIntent` (iOS 18+, background microphone capture with system recording indicator).
@available(iOS 17.0, *)
struct RecordVoiceIntent: LiveActivityIntent {
    static let title: LocalizedStringResource = "Quick Record"
    static let description = IntentDescription("Starts or routes a voice prompt to Landline in the background, even when locked.")
    static let openAppWhenRun = false
    static let authenticationPolicy: IntentAuthenticationPolicy = .alwaysAllowed

    private static let log = Logger(subsystem: "app.landline.voice", category: "quickrecord")

    @MainActor
    func perform() async throws -> some IntentResult {
        guard #available(iOS 18.0, *) else { throw QuickRecordUnavailable() }
        #if LANDLINE_APP
        Self.log.notice("RecordVoiceIntent.perform entered in main app")
        let outcome = await BackgroundRecorder.shared.toggle()
        Self.log.notice("RecordVoiceIntent.perform outcome=\(String(describing: outcome), privacy: .public)")
        if outcome == .openForeground {
            if #available(iOS 18.2, *) {
                return .result(opensIntent: ListenIntent())
            }
            throw BackgroundRecorder.StartError.liveActivitiesOff
        }
        #else
        Self.log.error("RecordVoiceIntent.perform unexpectedly ran outside main app target")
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
