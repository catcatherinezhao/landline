import UIKit

final class SceneDelegate: NSObject, UIWindowSceneDelegate {
    /// Cold launch from the quick action.
    func scene(_ scene: UIScene, willConnectTo session: UISceneSession, options connectionOptions: UIScene.ConnectionOptions) {
        if let item = connectionOptions.shortcutItem {
            AppRouter.shared.handle(shortcutType: item.type)
        }
    }

    /// Quick action while the app is in memory.
    func windowScene(_ windowScene: UIWindowScene, performActionFor shortcutItem: UIApplicationShortcutItem,
                     completionHandler: @escaping (Bool) -> Void) {
        AppRouter.shared.handle(shortcutType: shortcutItem.type)
        completionHandler(shortcutItem.type == AppRouter.listenShortcutType)
    }
}
