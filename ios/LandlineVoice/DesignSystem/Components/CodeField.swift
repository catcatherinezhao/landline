import SwiftUI

/// Six code cells driven by one hidden text field. A paste of six digits fills all cells.
struct CodeField: View {
    @Binding var code: String

    @Environment(\.llMetrics) private var metrics
    @FocusState private var focused: Bool

    var body: some View {
        ZStack {
            HStack(spacing: 8) {
                ForEach(0..<6, id: \.self) { index in
                    cell(index)
                    if index == 2 { Color.clear.frame(width: 6, height: 1) }
                }
            }
            .accessibilityHidden(true)

            TextField("", text: $code)
                .keyboardType(.numberPad)
                .textContentType(.oneTimeCode)
                .focused($focused)
                .foregroundStyle(.clear)
                .tint(.clear)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .contentShape(Rectangle())
                .opacity(0.02)
                .accessibilityLabel("Code")
                .accessibilityValue(code)
        }
        .frame(height: metrics.codeCellHeight)
        .contentShape(Rectangle())
        .onTapGesture { focused = true }
        .onChange(of: code) { old, new in
            let digits = String(new.filter(\.isNumber).prefix(6))
            if digits != new {
                code = digits
                return
            }
            if digits.count > old.count { Haptics.shared.codeCell() }
            if digits.count == 6 { focused = false }
        }
    }

    private func cell(_ index: Int) -> some View {
        let digits = Array(code)
        let active = focused && index == min(digits.count, 5)
        return Text(index < digits.count ? String(digits[index]) : " ")
            .llFont(.codeDigit)
            .foregroundStyle(LLColor.ink)
            .frame(maxWidth: .infinity)
            .frame(height: metrics.codeCellHeight)
            .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(LLColor.panel))
            .overlay(RoundedRectangle(cornerRadius: 12, style: .continuous).strokeBorder(active ? LLColor.ink : LLColor.rule2, lineWidth: active ? 1.5 : 1))
    }
}
