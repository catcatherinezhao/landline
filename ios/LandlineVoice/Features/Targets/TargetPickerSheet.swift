import SwiftUI

/// The sheet from the pill: Auto-route, New thread, Inbox, then Threads and Agents.
struct TargetPickerSheet: View {
    let session: PairedSession
    let model: TargetsModel

    @Environment(\.dismiss) private var dismiss
    @State private var query = ""

    private var threads: [ThreadCandidate] {
        let all = model.targets.threads
        let needle = query.trimmingCharacters(in: .whitespaces).lowercased()
        guard !needle.isEmpty else { return all }
        return all.filter { $0.displayTitle.lowercased().contains(needle) || $0.meta.lowercased().contains(needle) }
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                VStack(spacing: 0) {
                    row(.auto, title: "Auto-route", symbol: "arrow.triangle.branch")
                    DashedDivider()
                    row(.newThread, title: "New thread", symbol: "plus.bubble")
                    DashedDivider()
                    row(.inbox, title: "Inbox", symbol: "tray")
                }
                .llGroup()

                if !model.targets.threads.isEmpty {
                    GroupHeader(title: "Threads") {
                        if model.isLoading { ProgressView().controlSize(.small) }
                    }
                    .padding(.top, 8)
                    if model.targets.threads.count > 8 {
                        searchField.padding(.bottom, 10)
                    }
                    if !threads.isEmpty {
                        TimelineView(.periodic(from: .now, by: 30)) { timeline in
                            DashedRows(data: threads) { thread in
                                row(.thread(harness: thread.harness, id: thread.threadId, title: thread.displayTitle),
                                    title: thread.displayTitle, meta: thread.meta,
                                    time: LLDate.relative(thread.date, now: timeline.date))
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
                        row(.agent(id: agent.id, name: agent.name), title: agent.name.isEmpty ? agent.id : agent.name, meta: agent.kind ?? "")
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

    private var searchField: some View {
        HStack(spacing: 8) {
            Image(systemName: "magnifyingglass")
                .font(.system(size: 14, weight: .medium))
                .foregroundStyle(LLColor.dim)
            TextField("", text: $query, prompt: Text("Search").foregroundStyle(LLColor.placeholder))
                .llFont(.row)
                .foregroundStyle(LLColor.ink)
                .autocorrectionDisabled()
                .textInputAutocapitalization(.never)
                .submitLabel(.search)
        }
        .padding(.horizontal, 12)
        .frame(height: 44)
        .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(LLColor.panel))
        .overlay(RoundedRectangle(cornerRadius: 12, style: .continuous).strokeBorder(LLColor.rule2, lineWidth: 1))
    }

    private func row(_ selection: TargetSelection, title: String, symbol: String? = nil, meta: String = "", time: String = "") -> some View {
        let selected = isSelected(selection)
        return Button {
            session.target = selection
            Haptics.shared.cancelZone()
            dismiss()
        } label: {
            HStack(spacing: 10) {
                if let symbol {
                    Image(systemName: symbol)
                        .font(.system(size: 15, weight: .medium))
                        .foregroundStyle(LLColor.ink2)
                        .frame(width: 22)
                }
                VStack(alignment: .leading, spacing: 2) {
                    Text(title)
                        .llFont(.row)
                        .foregroundStyle(LLColor.ink)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    if !meta.isEmpty {
                        Text(meta)
                            .llFont(.meta)
                            .foregroundStyle(LLColor.dim)
                            .lineLimit(1)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                if !time.isEmpty {
                    Text(time).llFont(.meta).foregroundStyle(LLColor.dim)
                }
                if selected {
                    Image(systemName: "checkmark")
                        .font(.system(size: 14, weight: .bold))
                        .foregroundStyle(LLColor.amberText)
                }
            }
            .padding(.horizontal, 14)
            .padding(.vertical, meta.isEmpty ? 0 : 8)
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(RowPressStyle())
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    /// A saved thread stays selected when its title changes.
    private func isSelected(_ selection: TargetSelection) -> Bool {
        switch (selection, session.target) {
        case (.thread(let h1, let id1, _), .thread(let h2, let id2, _)): return h1 == h2 && id1 == id2
        case (.agent(let id1, _), .agent(let id2, _)): return id1 == id2
        default: return selection == session.target
        }
    }
}
