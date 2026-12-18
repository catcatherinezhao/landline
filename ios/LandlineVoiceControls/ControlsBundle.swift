import SwiftUI
import WidgetKit

@main
struct ControlsBundle: WidgetBundle {
    var body: some Widget {
        ListenAccessoryWidget()
        ListenHomeWidget()
        RecordingLiveActivity()
        if #available(iOS 18.0, *) {
            QuickRecordWidget()
            ListenControl()
            BackgroundListenControl()
        }
    }
}
