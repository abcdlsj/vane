import AppIntents
import SwiftUI
import WidgetKit

@available(iOS 18.0, *)
struct VaneControlToggle: ControlWidget {
    static let kind: String = "com.abcdlsj.vane.control-toggle"

    var body: some ControlWidgetConfiguration {
        StaticControlConfiguration(kind: Self.kind, provider: VaneControlValueProvider()) { value in
            ControlWidgetToggle(
                "Vane",
                isOn: value.isConnected,
                action: SetVaneConnectionIntent()
            ) { isOn in
                Label(
                    isOn ? value.activeExitTag : "Standby",
                    systemImage: "dot.radiowaves.left.and.right"
                )
            }
        }
        .displayName("Vane Routing")
        .description("Toggle Vane VPN directly from Control Center.")
    }
}

@available(iOS 18.0, *)
struct VaneControlValueProvider: ControlValueProvider {
    struct Value {
        let isConnected: Bool
        let activeExitTag: String
    }

    var previewValue: Value {
        Value(isConnected: true, activeExitTag: "tw-vless")
    }

    func currentValue() async throws -> Value {
        let snap = AppGroupStore.loadWidgetState()
        return Value(isConnected: snap.isConnected, activeExitTag: snap.activeExitTag)
    }
}
