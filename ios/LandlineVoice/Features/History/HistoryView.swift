import SwiftUI

/// All dispatches, newest first. Opened from `Recent > All`.
struct HistoryView: View {
    @Environment(AppState.self) private var appState
    @Environment(PairedSession.self) private var session
    @State private var loaded = false

    var body: some View {
        ScrollView {
            if session.all.isEmpty {
                if !loaded {
                    ProgressView().padding(.top, 48)
                }
            } else {
                TimelineView(.periodic(from: .now, by: 30)) { timeline in
                    LazyVStack(spacing: 0) {
                        ForEach(Array(session.all.enumerated()), id: \.element.id) { index, dispatch in
                            if index > 0 { DashedDivider().padding(.horizontal, 14) }
                            Button {
                                appState.path.append(AppRoute.dispatch(dispatch.id))
                            } label: {
                                DispatchRow(dispatch: dispatch, now: timeline.date)
                                    .padding(.horizontal, 14)
                            }
                            .buttonStyle(RowPressStyle())
                        }
                    }
                    .llGroup()
                    .padding(.horizontal, 16)
                    .padding(.vertical, 12)
                }
            }
        }
        .refreshable { await session.loadHistory() }
        .llScreen("History")
        .task {
            await session.loadHistory()
            loaded = true
        }
    }
}
