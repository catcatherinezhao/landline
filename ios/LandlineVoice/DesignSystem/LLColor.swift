import SwiftUI
import UIKit

/// Color tokens. One color set per token in `Assets.xcassets/Colors`, with Any, Dark and High Contrast appearances.
enum LLColor {
    static let paper = Color(ColorResource.paper)
    static let panel = Color(ColorResource.panel)
    static let panel2 = Color(ColorResource.panel2)
    static let ink = Color(ColorResource.ink)
    static let ink2 = Color(ColorResource.ink2)
    static let dim = Color(ColorResource.dim)
    static let rule = Color(ColorResource.rule)
    static let rule2 = Color(ColorResource.rule2)
    static let placeholder = Color(ColorResource.placeholder)
    static let amber = Color(ColorResource.amber)
    static let amberText = Color(ColorResource.amberText)
    static let amberSoft = Color(ColorResource.amberSoft)
    static let onAmber = Color(ColorResource.onAmber)
    static let green = Color(ColorResource.green)
    static let greenText = Color(ColorResource.greenText)
    static let greenSoft = Color(ColorResource.greenSoft)
    static let red = Color(ColorResource.red)
    static let redSoft = Color(ColorResource.redSoft)
    static let brass = Color(ColorResource.brass)
}

/// UIKit versions of the tokens for `UITextView` and input accessory views.
enum LLUIColor {
    static let paper = UIColor(resource: ColorResource.paper)
    static let panel = UIColor(resource: ColorResource.panel)
    static let ink = UIColor(resource: ColorResource.ink)
    static let ink2 = UIColor(resource: ColorResource.ink2)
    static let dim = UIColor(resource: ColorResource.dim)
    static let rule2 = UIColor(resource: ColorResource.rule2)
    static let amber = UIColor(resource: ColorResource.amber)
    static let amberSoft = UIColor(resource: ColorResource.amberSoft)
    static let green = UIColor(resource: ColorResource.green)
}

enum LLShadow {
    /// Card elevation. Light theme uses a soft shadow. Dark theme uses black only.
    /// Put it on the background shape, so that views inside the card get no shadow of their own.
    static func card(_ scheme: ColorScheme) -> (color: Color, radius: CGFloat, y: CGFloat) {
        (.black.opacity(scheme == .dark ? 0.5 : 0.10), 11, 8)
    }
}

extension Shape {
    /// The shape filled with `color` and the card shadow below it.
    func llCardFill(_ color: Color, scheme: ColorScheme) -> some View {
        let shadow = LLShadow.card(scheme)
        return fill(color).shadow(color: shadow.color, radius: shadow.radius, y: shadow.y)
    }
}
