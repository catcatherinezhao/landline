import AppIntents
import SwiftUI
import WidgetKit

/// Control Center, Lock Screen and Action Button control. It opens the app with a hot mic.
@available(iOS 18.0, *)
struct ListenControl: ControlWidget {
    static let kind = "landline.listen"

    var body: some ControlWidgetConfiguration {
        StaticControlConfiguration(kind: Self.kind) {
            ControlWidgetButton(action: ListenIntent()) {
                Label("Listen", systemImage: "mic.fill")
            }
        }
        .displayName("Listen")
    }
}
