import SwiftUI
import UIKit

@objc(ShareViewController)
final class ShareViewController: UIViewController {
    private let model = ShareSheetModel()

    override func viewDidLoad() {
        super.viewDidLoad()

        let items = (extensionContext?.inputItems as? [NSExtensionItem]) ?? []
        model.start(extensionItems: items)

        let root = ShareSheetView(
            model: model,
            onCancel: { [weak self] in
                self?.finish(cancelled: true)
            },
            onDone: { [weak self] in
                self?.finish(cancelled: false)
            }
        )
        let host = UIHostingController(rootView: root)
        host.view.translatesAutoresizingMaskIntoConstraints = false
        host.view.backgroundColor = .clear

        addChild(host)
        view.addSubview(host.view)
        NSLayoutConstraint.activate([
            host.view.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            host.view.trailingAnchor.constraint(equalTo: view.trailingAnchor),
            host.view.topAnchor.constraint(equalTo: view.topAnchor),
            host.view.bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])
        host.didMove(toParent: self)
    }

    private func finish(cancelled: Bool) {
        model.cleanup()
        if cancelled {
            let err = NSError(domain: "app.landline.voice.share", code: 0, userInfo: [NSLocalizedDescriptionKey: "Cancelled"])
            extensionContext?.cancelRequest(withError: err)
        } else {
            extensionContext?.completeRequest(returningItems: nil)
        }
    }
}
