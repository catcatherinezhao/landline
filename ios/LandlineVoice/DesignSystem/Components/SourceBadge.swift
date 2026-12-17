import SwiftUI

/// Where a vocabulary entry came from: Learned, Agent or Manual.
struct SourceBadge: View {
    let source: VocabSource

    init(_ source: VocabSource) { self.source = source }

    var body: some View {
        Text(source.label)
            .llFont(.badge)
            .foregroundStyle(foreground)
            .padding(.vertical, 3)
            .padding(.horizontal, 6)
            .frame(minWidth: 58)
            .background(RoundedRectangle(cornerRadius: 5, style: .continuous).fill(fill))
            .overlay(RoundedRectangle(cornerRadius: 5, style: .continuous).strokeBorder(source == .manual ? LLColor.rule2 : .clear, lineWidth: 1))
            .accessibilityLabel(source.label)
    }

    private var foreground: Color {
        switch source {
        case .learned: return LLColor.greenText
        case .agent: return LLColor.amberText
        case .manual: return LLColor.dim
        }
    }

    private var fill: Color {
        switch source {
        case .learned: return LLColor.greenSoft
        case .agent: return LLColor.amberSoft
        case .manual: return .clear
        }
    }
}
