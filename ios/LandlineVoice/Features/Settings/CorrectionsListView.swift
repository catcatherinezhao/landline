import SwiftUI

/// All correction rules. Searchable; a trailing swipe deletes.
struct CorrectionsListView: View {
    let model: SettingsModel

    @State private var query = ""
    @State private var sheet: SettingsView.SheetKind?

    private var rows: [Correction] {
        let needle = query.trimmingCharacters(in: .whitespaces).lowercased()
        guard !needle.isEmpty else { return model.corrections }
        return model.corrections.filter { $0.heard.lowercased().contains(needle) || $0.intended.lowercased().contains(needle) }
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                if let error = model.error {
                    ErrorNote(error: error).padding(.bottom, 10)
                }
                if !rows.isEmpty {
                    DashedRows(data: rows) { item in
                        SwipeRow(onDelete: { Task { await model.deleteCorrection(item) } }, onTap: { sheet = .editCorrection(item) }) {
                            RuleRow(correction: item)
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
        .llScreen("Corrections")
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button {
                    sheet = .addCorrection
                } label: {
                    Image(systemName: "plus")
                }
                .accessibilityLabel("Add correction")
            }
        }
        .sheet(item: $sheet) { kind in
            if case .editCorrection(let item) = kind {
                AddCorrectionSheet(model: model, editing: item)
            } else {
                AddCorrectionSheet(model: model, editing: nil)
            }
        }
    }
}
