import SwiftUI

/// Mono section label. Uppercase comes from the style, not from the string.
struct SectionLabel: View {
    let title: String

    init(_ title: String) { self.title = title }

    var body: some View {
        Text(title)
            .llFont(.sectionLabel)
            .foregroundStyle(LLColor.brass)
            .accessibilityAddTraits(.isHeader)
    }
}
