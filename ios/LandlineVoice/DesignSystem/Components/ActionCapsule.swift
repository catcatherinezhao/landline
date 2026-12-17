import SwiftUI

/// Capsule button for Pair, Route, Cancel and Save.
struct ActionCapsule: View {
    enum Style { case amber, outline, ink }

    let title: String
    var systemImage: String? = nil
    let style: Style
    var height: CGFloat = 56
    var isLoading = false
    var namespace: Namespace.ID? = nil
    let action: () -> Void

    @Environment(\.isEnabled) private var isEnabled

    init(_ title: String, systemImage: String? = nil, style: Style, height: CGFloat = 56, isLoading: Bool = false,
         namespace: Namespace.ID? = nil, action: @escaping () -> Void) {
        self.title = title
        self.systemImage = systemImage
        self.style = style
        self.height = height
        self.isLoading = isLoading
        self.namespace = namespace
        self.action = action
    }

    var body: some View {
        Button(action: action) {
            HStack(spacing: 8) {
                if isLoading {
                    ProgressView().tint(foreground)
                } else {
                    Text(title).llFont(.button)
                    if let systemImage {
                        Image(systemName: systemImage).font(.system(size: 17, weight: .bold))
                    }
                }
            }
            .foregroundStyle(foreground)
            .frame(maxWidth: .infinity)
            .frame(height: height)
            .background { background }
            .contentShape(Capsule())
        }
        .buttonStyle(PressScaleStyle(scale: 0.97))
        .opacity(isEnabled ? 1 : 0.4)
        .accessibilityLabel(title)
    }

    private var foreground: Color {
        switch style {
        case .amber: return LLColor.onAmber
        case .outline: return LLColor.ink
        case .ink: return LLColor.paper
        }
    }

    @ViewBuilder private var background: some View {
        switch style {
        case .amber:
            if let namespace {
                AmberSurface(shape: Capsule()).matchedGeometryEffect(id: "amber", in: namespace)
            } else {
                AmberSurface(shape: Capsule())
            }
        case .outline:
            Capsule().fill(LLColor.panel).overlay(Capsule().strokeBorder(LLColor.rule2, lineWidth: 1))
        case .ink:
            Capsule()
                .fill(LLColor.ink.shadow(.inner(color: .white.opacity(0.14), radius: 0, x: 0, y: 1)))
                .shadow(color: .black.opacity(0.22), radius: 7, y: 6)
        }
    }
}
