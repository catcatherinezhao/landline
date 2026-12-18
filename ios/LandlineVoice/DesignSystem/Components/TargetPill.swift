import SwiftUI

/// The one pill for connection and target: `● Landline inbox ⌄`.
struct TargetPill: View {
    let title: String
    let lamp: LampState
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            // The lamp frame includes its 3 pt ring, so the paddings are 3 pt less than the 14 and 9 of the spec.
            HStack(spacing: 0) {
                Lamp(state: lamp)
                    .accessibilityHidden(true)
                Text(title)
                    .llFont(.pill)
                    .foregroundStyle(LLColor.ink)
                    .lineLimit(1)
                    .padding(.leading, 6)
                Image(systemName: "chevron.down")
                    .font(.system(size: 11, weight: .bold))
                    .foregroundStyle(LLColor.dim)
                    .padding(.leading, 9)
            }
            .padding(.leading, 11)
            .padding(.trailing, 12)
            .frame(height: 38)
            .background(Capsule().fill(LLColor.panel))
            .overlay(Capsule().strokeBorder(LLColor.rule2, lineWidth: 1))
            .frame(minHeight: LLSpace.hitTarget)
            .contentShape(Capsule())
        }
        .buttonStyle(PressScaleStyle())
        .accessibilityLabel("Target, \(title). \(lamp.word).")
    }
}

/// Press feedback for custom buttons: scale 0.95 with `LLMotion.press`.
struct PressScaleStyle: ButtonStyle {
    var scale: CGFloat = 0.96

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(configuration.isPressed ? scale : 1)
            .animation(LLMotion.press, value: configuration.isPressed)
    }
}
