import SwiftUI
import WidgetKit

@main
struct ControlsBundle: WidgetBundle {
    var body: some Widget {
        ListenAccessoryWidget()
        ListenHomeWidget()
        TypeAccessoryWidget()
        TypeHomeWidget()
        RecordingLiveActivity()
        if #available(iOS 18.0, *) {
            QuickRecordWidget()
            ListenControl()
            TypeControl()
            BackgroundListenControl()
        }
    }
}
