import AppIntents
import SwiftUI
import WidgetKit

/// Control Center, Lock Screen and Action Button control. It records in the background, also on a locked iPhone.
/// The first press starts the recording. The next press routes it.
@available(iOS 18.0, *)
struct BackgroundListenControl: ControlWidget {
    static let kind = "landline.quickrecord"

    var body: some ControlWidgetConfiguration {
        StaticControlConfiguration(kind: Self.kind) {
            ControlWidgetButton(action: RecordVoiceIntent()) {
                Label("Quick Record", systemImage: "waveform.circle.fill")
            }
        }
        .displayName("Quick Record")
    }
}
