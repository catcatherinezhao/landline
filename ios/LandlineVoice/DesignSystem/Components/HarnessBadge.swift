import SwiftUI

/// The app that hosts a thread: Antigravity, Codex or Claude Code.
struct HarnessBadge: View {
    let label: String

    init(_ label: String) { self.label = label }

    var body: some View {
        Text(label)
            .llFont(.badge)
            .foregroundStyle(LLColor.ink2)
            .lineLimit(1)
            .padding(.vertical, 3)
            .padding(.horizontal, 6)
            .background(RoundedRectangle(cornerRadius: 5, style: .continuous).fill(LLColor.panel2))
            .overlay(RoundedRectangle(cornerRadius: 5, style: .continuous).strokeBorder(LLColor.rule, lineWidth: 1))
            .accessibilityLabel(label)
    }
}
