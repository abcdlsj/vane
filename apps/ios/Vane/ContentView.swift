import SwiftUI

struct ContentView: View {
    @Environment(\.scenePhase) private var scenePhase
    @Bindable var controller: TunnelController
    @Bindable var account: AccountSyncClient

    var body: some View {
        TabView(selection: $controller.selectedTab) {
            ConsoleView(controller: controller)
                .tabItem {
                    Label(VaneTab.console.title, systemImage: VaneTab.console.symbol)
                }
                .tag(VaneTab.console)

            NodesView(controller: controller)
                .tabItem {
                    Label(VaneTab.nodes.title, systemImage: VaneTab.nodes.symbol)
                }
                .tag(VaneTab.nodes)

            ActivityView(controller: controller)
                .tabItem {
                    Label(VaneTab.activity.title, systemImage: VaneTab.activity.symbol)
                }
                .tag(VaneTab.activity)

            ConfigView(controller: controller, account: account)
                .tabItem {
                    Label(VaneTab.config.title, systemImage: VaneTab.config.symbol)
                }
                .tag(VaneTab.config)
        }
        .tint(VanePalette.fg)
        .preferredColorScheme(controller.preferredColorScheme)
        .onChange(of: scenePhase) { _, newPhase in
            controller.handleScenePhase(newPhase)
        }
    }
}
