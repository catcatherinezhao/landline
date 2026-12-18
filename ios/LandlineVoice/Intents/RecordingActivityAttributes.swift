import ActivityKit
import Foundation

/// The Live Activity of one background recording. Member of the app target and the controls extension:
/// the app starts and updates the activity, and the extension draws it.
struct RecordingActivityAttributes: ActivityAttributes {
    enum Phase: String, Codable, Hashable {
        case recording
        case routing
        case routed
        /// The recording is saved on this device. The app sends it when the server answers.
        case queued
        case failed
    }

    struct ContentState: Codable, Hashable {
        var startedAt: Date
        var phase: Phase
        /// The end of the live transcript, or the reason of a failure.
        var preview: String
        var targetTitle: String
        /// Set when the capture stops (Route, or an interruption such as a call). The timer then shows a fixed time.
        var stoppedAt: Date?
    }

    /// Opens the app without an entry action.
    static let homeURL = URL(string: "landline://home")
}
