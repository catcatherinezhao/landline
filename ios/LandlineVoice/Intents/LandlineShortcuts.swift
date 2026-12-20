import AppIntents

/// App Shortcuts need no setup. Each phrase contains the app name.
struct LandlineShortcuts: AppShortcutsProvider {
    static var appShortcuts: [AppShortcut] {
        AppShortcut(intent: ListenIntent(),
                    phrases: ["Talk to \(.applicationName)", "Open \(.applicationName) mic"],
                    shortTitle: "Listen",
                    systemImageName: "mic.fill")
        AppShortcut(intent: TypeIntent(),
                    phrases: ["Type to \(.applicationName)", "Write to \(.applicationName)"],
                    shortTitle: "Type",
                    systemImageName: "keyboard")
        AppShortcut(intent: SendToLandlineIntent(),
                    phrases: ["Tell \(.applicationName)", "Send to \(.applicationName)"],
                    shortTitle: "Send",
                    systemImageName: "arrow.up.circle.fill")
        AppShortcut(intent: RecordVoiceIntent(),
                    phrases: ["Quick record in \(.applicationName)"],
                    shortTitle: "Quick Record",
                    systemImageName: "waveform.circle.fill")
    }

    /// The spoken phrases, shown in the Siri guide.
    static let phrases = ["Talk to Landline", "Type to Landline", "Tell Landline", "Send to Landline", "Quick record in Landline"]
}
