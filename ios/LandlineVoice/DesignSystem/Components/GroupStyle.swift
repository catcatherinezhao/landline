import SwiftUI

extension View {
    /// Settings group: panel fill, 1 pt rule border, radius 14.
    func llGroup() -> some View {
        self
            .background(LLColor.panel)
            .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: 14, style: .continuous).strokeBorder(LLColor.rule, lineWidth: 1))
    }

    /// Text field: height 52, radius 12, panel fill, rule2 border.
    func llField(focused: Bool = false) -> some View {
        self
            .padding(.horizontal, 14)
            .frame(height: 52)
            .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(LLColor.panel))
            .overlay(RoundedRectangle(cornerRadius: 12, style: .continuous).strokeBorder(focused ? LLColor.ink : LLColor.rule2, lineWidth: 1))
    }
}

/// A vertical stack of rows with dashed separators between them.
struct DashedRows<Data: RandomAccessCollection, Row: View>: View where Data.Element: Identifiable {
    let data: Data
    @ViewBuilder let row: (Data.Element) -> Row

    var body: some View {
        VStack(spacing: 0) {
            ForEach(Array(data.enumerated()), id: \.element.id) { index, element in
                if index > 0 { DashedDivider() }
                row(element)
            }
        }
    }
}
