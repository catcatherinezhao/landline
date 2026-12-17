import SwiftUI

/// A 44 pt settings row: key on the leading side, value on the trailing side.
struct SettingsRow<Trailing: View>: View {
    let title: String
    var titleColor: Color = LLColor.ink
    @ViewBuilder let trailing: () -> Trailing

    var body: some View {
        HStack(spacing: 10) {
            Text(title)
                .llFont(.row)
                .foregroundStyle(titleColor)
                .frame(maxWidth: .infinity, alignment: .leading)
            trailing()
        }
        .padding(.horizontal, 14)
        .frame(minHeight: 44)
        .contentShape(Rectangle())
    }
}

extension SettingsRow where Trailing == EmptyView {
    init(title: String, titleColor: Color = LLColor.ink) {
        self.init(title: title, titleColor: titleColor) { EmptyView() }
    }
}

/// Row press feedback: the `panel2` fill.
struct RowPressStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.background(configuration.isPressed ? LLColor.panel2 : Color.clear)
    }
}

/// Section header for settings groups: label on the leading side, optional controls on the trailing side.
struct GroupHeader<Trailing: View>: View {
    let title: String
    @ViewBuilder let trailing: () -> Trailing

    var body: some View {
        HStack(spacing: 6) {
            SectionLabel(title)
            Spacer(minLength: 8)
            trailing()
        }
        .padding(.leading, 4)
        .frame(minHeight: 34)
    }
}

extension GroupHeader where Trailing == EmptyView {
    init(_ title: String) {
        self.init(title: title) { EmptyView() }
    }
}

/// Small text link with a chevron, for `All` and `All N`.
struct ChevronLink: View {
    let title: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 2) {
                Text(title).font(.system(size: 14, weight: .medium))
                Image(systemName: "chevron.right").font(.system(size: 10, weight: .bold))
            }
            .foregroundStyle(LLColor.amberText)
            .frame(minWidth: LLSpace.hitTarget, minHeight: LLSpace.hitTarget, alignment: .trailing)
            .contentShape(Rectangle())
        }
        .buttonStyle(PressScaleStyle())
    }
}
