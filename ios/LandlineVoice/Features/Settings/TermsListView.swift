import SwiftUI

/// All vocabulary terms. Searchable; a trailing swipe deletes.
struct TermsListView: View {
    let model: SettingsModel

    @State private var query = ""
    @State private var showAdd = false

    private var rows: [VocabTerm] {
        let needle = query.trimmingCharacters(in: .whitespaces).lowercased()
        guard !needle.isEmpty else { return model.terms }
        return model.terms.filter { $0.term.lowercased().contains(needle) }
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                if let error = model.error {
                    ErrorNote(error: error).padding(.bottom, 10)
                }
                if !rows.isEmpty {
                    DashedRows(data: rows) { item in
                        SwipeRow(onDelete: { Task { await model.deleteTerm(item) } }) {
                            TermRow(term: item)
                        }
                    }
                    .llGroup()
                }
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
        }
        .task {
            if !model.loaded { await model.load() }
        }
        .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: "Search")
        .autocorrectionDisabled()
        .textInputAutocapitalization(.never)
        .llScreen("Terms")
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button {
                    showAdd = true
                } label: {
                    Image(systemName: "plus")
                }
                .accessibilityLabel("Add term")
            }
        }
        .sheet(isPresented: $showAdd) {
            AddTermSheet(model: model)
        }
    }
}

/// One term: the term, its category, hit count and source badge.
struct TermRow: View {
    let term: VocabTerm

    var body: some View {
        HStack(spacing: 10) {
            Text(term.term)
                .llFont(.ruleIntended)
                .foregroundStyle(LLColor.ink)
                .lineLimit(1)
            if let category = term.category, !category.isEmpty {
                Text(category)
                    .llFont(.meta)
                    .foregroundStyle(LLColor.dim)
                    .lineLimit(1)
            }
            Spacer(minLength: 4)
            Text("\(term.hits ?? 0)×")
                .llFont(.meta)
                .monospacedDigit()
                .foregroundStyle(LLColor.dim)
            SourceBadge(VocabSource(term.source))
        }
        .padding(.horizontal, 14)
        .frame(minHeight: 44)
        .contentShape(Rectangle())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(term.term), used \(term.hits ?? 0) times, \(VocabSource(term.source).label.lowercased())")
    }
}
