import SwiftUI

/// The only confirmation of a correction: `✓ Learned heard → intended`.
struct LearnedChip: View {
    let heard: String
    let intended: String

    var body: some View {
        HStack(spacing: 6) {
            Image(systemName: "checkmark")
                .font(.system(size: 10, weight: .heavy))
            Text("Learned")
            Text(heard).foregroundStyle(LLColor.dim)
            Text("→").foregroundStyle(LLColor.brass)
            Text(intended)
        }
        .llFont(.chip)
        .foregroundStyle(LLColor.greenText)
        .lineLimit(1)
        .padding(.leading, 9)
        .padding(.trailing, 11)
        .frame(height: 28)
        .background(Capsule().fill(LLColor.greenSoft))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Learned \(intended)")
    }
}

/// `+N` after the two visible chips.
struct MoreChip: View {
    let count: Int

    var body: some View {
        Text("+\(count)")
            .llFont(.chip)
            .foregroundStyle(LLColor.greenText)
            .padding(.horizontal, 9)
            .frame(height: 28)
            .background(Capsule().fill(LLColor.greenSoft))
            .accessibilityLabel("\(count) more learned")
    }
}
