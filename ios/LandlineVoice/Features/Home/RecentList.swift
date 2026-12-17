import SwiftUI

/// `Recent` with the `All` link and at most three rows. Hidden when there are no dispatches.
struct RecentList: View {
    let dispatches: [Dispatch]
    let limit: Int
    let onAll: () -> Void
    let onOpen: (Dispatch) -> Void

    @Environment(\.llMetrics) private var metrics

    var body: some View {
        if !dispatches.isEmpty {
            TimelineView(.periodic(from: .now, by: 30)) { timeline in
                VStack(spacing: 0) {
                    HStack {
                        SectionLabel("Recent")
                        Spacer()
                        ChevronLink(title: "All", action: onAll)
                    }
                    .frame(height: 36)
                    ForEach(dispatches.prefix(limit)) { dispatch in
                        DashedDivider(color: LLColor.rule2)
                        Button {
                            onOpen(dispatch)
                        } label: {
                            DispatchRow(dispatch: dispatch, now: timeline.date)
                        }
                        .buttonStyle(RowPressStyle())
                    }
                }
                .padding(.horizontal, metrics.screenMargin)
            }
        }
    }
}

/// Status disc, transcript, then target title and relative time.
struct DispatchRow: View {
    let dispatch: Dispatch
    var now = Date()

    @Environment(\.dynamicTypeSize) private var dts

    var body: some View {
        HStack(alignment: .top, spacing: 11) {
            StatusDisc(status: dispatch.status)
                .padding(.top, 2)
            VStack(alignment: .leading, spacing: 0) {
                Text(dispatch.displayText)
                    .llFont(.recentTitle)
                    .foregroundStyle(LLColor.ink)
                    .lineLimit(dts > .xxLarge ? 2 : 1)
                    .frame(maxWidth: .infinity, alignment: .leading)
                HStack(spacing: 10) {
                    Text(dispatch.target.displayTitle)
                        .lineLimit(1)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    Text(LLDate.relative(dispatch.date, now: now))
                }
                .llFont(.meta)
                .foregroundStyle(LLColor.dim)
                .padding(.top, 2)
            }
        }
        .padding(.vertical, 10)
        .contentShape(Rectangle())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(dispatch.status.word). \(dispatch.displayText). \(dispatch.target.displayTitle), \(LLDate.relative(dispatch.date, now: now))")
        .accessibilityAddTraits(.isButton)
    }
}

extension Dispatch {
    /// A recording that is not transcribed yet shows its length.
    var displayText: String {
        if !transcript.isEmpty { return transcript }
        return "Recording " + LLDate.clock(TimeInterval(durationMs ?? 0) / 1000)
    }
}
