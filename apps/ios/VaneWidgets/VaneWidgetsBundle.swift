import SwiftUI
import WidgetKit

@main
struct VaneWidgetsBundle: WidgetBundle {
    var body: some Widget {
        VaneStatusWidget()
        if #available(iOS 18.0, *) {
            VaneControlToggle()
        }
    }
}
