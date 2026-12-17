import SwiftUI

/// Spacing scale: 4, 8, 12, 16, 20, 24, 32.
enum LLSpace {
    static let s4: CGFloat = 4
    static let s8: CGFloat = 8
    static let s12: CGFloat = 12
    static let s16: CGFloat = 16
    static let s20: CGFloat = 20
    static let s24: CGFloat = 24
    static let s32: CGFloat = 32
    static let hitTarget: CGFloat = 44
}

/// Sizes that change on compact screens (width 320 or height below 700).
struct LLMetrics: Equatable {
    var compact = false

    var screenMargin: CGFloat { compact ? 16 : 20 }
    var pairingMargin: CGFloat { compact ? 16 : 24 }
    var settingsMargin: CGFloat { 16 }
    var canvasMargin: CGFloat { compact ? 16 : 24 }
    var topBarHeight: CGFloat { 56 }
    var micBezel: CGFloat { compact ? 104 : 120 }
    var micDisc: CGFloat { compact ? 80 : 94 }
    var micGlyph: CGFloat { compact ? 32 : 38 }
    var dockHeight: CGFloat { compact ? 140 : 168 }
    var meterRowHeight: CGFloat { 56 }
    var actionHeight: CGFloat { 64 }
    var cancelWidth: CGFloat { 120 }
    var codeCellHeight: CGFloat { compact ? 50 : 58 }
    var scanTileHeight: CGFloat { compact ? 180 : 250 }
    var recentRows: Int { compact ? 2 : 3 }
    var receiptTextMaxHeight: CGFloat { compact ? 162 : 216 }

    static func resolve(_ size: CGSize) -> LLMetrics {
        LLMetrics(compact: size.width <= 320 || size.height < 700)
    }
}

private struct LLMetricsKey: EnvironmentKey {
    static let defaultValue = LLMetrics()
}

extension EnvironmentValues {
    var llMetrics: LLMetrics {
        get { self[LLMetricsKey.self] }
        set { self[LLMetricsKey.self] = newValue }
    }
}
