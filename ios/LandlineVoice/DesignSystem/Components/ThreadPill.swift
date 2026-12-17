import SwiftUI

/// The target of a receipt: thread glyph plus title.
struct ThreadPill: View {
    let title: String

    var body: some View {
        HStack(spacing: 6) {
            Image(systemName: "bubble.left")
                .font(.system(size: 11, weight: .medium))
                .foregroundStyle(LLColor.dim)
            Text(title)
                .llFont(.chipMeta)
                .foregroundStyle(LLColor.ink)
                .lineLimit(1)
                .truncationMode(.middle)
        }
        .padding(.leading, 8)
        .padding(.trailing, 10)
        .frame(height: 26)
        .background(Capsule().fill(LLColor.panel2))
        .overlay(Capsule().strokeBorder(LLColor.rule, lineWidth: 1))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Sent to \(title)")
    }
}
