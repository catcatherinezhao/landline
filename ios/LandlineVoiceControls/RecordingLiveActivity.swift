import ActivityKit
import AppIntents
import SwiftUI
import WidgetKit

/// The Live Activity of a background recording: Lock Screen banner and Dynamic Island.
struct RecordingLiveActivity: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: RecordingActivityAttributes.self) { context in
            RecordingBanner(state: context.state)
                .activityBackgroundTint(WidgetPalette.adaptivePaper)
                .activitySystemActionForegroundColor(WidgetPalette.adaptiveInk)
                .widgetURL(RecordingActivityAttributes.homeURL)
        } dynamicIsland: { context in
            // The island is always black, so it uses the dark palette.
            let palette = WidgetPalette.dark
            let state = context.state
            return DynamicIsland {
                DynamicIslandExpandedRegion(.leading) {
                    RecordingStatus(state: state, palette: palette)
                        .padding(.leading, 4)
                }
                DynamicIslandExpandedRegion(.trailing) {
                    RecordingClock(state: state)
                        .foregroundStyle(palette.ink)
                        .padding(.trailing, 4)
                }
                DynamicIslandExpandedRegion(.bottom) {
                    VStack(alignment: .leading, spacing: 10) {
                        RecordingPreview(state: state, palette: palette, size: 16)
                        RecordingFooter(state: state, palette: palette)
                    }
                    .padding(.horizontal, 4)
                }
            } compactLeading: {
                Image(systemName: state.symbol)
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(state.tint(palette))
            } compactTrailing: {
                RecordingClock(state: state)
                    .foregroundStyle(palette.ink)
                    .frame(maxWidth: 46)
            } minimal: {
                Image(systemName: "mic.fill")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(palette.amber)
            }
            .widgetURL(RecordingActivityAttributes.homeURL)
            .keylineTint(palette.amber)
        }
    }
}

// MARK: Lock Screen

private struct RecordingBanner: View {
    let state: RecordingActivityAttributes.ContentState
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let palette = WidgetPalette.resolve(scheme)
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                RecordingStatus(state: state, palette: palette)
                Spacer(minLength: 8)
                RecordingClock(state: state)
                    .foregroundStyle(palette.ink)
            }
            RecordingPreview(state: state, palette: palette, size: 17)
            RecordingFooter(state: state, palette: palette)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 14)
    }
}

// MARK: Parts

private struct RecordingStatus: View {
    let state: RecordingActivityAttributes.ContentState
    let palette: WidgetPalette

    var body: some View {
        HStack(spacing: 7) {
            Circle()
                .fill(state.tint(palette))
                .frame(width: 8, height: 8)
            Text(state.label)
                .font(.system(size: 12, weight: .medium, design: .monospaced))
                .textCase(.uppercase)
                .foregroundStyle(palette.dim)
                .lineLimit(1)
        }
        .accessibilityElement(children: .combine)
    }
}

/// Elapsed time. It counts while the capture runs and shows a fixed time after the capture stops.
private struct RecordingClock: View {
    let state: RecordingActivityAttributes.ContentState

    var body: some View {
        Group {
            if let stoppedAt = state.stoppedAt {
                Text(Self.fixed(stoppedAt.timeIntervalSince(state.startedAt)))
            } else {
                Text(state.startedAt, style: .timer)
            }
        }
        .font(.system(size: 15, weight: .medium, design: .monospaced))
        .monospacedDigit()
        .multilineTextAlignment(.trailing)
        .lineLimit(1)
        .frame(maxWidth: 64, alignment: .trailing)
    }

    private static func fixed(_ interval: TimeInterval) -> String {
        let seconds = max(0, Int(interval))
        return String(format: "%d:%02d", seconds / 60, seconds % 60)
    }
}

private struct RecordingPreview: View {
    let state: RecordingActivityAttributes.ContentState
    let palette: WidgetPalette
    let size: CGFloat

    var body: some View {
        Text(state.preview.isEmpty ? state.placeholder : state.preview)
            .font(.system(size: size, design: .serif))
            .foregroundStyle(state.preview.isEmpty ? palette.dim : palette.ink)
            .lineLimit(2)
            .truncationMode(.head)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// The target, and the Cancel and Route buttons while a recording can still be changed.
private struct RecordingFooter: View {
    let state: RecordingActivityAttributes.ContentState
    let palette: WidgetPalette

    var body: some View {
        HStack(spacing: 8) {
            Text(state.targetTitle)
                .font(.system(size: 12, design: .monospaced))
                .foregroundStyle(palette.dim)
                .lineLimit(1)
                .truncationMode(.middle)
            Spacer(minLength: 8)
            if state.phase == .recording {
                Button(intent: CancelRecordingIntent()) {
                    Text("Cancel")
                        .font(.system(size: 15, weight: .medium))
                        .foregroundStyle(palette.ink)
                        .padding(.horizontal, 16)
                        .frame(height: 40)
                        .overlay(Capsule().strokeBorder(palette.dim, lineWidth: 1))
                        .contentShape(Capsule())
                }
                .buttonStyle(.plain)
                Button(intent: RouteRecordingIntent()) {
                    HStack(spacing: 5) {
                        Text("Route")
                        Image(systemName: "arrow.up")
                            .font(.system(size: 13, weight: .bold))
                    }
                    .font(.system(size: 15, weight: .semibold))
                    .foregroundStyle(palette.onAmber)
                    .padding(.horizontal, 18)
                    .frame(height: 40)
                    .background(Capsule().fill(palette.amber))
                    .contentShape(Capsule())
                }
                .buttonStyle(.plain)
            }
        }
        .frame(minHeight: state.phase == .recording ? 40 : 0)
    }
}

// MARK: Phase display

private extension RecordingActivityAttributes.ContentState {
    var isPaused: Bool { phase == .recording && stoppedAt != nil }

    var label: String {
        switch phase {
        case .recording: return isPaused ? "Paused" : "Recording"
        case .routing: return "Routing"
        case .routed: return "Routed"
        case .queued: return "Queued"
        case .failed: return "Not sent"
        }
    }

    var placeholder: String {
        switch phase {
        case .recording: return isPaused ? "No words yet" : "Listening"
        case .routing: return "Sending"
        case .routed: return "Sent"
        case .queued: return "Saved on this iPhone"
        case .failed: return "Not sent"
        }
    }

    var symbol: String {
        switch phase {
        case .recording: return isPaused ? "pause.fill" : "waveform"
        case .routing: return "arrow.up"
        case .routed: return "checkmark"
        case .queued: return "clock"
        case .failed: return "exclamationmark"
        }
    }

    func tint(_ palette: WidgetPalette) -> Color {
        switch phase {
        case .recording: return isPaused ? palette.dim : palette.amber
        case .routing, .queued: return palette.amber
        case .routed: return palette.green
        case .failed: return palette.red
        }
    }
}
