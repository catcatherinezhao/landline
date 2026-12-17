import SwiftUI

/// A row with a trailing `Delete` action. A short swipe shows the button; a full swipe deletes.
/// A leading-to-trailing swipe does nothing.
struct SwipeRow<Content: View>: View {
    let onDelete: () -> Void
    var onTap: (() -> Void)? = nil
    @ViewBuilder let content: () -> Content

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var offset: CGFloat = 0
    @State private var open = false
    @State private var width: CGFloat = 0
    @State private var horizontal: Bool? = nil

    private let actionWidth: CGFloat = 84

    var body: some View {
        ZStack(alignment: .trailing) {
            if offset < 0 {
                Button(action: delete) {
                    Text("Delete")
                        .font(.system(size: 15, weight: .semibold))
                        .foregroundStyle(.white)
                        .frame(width: max(actionWidth, -offset))
                        .frame(maxHeight: .infinity)
                        .background(LLColor.red)
                }
                .buttonStyle(.plain)
                .accessibilityHidden(true)
            }
            content()
                .frame(maxWidth: .infinity)
                .background(LLColor.panel)
                .offset(x: offset)
                .onTapGesture {
                    if open { settle(false) } else { onTap?() }
                }
        }
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .clipped()
        .simultaneousGesture(
            DragGesture(minimumDistance: 14)
                .onChanged { value in
                    if horizontal == nil {
                        horizontal = abs(value.translation.width) > abs(value.translation.height) * 1.4
                    }
                    guard horizontal == true else { return }
                    let base: CGFloat = open ? -actionWidth : 0
                    offset = min(0, base + value.translation.width)
                }
                .onEnded { _ in
                    defer { horizontal = nil }
                    guard horizontal == true else { return }
                    if width > 0, -offset > width * 0.6 {
                        delete()
                    } else {
                        settle(-offset > actionWidth / 2)
                    }
                }
        )
        .accessibilityAction(named: "Delete", delete)
    }

    private func settle(_ show: Bool) {
        withAnimation(LLMotion.resolve(LLMotion.dock, reduceMotion: reduceMotion)) {
            open = show
            offset = show ? -actionWidth : 0
        }
    }

    private func delete() {
        Haptics.shared.destructive()
        withAnimation(LLMotion.fade) {
            offset = 0
            open = false
        }
        onDelete()
    }
}
