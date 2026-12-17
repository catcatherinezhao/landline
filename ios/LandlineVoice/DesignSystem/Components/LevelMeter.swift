import SwiftUI

/// Input level history. One bar per 12 Hz sample, newest on the right.
/// Bars are 3 wide with a 3 gap, 4 to 36 high. Opacity goes from 1.0 (newest) to 0.22 (oldest).
struct LevelMeter: View {
    let levels: [Float]

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var lastSample = Date.distantPast

    private static let barWidth: CGFloat = 3
    private static let pitch: CGFloat = 6

    var body: some View {
        TimelineView(.animation(minimumInterval: 1.0 / 60.0, paused: levels.isEmpty)) { timeline in
            Canvas { context, size in
                let capacity = max(1, Int(size.width / Self.pitch))
                let visible = Array(levels.suffix(capacity + 1))
                guard !visible.isEmpty else { return }
                // The newest bar grows and the row moves one step in 0.08 s (`LLMotion.level`).
                let elapsed = timeline.date.timeIntervalSince(lastSample)
                let t = reduceMotion ? 1 : CGFloat(max(0, min(1, elapsed / 0.08)))
                let shift = (1 - t) * Self.pitch
                for (index, level) in visible.enumerated() {
                    let fromRight = visible.count - 1 - index
                    var height = 4 + 32 * CGFloat(pow(Double(max(0, min(1, level))), 0.6))
                    if fromRight == 0 { height = 4 + (height - 4) * t }
                    let x = size.width - Self.barWidth - CGFloat(fromRight) * Self.pitch + shift
                    guard x > -Self.barWidth else { continue }
                    let age = CGFloat(fromRight) / CGFloat(max(1, capacity - 1))
                    let rect = CGRect(x: x, y: (size.height - height) / 2, width: Self.barWidth, height: height)
                    context.opacity = 1.0 - 0.78 * min(1, age)
                    context.fill(Path(roundedRect: rect, cornerRadius: 1.5), with: .color(LLColor.ink))
                }
            }
        }
        .frame(height: 36)
        .clipped()
        .onChange(of: levels.count) { _, _ in lastSample = Date() }
        .accessibilityHidden(true)
    }
}
