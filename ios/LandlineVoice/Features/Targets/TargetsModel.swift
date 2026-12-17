import SwiftUI
import Observation

/// Threads and agents for the target picker. Loaded when the sheet opens and cached for 60 s.
@MainActor
@Observable
final class TargetsModel {
    private(set) var targets = VoiceTargets()
    private(set) var isLoading = false
    @ObservationIgnored private var loadedAt: Date?

    func load(session: PairedSession) async {
        if let loadedAt, Date().timeIntervalSince(loadedAt) < 60 { return }
        isLoading = true
        defer { isLoading = false }
        do {
            targets = try await session.client.targets()
            loadedAt = Date()
            session.lamp = .connected
        } catch {
            session.handle(error)
        }
    }
}
