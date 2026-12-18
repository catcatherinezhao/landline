import SwiftUI

/// One choice in a row of list filters. The selected pill has the ink fill.
struct FilterPill: View {
    let title: String
    let selected: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(title)
                .llFont(.chipMeta)
                .foregroundStyle(selected ? LLColor.paper : LLColor.ink2)
                .lineLimit(1)
                .padding(.horizontal, 12)
                .frame(height: 30)
                .background(Capsule().fill(selected ? LLColor.ink : LLColor.panel))
                .overlay(Capsule().strokeBorder(selected ? Color.clear : LLColor.rule2, lineWidth: 1))
                .frame(minHeight: LLSpace.hitTarget)
                .contentShape(Rectangle())
        }
        .buttonStyle(PressScaleStyle())
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}
