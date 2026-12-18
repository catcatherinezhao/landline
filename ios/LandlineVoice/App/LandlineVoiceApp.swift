import SwiftUI

@main
struct LandlineVoiceApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @State private var appState: AppState

    init() {
        let state = AppState()
        _appState = State(initialValue: state)
        AppRouter.shared.attach(state)
        LandlineShortcuts.updateAppShortcutParameters()
        Task { await BackgroundRecorder.shared.endOrphans() }
        #if DEBUG
        DebugLaunch.apply(to: state)
        #endif
    }

    var body: some Scene {
        WindowGroup {
            RootView()
                .environment(appState)
                .onOpenURL { AppRouter.shared.handle(url: $0) }
        }
    }
}
