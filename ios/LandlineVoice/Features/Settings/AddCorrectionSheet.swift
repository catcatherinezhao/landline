import SwiftUI

/// Add or edit a correction rule: `Heard`, `Intended`, `Save`.
struct AddCorrectionSheet: View {
    let model: SettingsModel
    let editing: Correction?

    private enum Field { case heard, intended }

    @Environment(\.dismiss) private var dismiss
    @State private var heard = ""
    @State private var intended = ""
    @State private var isSaving = false
    @FocusState private var focus: Field?

    private var canSave: Bool {
        let h = heard.trimmingCharacters(in: .whitespaces)
        let i = intended.trimmingCharacters(in: .whitespaces)
        return !h.isEmpty && !i.isEmpty && h != i && !isSaving
    }

    var body: some View {
        VStack(spacing: 10) {
            field("Heard", text: $heard, field: .heard)
                .submitLabel(.next)
                .onSubmit { focus = .intended }
            field("Intended", text: $intended, field: .intended)
                .submitLabel(.done)
                .onSubmit { if canSave { save() } }
            Spacer(minLength: 0)
            ActionCapsule("Save", style: .ink, height: 50, isLoading: isSaving, action: save)
                .disabled(!canSave)
        }
        .padding(.horizontal, 16)
        .padding(.top, 28)
        .padding(.bottom, 12)
        .background(LLColor.paper)
        .presentationDetents([.height(260)])
        .presentationDragIndicator(.visible)
        .presentationBackground(LLColor.paper)
        .onAppear {
            heard = editing?.heard ?? ""
            intended = editing?.intended ?? ""
            focus = .heard
        }
    }

    private func field(_ title: String, text: Binding<String>, field: Field) -> some View {
        TextField("", text: text, prompt: Text(title).foregroundStyle(LLColor.dim))
            .llFont(.fieldMono)
            .foregroundStyle(LLColor.ink)
            .autocorrectionDisabled()
            .textInputAutocapitalization(.never)
            .focused($focus, equals: field)
            .llField(focused: focus == field)
            .accessibilityLabel(title)
    }

    private func save() {
        guard canSave else { return }
        isSaving = true
        Task {
            let ok = await model.saveCorrection(
                heard: heard.trimmingCharacters(in: .whitespaces),
                intended: intended.trimmingCharacters(in: .whitespaces),
                replacing: editing)
            isSaving = false
            if ok {
                Haptics.shared.learned()
                dismiss()
            }
        }
    }
}
