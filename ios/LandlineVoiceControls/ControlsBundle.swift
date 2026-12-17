import SwiftUI
import WidgetKit

@main
struct ControlsBundle: WidgetBundle {
    var body: some Widget {
        ListenAccessoryWidget()
        if #available(iOS 18.0, *) {
            ListenControl()
        }
    }
}
