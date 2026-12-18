import SwiftUI
import UIKit

/// The Landline paper and ink colors for widgets and the Live Activity.
/// The extension has no asset catalog, so the values are set here.
struct WidgetPalette {
    let paper: Color
    let ink: Color
    let dim: Color
    let rule: Color
    let amber: Color
    let amberText: Color
    let onAmber: Color
    let green: Color
    let red: Color

    static let light = WidgetPalette(
        paper: Color(hex: 0xF3EFE6), ink: Color(hex: 0x1D1B16), dim: Color(hex: 0x5C574B), rule: Color(hex: 0xD9D2C1),
        amber: Color(hex: 0xC9741A), amberText: Color(hex: 0x96520F), onAmber: Color(hex: 0x1D1B16),
        green: Color(hex: 0x2F7D4F), red: Color(hex: 0xB3402E))

    static let dark = WidgetPalette(
        paper: Color(hex: 0x15140F), ink: Color(hex: 0xECE6D6), dim: Color(hex: 0xA59E8B), rule: Color(hex: 0x2E2B21),
        amber: Color(hex: 0xE8963A), amberText: Color(hex: 0xF0A858), onAmber: Color(hex: 0x15140F),
        green: Color(hex: 0x5FBF86), red: Color(hex: 0xE0705C))

    static func resolve(_ scheme: ColorScheme) -> WidgetPalette { scheme == .dark ? dark : light }

    /// Colors for modifiers that cannot read the color scheme.
    static let adaptivePaper = Color(uiColor: UIColor { $0.userInterfaceStyle == .dark ? UIColor(dark.paper) : UIColor(light.paper) })
    static let adaptiveInk = Color(uiColor: UIColor { $0.userInterfaceStyle == .dark ? UIColor(dark.ink) : UIColor(light.ink) })
}

private extension Color {
    init(hex: UInt32) {
        self.init(.sRGB,
                  red: Double((hex >> 16) & 0xFF) / 255,
                  green: Double((hex >> 8) & 0xFF) / 255,
                  blue: Double(hex & 0xFF) / 255,
                  opacity: 1)
    }
}
