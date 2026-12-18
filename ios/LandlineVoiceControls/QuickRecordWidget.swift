import AppIntents
import SwiftUI
import WidgetKit

/// Interactive Lock Screen and Home Screen widget for background recording.
/// Tap once to start recording without unlocking or leaving the screen; tap again (or tap Route on the Live Activity) to send.
@available(iOS 18.0, *)
struct QuickRecordWidget: Widget {
    static let kind = "landline.quickrecord.widget"

    var body: some WidgetConfiguration {
        StaticConfiguration(kind: Self.kind, provider: ListenProvider()) { _ in
            QuickRecordWidgetView()
        }
        .configurationDisplayName("Quick Record")
        .description("Record in the background without unlocking. Tap again to send.")
        .supportedFamilies([.accessoryCircular, .systemSmall])
    }
}

@available(iOS 18.0, *)
private struct QuickRecordWidgetView: View {
    @Environment(\.widgetFamily) private var family
    @Environment(\.colorScheme) private var scheme
    @Environment(\.widgetRenderingMode) private var renderingMode

    var body: some View {
        switch family {
        case .accessoryCircular:
            Button(intent: RecordVoiceIntent()) {
                ZStack {
                    AccessoryWidgetBackground()
                    Image(systemName: "waveform")
                        .font(.system(size: 21, weight: .semibold))
                        .widgetAccentable()
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
            .buttonStyle(.plain)
            .containerBackground(for: .widget) { Color.clear }
            .accessibilityLabel("Quick Record")
        default:
            let palette = WidgetPalette.resolve(scheme)
            Button(intent: RecordVoiceIntent()) {
                VStack(spacing: 10) {
                    badge(palette)
                    Text("Quick Record")
                        .font(.system(size: 16, weight: .semibold, design: .serif))
                        .foregroundStyle(palette.ink)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .containerBackground(for: .widget) {
                ZStack {
                    palette.paper
                    ContainerRelativeShape().strokeBorder(palette.rule, lineWidth: 1)
                }
            }
            .accessibilityLabel("Quick Record")
        }
    }

    @ViewBuilder
    private func badge(_ palette: WidgetPalette) -> some View {
        if renderingMode == .fullColor {
            Image(systemName: "waveform")
                .font(.system(size: 27, weight: .semibold))
                .foregroundStyle(palette.onAmber)
                .frame(width: 68, height: 68)
                .background(Circle().fill(palette.amber))
        } else {
            Image(systemName: "waveform")
                .font(.system(size: 27, weight: .semibold))
                .frame(width: 68, height: 68)
                .overlay(Circle().strokeBorder(lineWidth: 2))
                .widgetAccentable()
        }
    }
}
