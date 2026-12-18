import SwiftUI

/// One target in a list: optional glyph, title, optional metadata below the title,
/// optional mono value on the trailing side, and a check mark when it is the voice target.
struct TargetRow: View {
    let title: String
    var symbol: String? = nil
    var meta: String = ""
    var trailing: String = ""
    var selected = false

    var body: some View {
        HStack(spacing: 10) {
            if let symbol {
                Image(systemName: symbol)
                    .font(.system(size: 15, weight: .medium))
                    .foregroundStyle(LLColor.ink2)
                    .frame(width: 22)
                    .accessibilityHidden(true)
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
            if !trailing.isEmpty {
                Text(trailing)
                    .llFont(.meta)
                    .foregroundStyle(LLColor.dim)
                    .lineLimit(1)
            }
            if selected { TargetCheck() }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, meta.isEmpty ? 0 : 8)
        .frame(minHeight: 44)
        .contentShape(Rectangle())
    }
}

/// The check mark on the row that is the voice target.
struct TargetCheck: View {
    var body: some View {
        Image(systemName: "checkmark")
            .font(.system(size: 14, weight: .bold))
            .foregroundStyle(LLColor.amberText)
            .accessibilityHidden(true)
    }
}
