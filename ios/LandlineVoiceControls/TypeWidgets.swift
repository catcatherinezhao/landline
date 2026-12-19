import SwiftUI
import WidgetKit

/// Home Screen widget: one small paper tile with the keyboard glyph. A tap opens `landline://type`.
struct TypeHomeWidget: Widget {
    static let kind = "landline.type.home"

    var body: some WidgetConfiguration {
        StaticConfiguration(kind: Self.kind, provider: ListenProvider()) { _ in
            TypeHomeView()
        }
        .configurationDisplayName("Type")
        .description("Opens Landline ready to type a prompt.")
        .supportedFamilies([.systemSmall])
    }
}

struct TypeHomeView: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.widgetRenderingMode) private var renderingMode

    var body: some View {
        let palette = WidgetPalette.resolve(scheme)
        VStack(spacing: 10) {
            glyph(palette)
            Text("\(Text("Land").italic())\(Text("line.").foregroundStyle(palette.amberText))")
                .font(.system(size: 17, weight: .semibold, design: .serif))
                .foregroundStyle(palette.ink)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .widgetURL(URL(string: "landline://type"))
        .containerBackground(for: .widget) {
            ZStack {
                palette.paper
                ContainerRelativeShape().strokeBorder(palette.rule, lineWidth: 1)
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Type")
        .accessibilityAddTraits(.isButton)
    }

    @ViewBuilder
    private func glyph(_ palette: WidgetPalette) -> some View {
        if renderingMode == .fullColor {
            Image(systemName: "keyboard")
                .font(.system(size: 26, weight: .semibold))
                .foregroundStyle(palette.onAmber)
                .frame(width: 68, height: 68)
                .background(Circle().fill(palette.amber))
        } else {
            Image(systemName: "keyboard")
                .font(.system(size: 26, weight: .semibold))
                .frame(width: 68, height: 68)
                .overlay(Circle().strokeBorder(lineWidth: 2))
                .widgetAccentable()
        }
    }
}

/// Lock Screen widget: one circular keyboard glyph that opens `landline://type`.
struct TypeAccessoryWidget: Widget {
    static let kind = "landline.type.accessory"

    var body: some WidgetConfiguration {
        StaticConfiguration(kind: Self.kind, provider: ListenProvider()) { _ in
            TypeAccessoryView()
        }
        .configurationDisplayName("Type")
        .description("Opens Landline ready to type a prompt.")
        .supportedFamilies([.accessoryCircular])
    }
}

struct TypeAccessoryView: View {
    var body: some View {
        ZStack {
            AccessoryWidgetBackground()
            Image(systemName: "keyboard")
                .font(.system(size: 20, weight: .semibold))
                .widgetAccentable()
        }
        .widgetURL(URL(string: "landline://type"))
        .containerBackground(for: .widget) { Color.clear }
        .accessibilityLabel("Type")
    }
}
