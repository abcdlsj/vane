import SwiftUI

@main
struct VaneApp: App {
    @State private var controller = TunnelController()
    @State private var account = AccountSyncClient()

    var body: some Scene {
        WindowGroup {
            ContentView(controller: controller, account: account)
                .task {
                    account.attach(controller: controller)
                }
                .onOpenURL { url in
                    _ = account.handleOpenURL(url)
                }
        }
    }
}
