import AppIntents
import SwiftUI
import WidgetKit

struct VaneWidgetEntry: TimelineEntry {
    let date: Date
    let state: WidgetStateSnapshot
}

struct VaneTimelineProvider: TimelineProvider {
    func placeholder(in context: Context) -> VaneWidgetEntry {
        VaneWidgetEntry(date: Date(), state: .placeholder)
    }

    func getSnapshot(in context: Context, completion: @escaping (VaneWidgetEntry) -> Void) {
        completion(VaneWidgetEntry(date: Date(), state: AppGroupStore.loadWidgetState()))
    }

    func getTimeline(in context: Context, completion: @escaping (Timeline<VaneWidgetEntry>) -> Void) {
        let entry = VaneWidgetEntry(date: Date(), state: AppGroupStore.loadWidgetState())
        // Zero unnecessary background widget refreshes — refreshed on demand via WidgetCenter.reloadAllTimelines()
        completion(Timeline(entries: [entry], policy: .never))
    }
}

struct VaneStatusWidgetView: View {
    @Environment(\.widgetFamily) private var family
    let entry: VaneWidgetEntry

    private var state: WidgetStateSnapshot { entry.state }

    var body: some View {
        switch family {
        case .accessoryCircular:
            circularLockView
        case .accessoryRectangular:
            rectangularLockView
        case .accessoryInline:
            inlineLockView
        case .systemMedium:
            mediumHomeView
        default:
            smallHomeView
        }
    }

    // MARK: - Home Screen: Small

    private var smallHomeView: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                HStack(spacing: 5) {
                    Circle()
                        .fill(state.isConnected ? Color.green : Color.secondary.opacity(0.45))
                        .frame(width: 7, height: 7)
                    Text("Vane")
                        .font(.system(size: 13, weight: .semibold))
                }
                Spacer()
                Button(intent: ToggleVaneIntent()) {
                    Image(systemName: "power")
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(state.isConnected ? Color.green : Color.primary)
                        .frame(width: 28, height: 28)
                        .background(
                            (state.isConnected ? Color.green.opacity(0.14) : Color.primary.opacity(0.08)),
                            in: Circle()
                        )
                }
                .buttonStyle(.plain)
            }

            Spacer()

            HStack(alignment: .firstTextBaseline, spacing: 2) {
                if state.isConnected, let rtt = state.activeExitRTT {
                    Text("\(rtt)")
                        .font(.system(size: 36, weight: .light))
                        .monospacedDigit()
                        .tracking(-1.5)
                    Text("ms")
                        .font(.system(size: 12, design: .monospaced))
                        .foregroundStyle(.secondary)
                } else {
                    Text("OFF")
                        .font(.system(size: 32, weight: .light))
                        .tracking(-1.0)
                        .foregroundStyle(.secondary)
                }
            }

            Spacer(minLength: 4)

            HStack {
                Text(state.activeExitTag)
                    .font(.system(size: 11, weight: .medium, design: .monospaced))
                    .lineLimit(1)
                Spacer()
                Text(state.routingMode.label.uppercased())
                    .font(.system(size: 9, weight: .semibold, design: .monospaced))
                    .foregroundStyle(.secondary)
            }
        }
        .containerBackground(.background, for: .widget)
    }

    // MARK: - Home Screen: Medium

    private var mediumHomeView: some View {
        HStack(spacing: 14) {
            // Left: Focal RTT + Toggle
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: 6) {
                    Circle()
                        .fill(state.isConnected ? Color.green : Color.secondary.opacity(0.45))
                        .frame(width: 7, height: 7)
                    Text("Vane")
                        .font(.system(size: 14, weight: .semibold))
                    Spacer()
                }

                Spacer()

                HStack(alignment: .firstTextBaseline, spacing: 3) {
                    if state.isConnected, let rtt = state.activeExitRTT {
                        Text("\(rtt)")
                            .font(.system(size: 40, weight: .light))
                            .monospacedDigit()
                            .tracking(-1.8)
                        Text("ms")
                            .font(.system(size: 12, design: .monospaced))
                            .foregroundStyle(.secondary)
                    } else {
                        Text("OFF")
                            .font(.system(size: 36, weight: .light))
                            .foregroundStyle(.secondary)
                    }
                }

                Text("\(state.activeExitTag) · \(state.activeExitRegion)")
                    .font(.system(size: 11, weight: .medium, design: .monospaced))
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
            .frame(maxWidth: .infinity, alignment: .leading)

            // Right: Power + Interactive Routing Mode pills
            VStack(alignment: .trailing, spacing: 8) {
                Button(intent: ToggleVaneIntent()) {
                    HStack(spacing: 6) {
                        Image(systemName: "power")
                            .font(.system(size: 12, weight: .semibold))
                        Text(state.isConnected ? "Connected" : "Connect")
                            .font(.system(size: 12, weight: .semibold))
                    }
                    .foregroundStyle(state.isConnected ? Color.green : Color.primary)
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 8)
                    .background(
                        state.isConnected ? Color.green.opacity(0.14) : Color.primary.opacity(0.08),
                        in: RoundedRectangle(cornerRadius: 10, style: .continuous)
                    )
                }
                .buttonStyle(.plain)

                HStack(spacing: 4) {
                    modeButton("Rule", entity: .rule, active: state.routingMode == .rule)
                    modeButton("Global", entity: .global, active: state.routingMode == .global)
                    modeButton("Direct", entity: .direct, active: state.routingMode == .direct)
                }

                HStack(spacing: 6) {
                    Text("AI")
                        .font(.system(size: 10, weight: .bold, design: .monospaced))
                        .foregroundStyle(Color.blue)
                    Text(state.aiNode)
                        .font(.system(size: 11, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                    Spacer()
                }
            }
            .frame(maxWidth: .infinity)
        }
        .containerBackground(.background, for: .widget)
    }

    private func modeButton(_ title: String, entity: RoutingModeEntity, active: Bool) -> some View {
        Button(intent: SetRoutingModeIntent(mode: entity)) {
            Text(title)
                .font(.system(size: 10, weight: active ? .semibold : .medium))
                .foregroundStyle(active ? Color.primary : Color.secondary)
                .frame(maxWidth: .infinity)
                .padding(.vertical, 6)
                .background(
                    active ? Color.primary.opacity(0.12) : Color.primary.opacity(0.04),
                    in: RoundedRectangle(cornerRadius: 7, style: .continuous)
                )
        }
        .buttonStyle(.plain)
    }

    // MARK: - Lock Screen Widgets

    private var circularLockView: some View {
        ZStack {
            AccessoryWidgetBackground()
            VStack(spacing: 1) {
                Image(systemName: "dot.radiowaves.left.and.right")
                    .font(.system(size: 13, weight: .semibold))
                if state.isConnected, let rtt = state.activeExitRTT {
                    Text("\(rtt)ms")
                        .font(.system(size: 10, weight: .semibold, design: .monospaced))
                        .monospacedDigit()
                } else {
                    Text("OFF")
                        .font(.system(size: 10, weight: .semibold, design: .monospaced))
                }
            }
        }
        .containerBackground(.clear, for: .widget)
    }

    private var rectangularLockView: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 4) {
                Image(systemName: "dot.radiowaves.left.and.right")
                    .font(.system(size: 11, weight: .semibold))
                Text("Vane · \(state.isConnected ? state.routingMode.label : "Standby")")
                    .font(.system(size: 12, weight: .semibold))
            }
            if state.isConnected {
                let rttText = state.activeExitRTT.map { "\($0)ms" } ?? "—"
                Text("\(state.activeExitTag) · \(rttText)")
                    .font(.system(size: 12, design: .monospaced))
                    .foregroundStyle(.secondary)
            } else {
                Text("Tap to open console")
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .containerBackground(.clear, for: .widget)
    }

    @ViewBuilder
    private var inlineLockView: some View {
        if state.isConnected {
            let rttText = state.activeExitRTT.map { " \($0)ms" } ?? ""
            Text("Vane · \(state.activeExitTag)\(rttText)")
        } else {
            Text("Vane · Standby")
        }
    }
}

struct VaneStatusWidget: Widget {
    let kind: String = "com.abcdlsj.vane.status-widget"

    var body: some WidgetConfiguration {
        StaticConfiguration(kind: kind, provider: VaneTimelineProvider()) { entry in
            VaneStatusWidgetView(entry: entry)
        }
        .configurationDisplayName("Vane Console")
        .description("Live routing status, latency, and one-tap toggle.")
        .supportedFamilies([
            .systemSmall,
            .systemMedium,
            .accessoryCircular,
            .accessoryRectangular,
            .accessoryInline
        ])
    }
}
