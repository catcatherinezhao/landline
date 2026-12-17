import UIKit

/// The one haptics service. Generators are prepared when Home appears so the touch-down tick has no delay.
@MainActor
final class Haptics {
    static let shared = Haptics()

    private let medium = UIImpactFeedbackGenerator(style: .medium)
    private let soft = UIImpactFeedbackGenerator(style: .soft)
    private let rigid = UIImpactFeedbackGenerator(style: .rigid)
    private let light = UIImpactFeedbackGenerator(style: .light)
    private let notify = UINotificationFeedbackGenerator()
    private let select = UISelectionFeedbackGenerator()

    private init() {}

    func prepare() {
        medium.prepare()
        soft.prepare()
        rigid.prepare()
    }

    func micDown() { medium.impactOccurred(intensity: 0.9); soft.prepare(); rigid.prepare() }
    func latched() { soft.impactOccurred(intensity: 0.6); rigid.prepare() }
    func route() { rigid.impactOccurred(); notify.prepare() }
    func routed() { notify.notificationOccurred(.success); medium.prepare() }
    func queued() { light.impactOccurred(); medium.prepare() }
    func failed() { notify.notificationOccurred(.error); medium.prepare() }
    func cancel() { light.impactOccurred(); medium.prepare() }
    func cancelZone() { select.selectionChanged() }
    func learned() { soft.impactOccurred() }
    func destructive() { notify.notificationOccurred(.warning) }
    func codeCell() { select.selectionChanged() }
}
