import SwiftUI

/// One dispatch: the editable transcript, then `Details` with the routing reason and latency.
struct DispatchDetailView: View {
    let dispatchID: String

    @Environment(PairedSession.self) private var session
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        ScrollView {
            if let dispatch = session.dispatch(id: dispatchID) {
                VStack(alignment: .leading, spacing: 0) {
                    ReceiptCard(
                        dispatch: dispatch,
                        learned: session.learned[dispatch.id] ?? [],
                        onCorrect: { text in await correct(dispatch, text: text) },
                        onRetry: { Task { await session.retry(dispatch) } },
                        onResend: { Task { _ = try? await session.correct(dispatch, text: dispatch.transcript, reRoute: true) } }
                    )
                    .padding(.horizontal, -16)

                    let rows = details(dispatch)
                    if !rows.isEmpty {
                        GroupHeader("Details").padding(.top, 14)
                        VStack(spacing: 0) {
                            ForEach(Array(rows.enumerated()), id: \.offset) { index, row in
                                if index > 0 { DashedDivider() }
                                SettingsRow(title: row.0) {
                                    Text(row.1)
                                        .llFont(.meta)
                                        .foregroundStyle(LLColor.dim)
                                        .multilineTextAlignment(.trailing)
                                        .lineLimit(3)
                                }
                            }
                        }
                        .llGroup()
                    }

                    if let raw = dispatch.rawTranscript, !raw.isEmpty, raw != dispatch.transcript {
                        GroupHeader("Heard").padding(.top, 14)
                        Text(raw)
                            .llFont(.receipt)
                            .foregroundStyle(LLColor.ink2)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(14)
                            .llGroup()
                    }
                }
                .padding(.horizontal, 16)
                .padding(.bottom, 24)
            }
        }
        .scrollDismissesKeyboard(.interactively)
        .llScreen("Dispatch")
        .task {
            // Opened before the list is loaded (for example from a cold launch): read it now.
            if session.dispatch(id: dispatchID) == nil { await session.loadHistory() }
        }
        .onChange(of: session.dispatch(id: dispatchID) == nil) { _, missing in
            if missing { dismiss() }
        }
    }

    private func details(_ dispatch: Dispatch) -> [(String, String)] {
        var rows: [(String, String)] = []
        rows.append(("Target", dispatch.target.displayTitle))
        if let reason = dispatch.target.reason, !reason.isEmpty { rows.append(("Reason", reason)) }
        if let harness = dispatch.target.harness, !harness.isEmpty { rows.append(("Harness", harness)) }
        if let provider = dispatch.provider, !provider.isEmpty, provider != "text" { rows.append(("Model", provider)) }
        if let duration = dispatch.durationMs, duration > 0 { rows.append(("Duration", LLDate.clock(TimeInterval(duration) / 1000))) }
        if let latency = dispatch.latency {
            if let ms = latency.sttMs, ms > 0 { rows.append(("Speech", "\(ms) ms")) }
            if let ms = latency.correctMs, ms > 0 { rows.append(("Corrections", "\(ms) ms")) }
            if let ms = latency.routeMs, ms > 0 { rows.append(("Routing", "\(ms) ms")) }
            if let ms = latency.totalMs, ms > 0 { rows.append(("Total", "\(ms) ms")) }
        }
        if let date = dispatch.date {
            rows.append(("Sent", date.formatted(date: .abbreviated, time: .shortened)))
        }
        if let error = dispatch.error, !error.isEmpty { rows.append(("Error", error)) }
        return rows
    }

    private func correct(_ dispatch: Dispatch, text: String) async -> Bool {
        do {
            let response = try await session.correct(dispatch, text: text, reRoute: false)
            if let first = response.learnedCorrections.first {
                Haptics.shared.learned()
                UIAccessibility.post(notification: .announcement, argument: "Learned \(first.intended)")
            }
            return true
        } catch {
            Haptics.shared.failed()
            return false
        }
    }
}
