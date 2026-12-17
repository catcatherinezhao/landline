import SwiftUI

/// Add a vocabulary term: `Term`, an optional `Category`, `Save`.
struct AddTermSheet: View {
    let model: SettingsModel

    static let categories = ["person", "product", "technical"]

    @Environment(\.dismiss) private var dismiss
    @State private var term = ""
    @State private var category = ""
    @State private var isSaving = false
    @FocusState private var focused: Bool

    private var canSave: Bool { !term.trimmingCharacters(in: .whitespaces).isEmpty && !isSaving }

    var body: some View {
        VStack(spacing: 10) {
            HStack(spacing: 8) {
                TextField("", text: $term, prompt: Text("Term").foregroundStyle(LLColor.dim))
                    .llFont(.fieldMono)
                    .foregroundStyle(LLColor.ink)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                    .focused($focused)
                    .submitLabel(.done)
                    .onSubmit { if canSave { save() } }
                    .accessibilityLabel("Term")
                Menu {
                    Picker("Category", selection: $category) {
                        Text("None").tag("")
                        ForEach(Self.categories, id: \.self) { Text($0.capitalized).tag($0) }
                    }
                } label: {
                    HStack(spacing: 4) {
                        Text(category.isEmpty ? "Category" : category.capitalized)
                            .font(.system(size: 15))
                        Image(systemName: "chevron.up.chevron.down")
                            .font(.system(size: 11, weight: .semibold))
                    }
                    .foregroundStyle(category.isEmpty ? LLColor.dim : LLColor.ink)
                    .frame(minHeight: LLSpace.hitTarget)
                }
                .accessibilityLabel("Category")
            }
            .llField(focused: focused)
            Spacer(minLength: 0)
            ActionCapsule("Save", style: .ink, height: 50, isLoading: isSaving, action: save)
                .disabled(!canSave)
        }
        .padding(.horizontal, 16)
        .padding(.top, 28)
        .padding(.bottom, 12)
        .background(LLColor.paper)
        .presentationDetents([.height(200)])
        .presentationDragIndicator(.visible)
        .presentationBackground(LLColor.paper)
        .onAppear { focused = true }
    }

    private func save() {
        guard canSave else { return }
        isSaving = true
        Task {
            let ok = await model.saveTerm(term.trimmingCharacters(in: .whitespaces), category: category.isEmpty ? nil : category)
            isSaving = false
            if ok {
                Haptics.shared.learned()
                dismiss()
            }
        }
    }
}
