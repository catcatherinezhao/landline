import SwiftUI

/// The amber fill for the mic and Route: 1.5 pt top highlight, 4 pt bottom lip, one drop shadow.
/// Pressed: the lip becomes 2 pt. No gradient and no glow.
struct AmberSurface<S: InsettableShape>: View {
    @Environment(\.colorScheme) private var scheme
    let shape: S
    var pressed = false

    var body: some View {
        shape
            .fill(
                LLColor.amber
                    .shadow(.inner(color: .black.opacity(0.13), radius: 0, x: 0, y: pressed ? -2 : -4))
                    .shadow(.inner(color: .white.opacity(0.34), radius: 0, x: 0, y: 1.5))
            )
            .shadow(color: dropColor, radius: pressed ? 5 : 10, x: 0, y: pressed ? 5 : 10)
    }

    private var dropColor: Color {
        scheme == .dark ? .black.opacity(0.55) : Color(red: 0.59, green: 0.32, blue: 0.06).opacity(0.32)
    }
}
