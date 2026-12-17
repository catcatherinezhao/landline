import SwiftUI

/// The mic. Touch down starts capture, so this is a drag gesture and not a `Button`.
struct MicButton: View {
    enum Phase: Equatable { case idle, pressed, holding, busy }

    let phase: Phase
    var namespace: Namespace.ID? = nil
    let onDown: () -> Void
    let onUp: (CGSize) -> Void
    let onDrag: (CGSize) -> Void

    @Environment(\.llMetrics) private var metrics
    @Environment(\.colorScheme) private var scheme
    @State private var fingerDown = false

    private var pressed: Bool { fingerDown || phase == .pressed || phase == .holding }

    var body: some View {
        ZStack {
            Circle()
                .fill(LLColor.panel.shadow(.inner(color: .black.opacity(scheme == .dark ? 0.5 : 0.10), radius: 3, x: 0, y: 2)))
                .overlay(Circle().strokeBorder(LLColor.rule2, lineWidth: 1))
                .frame(width: metrics.micBezel, height: metrics.micBezel)
            disc
                .frame(width: metrics.micDisc, height: metrics.micDisc)
                .overlay { glyph }
                .scaleEffect(pressed ? 0.95 : 1)
                .animation(LLMotion.press, value: pressed)
        }
        .contentShape(Circle())
        .gesture(
            DragGesture(minimumDistance: 0, coordinateSpace: .local)
                .onChanged { value in
                    guard phase != .busy else { return }
                    if !fingerDown {
                        fingerDown = true
                        onDown()
                    }
                    onDrag(value.translation)
                }
                .onEnded { value in
                    guard fingerDown else { return }
                    fingerDown = false
                    onUp(value.translation)
                }
        )
        .accessibilityElement()
        .accessibilityLabel("Talk")
        .accessibilityHint("Double tap to start. Double tap and hold to send on release.")
        .accessibilityAddTraits(.isButton)
        .accessibilityAction {
            guard phase == .idle else { return }
            onDown()
            onUp(.zero)
        }
    }

    @ViewBuilder private var disc: some View {
        if let namespace {
            AmberSurface(shape: Circle(), pressed: pressed)
                .matchedGeometryEffect(id: "amber", in: namespace)
        } else {
            AmberSurface(shape: Circle(), pressed: pressed)
        }
    }

    @ViewBuilder private var glyph: some View {
        if phase == .busy {
            ProgressView()
                .tint(LLColor.onAmber)
                .controlSize(.large)
        } else {
            Image(systemName: phase == .holding ? "arrow.up" : "mic.fill")
                .font(.system(size: metrics.micGlyph, weight: phase == .holding ? .semibold : .regular))
                .foregroundStyle(LLColor.onAmber)
                .contentTransition(.symbolEffect(.replace))
        }
    }
}
