import SwiftUI

/// Status glyph in an 18 pt disc. Each status also has a word, so color is not the only signal.
struct StatusDisc: View {
    let status: DispatchStatus

    var body: some View {
        Image(systemName: symbol)
            .font(.system(size: 9, weight: .heavy))
            .foregroundStyle(foreground)
            .frame(width: 18, height: 18)
            .background(Circle().fill(fill))
            .accessibilityLabel(status.word)
    }

    private var symbol: String {
        switch status {
        case .routed, .transcribed: return "checkmark"
        case .queued: return "clock"
        case .failed: return "xmark"
        }
    }

    private var foreground: Color {
        switch status {
        case .routed, .transcribed: return LLColor.greenText
        case .queued: return LLColor.amberText
        case .failed: return LLColor.red
        }
    }

    private var fill: Color {
        switch status {
        case .routed, .transcribed: return LLColor.greenSoft
        case .queued: return LLColor.amberSoft
        case .failed: return LLColor.redSoft
        }
    }
}

extension DispatchStatus {
    var wordColor: Color {
        switch self {
        case .routed, .transcribed: return LLColor.greenText
        case .queued: return LLColor.amberText
        case .failed: return LLColor.red
        }
    }
}
