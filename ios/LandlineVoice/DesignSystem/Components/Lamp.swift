import SwiftUI

enum LampState: Equatable {
    case connected, connecting, offline

    var color: Color {
        switch self {
        case .connected: return LLColor.green
        case .connecting: return LLColor.amber
        case .offline: return LLColor.red
        }
    }

    var word: String {
        switch self {
        case .connected: return "Connected"
        case .connecting: return "Connecting"
        case .offline: return "Offline"
        }
    }
}

/// Connection lamp: 9 pt dot with a 3 pt ring at 22% of its color.
struct Lamp: View {
    let state: LampState

    var body: some View {
        Circle()
            .fill(state.color)
            .frame(width: 9, height: 9)
            .background(Circle().fill(state.color.opacity(0.22)).frame(width: 15, height: 15))
            .frame(width: 15, height: 15)
            .llPulse(active: state == .connecting, low: 0.4, period: 1.0)
            .accessibilityElement()
            .accessibilityLabel("Connection")
            .accessibilityValue(state.word)
    }
}
