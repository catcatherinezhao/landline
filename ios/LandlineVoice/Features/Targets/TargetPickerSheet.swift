import SwiftUI

/// The sheet from the pill: Landline inbox, New thread, Direct fast router, then Threads and Agents.
struct TargetPickerSheet: View {
    let session: PairedSession
    let model: TargetsModel

    @Environment(\.dismiss) private var dismiss
    @State private var query = ""

    private var threads: [ThreadCandidate] {
        let all = model.targets.threads
        let needle = query.trimmingCharacters(in: .whitespaces).lowercased()
        guard !needle.isEmpty else { return all }
        return all.filter { $0.matches(needle) }
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                VStack(spacing: 0) {
                    row(.inbox, symbol: "tray.full", trailing: session.inboxAgent?.displayName ?? "")
                    DashedDivider()
                    row(.newThread, symbol: "plus.bubble")
                    DashedDivider()
                    row(.auto, symbol: "arrow.triangle.branch")
                }
                .llGroup()

                if !model.targets.threads.isEmpty {
                    GroupHeader(title: "Threads") {
                        if model.isLoading { ProgressView().controlSize(.small) }
                    }
                    .padding(.top, 8)
                    if model.targets.threads.count > 8 {
                        SearchField(text: $query).padding(.bottom, 10)
                    }
                    if !threads.isEmpty {
                        TimelineView(.periodic(from: .now, by: 30)) { timeline in
                            DashedRows(data: threads) { thread in
                                row(thread.selection, meta: thread.meta,
                                    trailing: LLDate.relative(thread.date, now: timeline.date))
                            }
                            .llGroup()
                        }
                    }
                } else if model.isLoading {
                    ProgressView()
                        .frame(maxWidth: .infinity)
                        .padding(.top, 24)
                }

                if !model.targets.agents.isEmpty {
                    GroupHeader("Agents").padding(.top, 8)
                    DashedRows(data: model.targets.agents) { agent in
                        row(.agent(id: agent.id, name: agent.name), meta: agent.kind ?? "")
                    }
                    .llGroup()
                }

                HStack(spacing: 8) {
                    Lamp(state: session.lamp)
                    Text(session.pairing.host)
                        .llFont(.meta)
                        .foregroundStyle(LLColor.dim)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
                .padding(.top, 18)
                .padding(.leading, 4)
                .accessibilityElement(children: .combine)
            }
            .padding(.horizontal, 16)
            .padding(.top, 28)
            .padding(.bottom, 24)
        }
        .scrollDismissesKeyboard(.interactively)
        .background(LLColor.paper)
        .task { await model.load(session: session) }
    }

    private func row(_ selection: TargetSelection, symbol: String? = nil, meta: String = "", trailing: String = "") -> some View {
        let selected = selection.isSameTarget(as: session.target)
        return Button {
            session.target = selection
            Haptics.shared.cancelZone()
            dismiss()
        } label: {
            TargetRow(title: selection.title, symbol: symbol, meta: meta, trailing: trailing, selected: selected)
        }
        .buttonStyle(RowPressStyle())
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}
