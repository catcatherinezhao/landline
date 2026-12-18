import SwiftUI

/// Search field for lists: height 44, radius 12, panel fill, rule2 border.
struct SearchField: View {
    @Binding var text: String

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "magnifyingglass")
                .font(.system(size: 14, weight: .medium))
                .foregroundStyle(LLColor.dim)
                .accessibilityHidden(true)
            TextField("", text: $text, prompt: Text("Search").foregroundStyle(LLColor.placeholder))
                .llFont(.row)
                .foregroundStyle(LLColor.ink)
                .autocorrectionDisabled()
                .textInputAutocapitalization(.never)
                .submitLabel(.search)
                .accessibilityLabel("Search")
        }
        .padding(.horizontal, 12)
        .frame(height: 44)
        .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(LLColor.panel))
        .overlay(RoundedRectangle(cornerRadius: 12, style: .continuous).strokeBorder(LLColor.rule2, lineWidth: 1))
    }
}
