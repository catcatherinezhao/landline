import SwiftUI
import UIKit

/// Type tokens. Each token is a fixed size that scales with Dynamic Type relative to a text style.
struct LLFont: Equatable {
    var size: CGFloat
    var weight: Font.Weight
    var design: Font.Design
    var textStyle: UIFont.TextStyle
    var lineHeight: CGFloat? = nil
    var tracking: CGFloat = 0
    var italic = false
    var uppercase = false
    var monoDigit = false

    static let wordmark = LLFont(size: 22, weight: .semibold, design: .serif, textStyle: .title2, italic: true)
    static let screenTitle = LLFont(size: 32, weight: .semibold, design: .serif, textStyle: .largeTitle, lineHeight: 37, tracking: -0.4)
    static let navTitle = LLFont(size: 18, weight: .semibold, design: .serif, textStyle: .headline)
    static let transcriptXL = LLFont(size: 30, weight: .regular, design: .serif, textStyle: .title1, lineHeight: 38, tracking: -0.3)
    static let transcriptXLCompact = LLFont(size: 26, weight: .regular, design: .serif, textStyle: .title1, lineHeight: 33, tracking: -0.3)
    static let transcriptL = LLFont(size: 24, weight: .regular, design: .serif, textStyle: .title2, lineHeight: 32, tracking: -0.1)
    static let transcriptM = LLFont(size: 20, weight: .regular, design: .serif, textStyle: .title3, lineHeight: 29, tracking: -0.1)
    static let receipt = LLFont(size: 19, weight: .regular, design: .serif, textStyle: .title3, lineHeight: 27, tracking: -0.1)
    static let button = LLFont(size: 17, weight: .semibold, design: .default, textStyle: .body)
    static let row = LLFont(size: 16, weight: .regular, design: .default, textStyle: .callout)
    static let pill = LLFont(size: 15, weight: .medium, design: .default, textStyle: .subheadline)
    static let recentTitle = LLFont(size: 15, weight: .regular, design: .default, textStyle: .subheadline, lineHeight: 20)
    static let chipMeta = LLFont(size: 13, weight: .medium, design: .default, textStyle: .footnote)
    static let rule = LLFont(size: 14, weight: .regular, design: .monospaced, textStyle: .footnote)
    static let ruleIntended = LLFont(size: 14, weight: .semibold, design: .monospaced, textStyle: .footnote)
    static let timer = LLFont(size: 15, weight: .medium, design: .monospaced, textStyle: .subheadline, monoDigit: true)
    static let meta = LLFont(size: 12, weight: .medium, design: .monospaced, textStyle: .caption1)
    static let sectionLabel = LLFont(size: 11, weight: .semibold, design: .monospaced, textStyle: .caption2, tracking: 1.4, uppercase: true)
    static let badge = LLFont(size: 9.5, weight: .semibold, design: .monospaced, textStyle: .caption2, tracking: 0.7, uppercase: true)
    static let codeDigit = LLFont(size: 26, weight: .medium, design: .monospaced, textStyle: .title1)
    static let chip = LLFont(size: 12.5, weight: .medium, design: .monospaced, textStyle: .footnote)
    static let fieldMono = LLFont(size: 15, weight: .regular, design: .monospaced, textStyle: .subheadline)

    /// The transcript step for a character count. Up to 90: XL. 91 to 280: L. More: M.
    static func transcript(for count: Int, compact: Bool) -> LLFont {
        if count <= 90 { return compact ? .transcriptXLCompact : .transcriptXL }
        if count <= 280 { return .transcriptL }
        return .transcriptM
    }

    func scaled(_ value: CGFloat, _ dts: DynamicTypeSize) -> CGFloat {
        let traits = UITraitCollection(preferredContentSizeCategory: UIContentSizeCategory(dts))
        return UIFontMetrics(forTextStyle: textStyle).scaledValue(for: value, compatibleWith: traits)
    }

    func font(_ dts: DynamicTypeSize) -> Font {
        var f = Font.system(size: scaled(size, dts), weight: weight, design: design)
        if italic { f = f.italic() }
        if monoDigit { f = f.monospacedDigit() }
        return f
    }

    func uiFont(_ dts: DynamicTypeSize) -> UIFont {
        let pointSize = scaled(size, dts)
        let uiWeight: UIFont.Weight = weight == .semibold ? .semibold : (weight == .medium ? .medium : .regular)
        let base = UIFont.systemFont(ofSize: pointSize, weight: uiWeight)
        let uiDesign: UIFontDescriptor.SystemDesign = design == .serif ? .serif : (design == .monospaced ? .monospaced : .default)
        guard let descriptor = base.fontDescriptor.withDesign(uiDesign) else { return base }
        return UIFont(descriptor: descriptor, size: pointSize)
    }

    /// Extra space between lines so that the line box matches the token line height.
    func lineSpacing(_ dts: DynamicTypeSize) -> CGFloat {
        guard let lineHeight else { return 0 }
        return max(0, scaled(lineHeight, dts) - uiFont(dts).lineHeight)
    }
}

private struct LLFontModifier: ViewModifier {
    @Environment(\.dynamicTypeSize) private var dts
    let spec: LLFont

    func body(content: Content) -> some View {
        content
            .font(spec.font(dts))
            .tracking(spec.tracking)
            .lineSpacing(spec.lineSpacing(dts))
            .textCase(spec.uppercase ? .uppercase : nil)
    }
}

extension View {
    func llFont(_ spec: LLFont) -> some View { modifier(LLFontModifier(spec: spec)) }
}
