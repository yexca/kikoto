import UIKit
import Capacitor

class SceneDelegate: UIResponder, UIWindowSceneDelegate {
    var window: UIWindow?

    func scene(_ scene: UIScene, willConnectTo session: UISceneSession, options connectionOptions: UIScene.ConnectionOptions) {
        guard let windowScene = scene as? UIWindowScene else { return }

        window = UIWindow(windowScene: windowScene)
        window?.rootViewController = KikotoRootViewController()
        window?.makeKeyAndVisible()
        KikotoPrivacyShield.shared.attach(windowScene)

        SceneDelegateProxy.shared.scene(scene, willConnectTo: session, options: connectionOptions)
    }

    func sceneWillResignActive(_ scene: UIScene) {
        // Resigning active precedes the app switcher gesture and its snapshot.
        KikotoPrivacyShield.shared.setInactive(true)
    }

    func sceneDidBecomeActive(_ scene: UIScene) {
        KikotoPrivacyShield.shared.setInactive(false)
        KikotoOfflineStore.shared.resumePendingWork()
    }

    func scene(_ scene: UIScene, openURLContexts URLContexts: Set<UIOpenURLContext>) {
        SceneDelegateProxy.shared.scene(scene, openURLContexts: URLContexts)
    }

    func scene(_ scene: UIScene, continue userActivity: NSUserActivity) {
        SceneDelegateProxy.shared.scene(scene, continue: userActivity)
    }
}
