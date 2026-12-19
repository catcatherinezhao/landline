import AppIntents
import SwiftUI
import WidgetKit

/// Control Center, Lock Screen, and Action Button control that opens the focused typing composer.
@available(iOS 18.0, *)
struct TypeControl: ControlWidget {
    static let kind = "landline.type"

    var body: some ControlWidgetConfiguration {
        StaticControlConfiguration(kind: Self.kind) {
            ControlWidgetButton(action: TypeIntent()) {
                Label("Type", systemImage: "keyboard")
            }
        }
        .displayName("Type")
    }
}
