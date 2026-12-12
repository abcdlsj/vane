import SwiftUI

@main
struct VaneApp: App {
    @State private var controller = TunnelController()

    var body: some Scene {
        WindowGroup {
            ContentView(controller: controller)
        }
    }
}
