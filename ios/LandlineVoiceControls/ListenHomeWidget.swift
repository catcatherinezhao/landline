import SwiftUI
import WidgetKit

/// Home Screen widget: one small paper tile with the amber mic. A tap opens `landline://listen`.
struct ListenHomeWidget: Widget {
    static let kind = "landline.listen.home"

    var body: some WidgetConfiguration {
        StaticConfiguration(kind: Self.kind, provider: ListenProvider()) { _ in
            ListenHomeView()
        }
        .configurationDisplayName("Listen")
        .description("Opens Landline with the microphone on.")
        .supportedFamilies([.systemSmall])
    }
}

struct ListenHomeView: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.widgetRenderingMode) private var renderingMode

    var body: some View {
        let palette = WidgetPalette.resolve(scheme)
        VStack(spacing: 10) {
            mic(palette)
            Text("\(Text("Land").italic())\(Text("line.").foregroundStyle(palette.amberText))")
                .font(.system(size: 17, weight: .semibold, design: .serif))
                .foregroundStyle(palette.ink)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .widgetURL(URL(string: "landline://listen"))
        .containerBackground(for: .widget) {
            ZStack {
                palette.paper
                ContainerRelativeShape().strokeBorder(palette.rule, lineWidth: 1)
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Listen")
        .accessibilityAddTraits(.isButton)
    }

    /// Full color: dark glyph on the amber disc. Tinted and clear modes: glyph in a ring, because one tint fills both.
    @ViewBuilder
    private func mic(_ palette: WidgetPalette) -> some View {
        if renderingMode == .fullColor {
            Image(systemName: "mic.fill")
                .font(.system(size: 28, weight: .semibold))
                .foregroundStyle(palette.onAmber)
                .frame(width: 68, height: 68)
                .background(Circle().fill(palette.amber))
        } else {
            Image(systemName: "mic.fill")
                .font(.system(size: 28, weight: .semibold))
                .frame(width: 68, height: 68)
                .overlay(Circle().strokeBorder(lineWidth: 2))
                .widgetAccentable()
        }
    }
}
