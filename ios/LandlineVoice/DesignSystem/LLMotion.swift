import SwiftUI

/// Motion tokens. With Reduce Motion, springs and moves become `fade`.
enum LLMotion {
    static let press = Animation.easeOut(duration: 0.12)
    static let dock = Animation.spring(response: 0.32, dampingFraction: 0.82)
    static let card = Animation.spring(response: 0.40, dampingFraction: 0.90)
    static let fade = Animation.easeInOut(duration: 0.20)
    static let type = Animation.easeInOut(duration: 0.25)
    static let chip = Animation.spring(response: 0.30, dampingFraction: 0.75)
    static let level = Animation.linear(duration: 0.08)

    static func resolve(_ animation: Animation, reduceMotion: Bool) -> Animation {
        reduceMotion ? fade : animation
    }
}

/// A repeating opacity pulse (lamp, recording dot). It stops with Reduce Motion.
struct Pulse: ViewModifier {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    let active: Bool
    let low: Double
    let period: Double
    @State private var dimmed = false

    func body(content: Content) -> some View {
        content
            .opacity(active && !reduceMotion && dimmed ? low : 1)
            .onAppear { start() }
            .onChange(of: active) { _, _ in start() }
    }

    private func start() {
        dimmed = false
        guard active, !reduceMotion else { return }
        withAnimation(.easeInOut(duration: period / 2).repeatForever(autoreverses: true)) { dimmed = true }
    }
}

extension View {
    func llPulse(active: Bool = true, low: Double, period: Double) -> some View {
        modifier(Pulse(active: active, low: low, period: period))
    }
}
