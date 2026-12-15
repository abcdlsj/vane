import SwiftUI

struct ConsoleView: View {
    @Bindable var controller: TunnelController
    @State private var showExplainSheet = false

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    headerBar
                    heroConsoleCard
                    if let ts = controller.config.tailscale, ts.enabled {
                        tailscaleMeshCard(ts)
                    }
                    routingModeControl
                    activeGroupsSection
                    quickActionsRow

                    if let err = controller.statusMessage {
                        HStack(spacing: 8) {
                            Image(systemName: "exclamationmark.triangle.fill")
                                .font(.system(size: 13))
                                .foregroundStyle(VanePalette.err)
                            Text(err)
                                .font(.system(size: 13))
                                .foregroundStyle(VanePalette.err)
                            Spacer()
                        }
                        .padding(12)
                        .background(VanePalette.errSoft, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                    }
                }
                .padding(.horizontal, 20)
                .padding(.top, 12)
                .padding(.bottom, 28)
            }
            .background(VanePalette.bgCanvas)
            .toolbar(.hidden, for: .navigationBar)
            .sheet(isPresented: $showExplainSheet) {
                ExplainSheetView(controller: controller)
            }
        }
    }

    // MARK: - Top Header

    private var headerBar: some View {
        HStack(alignment: .center) {
            HStack(spacing: 9) {
                Circle()
                    .fill(controller.isConnected ? VanePalette.ok : VanePalette.fg3.opacity(0.45))
                    .frame(width: 8, height: 8)
                    Text("Vane")
                        .font(.system(size: 20, weight: .semibold))
                        .tracking(-0.4)
                        .foregroundStyle(VanePalette.fg)

                    if controller.config.tailscale?.enabled == true {
                        HStack(spacing: 4) {
                            TailscaleDotsGlyph(size: 10)
                                .foregroundStyle(VanePalette.ts)
                            Text("TSNET")
                                .font(.system(size: 9.5, weight: .bold, design: .monospaced))
                                .foregroundStyle(VanePalette.ts)
                        }
                        .padding(.horizontal, 7)
                        .padding(.vertical, 3)
                        .background(VanePalette.tsSoft, in: Capsule())
                        .overlay(Capsule().stroke(VanePalette.tsBorder, lineWidth: 1))
                    }
                }

            Spacer()

            Menu {
                ForEach(controller.config.scenes) { scene in
                    Button {
                        controller.setScene(scene.id)
                    } label: {
                        HStack {
                            Text(scene.name)
                            if scene.id == controller.activeSceneID {
                                Image(systemName: "checkmark")
                            }
                        }
                    }
                }
            } label: {
                HStack(spacing: 5) {
                    Text(controller.activeSceneName)
                        .font(.system(size: 12, weight: .medium))
                        .foregroundStyle(VanePalette.fg2)
                    Image(systemName: "chevron.down")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(VanePalette.fg3)
                }
                .padding(.horizontal, 11)
                .padding(.vertical, 6)
                .background(VanePalette.bgSubtle, in: Capsule())
                .overlay(Capsule().stroke(VanePalette.line, lineWidth: 1))
            }
        }
    }

    // MARK: - Hero Card (Swiss-Editorial Focal Point)

    private var heroConsoleCard: some View {
        VStack(alignment: .leading, spacing: 18) {
            HStack(alignment: .top) {
                VStack(alignment: .leading, spacing: 6) {
                    HStack(spacing: 6) {
                        Text(controller.isConnected ? "CONNECTED" : "STANDBY")
                            .font(.system(size: 11, weight: .semibold))
                            .tracking(1.0)
                            .foregroundStyle(controller.isConnected ? VanePalette.ok : VanePalette.fg3)

                        if controller.isConnected {
                            Text("·")
                                .foregroundStyle(VanePalette.fg3)
                            Text(VaneFormat.uptime(controller.connectedSeconds))
                                .font(.system(size: 11, weight: .medium, design: .monospaced))
                                .monospacedDigit()
                                .foregroundStyle(VanePalette.fg2)
                        }
                    }

                    // Oversized light-weight tabular RTT numeral (Desktop Popover DNA)
                    HStack(alignment: .firstTextBaseline, spacing: 4) {
                        if controller.isConnected, let rtt = controller.activeExitRTT {
                            Text("\(rtt)")
                                .font(.system(size: 56, weight: .light))
                                .monospacedDigit()
                                .tracking(-2.4)
                                .foregroundStyle(VanePalette.fg)
                            Text("ms")
                                .font(.system(size: 16, weight: .regular, design: .monospaced))
                                .foregroundStyle(VanePalette.fg2)
                        } else {
                            Text("OFF")
                                .font(.system(size: 52, weight: .light))
                                .tracking(-1.8)
                                .foregroundStyle(VanePalette.fg3)
                        }
                    }

                    HStack(spacing: 6) {
                        Text(controller.activeExitTag)
                            .font(.system(size: 13, weight: .medium, design: .monospaced))
                            .foregroundStyle(VanePalette.fg)
                        if let node = controller.activeExitNode {
                            Text("·")
                                .foregroundStyle(VanePalette.fg3)
                            Text("\(node.protocolBadge) · \(node.region)")
                                .font(.system(size: 12, weight: .medium, design: .monospaced))
                                .foregroundStyle(VanePalette.fg2)
                        }
                    }
                }

                Spacer()

                // Monochrome tactile Power button
                Button {
                    controller.toggleConnection()
                } label: {
                    ZStack {
                        Circle()
                            .fill(controller.isConnected ? VanePalette.okSoft : VanePalette.fg)
                            .frame(width: 58, height: 58)
                            .overlay(
                                Circle()
                                    .stroke(controller.isConnected ? VanePalette.ok : Color.clear, lineWidth: 1.5)
                            )

                        if controller.isTransitioning {
                            ProgressView()
                                .tint(controller.isConnected ? VanePalette.ok : VanePalette.bgCanvas)
                        } else {
                            Image(systemName: "power")
                                .font(.system(size: 22, weight: .medium))
                                .foregroundStyle(controller.isConnected ? VanePalette.ok : VanePalette.bgCanvas)
                        }
                    }
                }
                .buttonStyle(.plain)
                .accessibilityLabel(controller.isConnected ? "Disconnect Vane" : "Connect Vane")
            }

            // Traffic Sparkline + Live Up/Down Mono Readout
            VStack(spacing: 10) {
                SparklineView(points: controller.trafficSeries, active: controller.isConnected)
                    .frame(height: 36)

                HStack {
                    HStack(spacing: 14) {
                        Label {
                            Text(VaneFormat.speed(controller.currentDownBps))
                                .font(.system(size: 12, weight: .medium, design: .monospaced))
                                .monospacedDigit()
                                .foregroundStyle(VanePalette.fg)
                        } icon: {
                            Image(systemName: "arrow.down")
                                .font(.system(size: 10, weight: .semibold))
                                .foregroundStyle(controller.isConnected ? VanePalette.ok : VanePalette.fg3)
                        }

                        Label {
                            Text(VaneFormat.speed(controller.currentUpBps))
                                .font(.system(size: 12, weight: .medium, design: .monospaced))
                                .monospacedDigit()
                                .foregroundStyle(VanePalette.fg2)
                        } icon: {
                            Image(systemName: "arrow.up")
                                .font(.system(size: 10, weight: .semibold))
                                .foregroundStyle(VanePalette.fg3)
                        }
                    }

                    Spacer()

                    Text("TUN 198.19/16")
                        .font(.system(size: 11, design: .monospaced))
                        .foregroundStyle(VanePalette.fg3)
                }
            }
        }
        .padding(20)
        .background(VanePalette.bgSidebar, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 20, style: .continuous)
                .stroke(VanePalette.line, lineWidth: 1)
        )
    }

    // MARK: - Special Embedded Tailscale Mesh Card

    private func tailscaleMeshCard(_ ts: VaneTailscaleConfig) -> some View {
        HStack(spacing: 12) {
            ZStack {
                RoundedRectangle(cornerRadius: 10, style: .continuous)
                    .fill(VanePalette.tsSoft)
                    .frame(width: 38, height: 38)
                    .overlay(
                        RoundedRectangle(cornerRadius: 10, style: .continuous)
                            .stroke(VanePalette.tsBorder, lineWidth: 1)
                    )
                TailscaleDotsGlyph(size: 16)
                    .foregroundStyle(VanePalette.ts)
            }

            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text("Tailscale Mesh")
                        .font(.system(size: 14, weight: .semibold))
                        .foregroundStyle(VanePalette.fg)
                    Text(ts.hostname.isEmpty ? "vane-ios" : ts.hostname)
                        .font(.system(size: 11, weight: .medium, design: .monospaced))
                        .foregroundStyle(VanePalette.ts)
                }
                Text(
                    ts.exitNode.isEmpty
                        ? "100.64.0.0/10 · *.ts.net MagicDNS"
                        : "Exit: \(ts.exitNode) · *.ts.net MagicDNS"
                )
                .font(.system(size: 11, design: .monospaced))
                .foregroundStyle(VanePalette.fg2)
                .lineLimit(1)
            }

            Spacer()

            HStack(spacing: 5) {
                Circle()
                    .fill(controller.isConnected ? VanePalette.ok : VanePalette.ts)
                    .frame(width: 6, height: 6)
                Text(controller.isConnected ? "ACTIVE" : "READY")
                    .font(.system(size: 10, weight: .bold, design: .monospaced))
                    .foregroundStyle(VanePalette.ts)
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 4)
            .background(VanePalette.bgCard, in: Capsule())
            .overlay(Capsule().stroke(VanePalette.tsBorder, lineWidth: 1))
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .background(VanePalette.tsSoft, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .stroke(VanePalette.tsBorder, lineWidth: 1)
        )
    }

    // MARK: - Routing Mode Segmented Bar

    private var routingModeControl: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("ROUTING MODE")
                .font(.system(size: 11, weight: .semibold))
                .tracking(0.8)
                .foregroundStyle(VanePalette.fg3)

            HStack(spacing: 4) {
                ForEach(RoutingMode.allCases) { mode in
                    let isSelected = controller.routingMode == mode
                    Button {
                        controller.setRoutingMode(mode)
                    } label: {
                        Text(mode.label)
                            .font(.system(size: 13, weight: isSelected ? .semibold : .medium))
                            .foregroundStyle(isSelected ? VanePalette.fg : VanePalette.fg2)
                            .frame(maxWidth: .infinity)
                            .padding(.vertical, 9)
                            .background(
                                isSelected ? VanePalette.bgCard : Color.clear,
                                in: RoundedRectangle(cornerRadius: 10, style: .continuous)
                            )
                            .overlay(
                                RoundedRectangle(cornerRadius: 10, style: .continuous)
                                    .stroke(isSelected ? VanePalette.lineStrong : Color.clear, lineWidth: 1)
                            )
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(4)
            .background(VanePalette.bgSubtle, in: RoundedRectangle(cornerRadius: 13, style: .continuous))
        }
    }

    // MARK: - Active Groups Strip

    private var activeGroupsSection: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text("POLICY GROUPS")
                    .font(.system(size: 11, weight: .semibold))
                    .tracking(0.8)
                    .foregroundStyle(VanePalette.fg3)
                Spacer()
                Button("All Nodes") {
                    controller.selectedTab = .nodes
                }
                .font(.system(size: 12, weight: .medium))
                .foregroundStyle(VanePalette.fg2)
            }

            VStack(spacing: 8) {
                ForEach(controller.config.groups) { group in
                    let selected = controller.selectedNodes[group.tag] ?? group.defaultOutbound
                    let rtt = controller.nodeRTTs[selected]
                    let isAI = group.tag.uppercased() == "AI"

                    Button {
                        controller.selectedTab = .nodes
                    } label: {
                        HStack(spacing: 12) {
                            RoundedRectangle(cornerRadius: 3)
                                .fill(isAI ? VanePalette.ai : VanePalette.fg)
                                .frame(width: 3, height: 28)

                            VStack(alignment: .leading, spacing: 2) {
                                HStack(spacing: 6) {
                                    Text(group.tag)
                                        .font(.system(size: 13, weight: .semibold))
                                        .foregroundStyle(isAI ? VanePalette.ai : VanePalette.fg)
                                    Text(group.type)
                                        .font(.system(size: 11, design: .monospaced))
                                        .foregroundStyle(VanePalette.fg3)
                                }
                                Text(selected)
                                    .font(.system(size: 13, weight: .medium, design: .monospaced))
                                    .foregroundStyle(VanePalette.fg2)
                            }

                            Spacer()

                            if let rtt {
                                HStack(spacing: 5) {
                                    Circle()
                                        .fill(VanePalette.rttColor(rtt))
                                        .frame(width: 6, height: 6)
                                    Text("\(rtt) ms")
                                        .font(.system(size: 12, weight: .medium, design: .monospaced))
                                        .monospacedDigit()
                                        .foregroundStyle(VanePalette.fg)
                                }
                            }

                            Image(systemName: "chevron.right")
                                .font(.system(size: 11, weight: .semibold))
                                .foregroundStyle(VanePalette.fg3)
                        }
                        .padding(.horizontal, 14)
                        .padding(.vertical, 12)
                        .background(VanePalette.bgCard, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                        .overlay(
                            RoundedRectangle(cornerRadius: 14, style: .continuous)
                                .stroke(VanePalette.line, lineWidth: 1)
                        )
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }

    // MARK: - Quick Actions

    private var quickActionsRow: some View {
        HStack(spacing: 10) {
            Button {
                controller.runBenchmark()
            } label: {
                HStack(spacing: 8) {
                    if controller.isProbing {
                        ProgressView()
                            .scaleEffect(0.75)
                            .tint(VanePalette.fg)
                    } else {
                        Image(systemName: "bolt.horizontal")
                            .font(.system(size: 14, weight: .medium))
                    }
                    Text(controller.isProbing ? "Probing…" : "Benchmark")
                        .font(.system(size: 13, weight: .medium))
                }
                .foregroundStyle(VanePalette.fg)
                .frame(maxWidth: .infinity)
                .padding(.vertical, 12)
                .background(VanePalette.bgSubtle, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: 12, style: .continuous)
                        .stroke(VanePalette.line, lineWidth: 1)
                )
            }
            .buttonStyle(.plain)

            Button {
                showExplainSheet = true
            } label: {
                HStack(spacing: 8) {
                    Image(systemName: "point.topleft.down.to.point.bottomright.curvepath")
                        .font(.system(size: 14, weight: .medium))
                    Text("Explain Route")
                        .font(.system(size: 13, weight: .medium))
                }
                .foregroundStyle(VanePalette.fg)
                .frame(maxWidth: .infinity)
                .padding(.vertical, 12)
                .background(VanePalette.bgSubtle, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: 12, style: .continuous)
                        .stroke(VanePalette.line, lineWidth: 1)
                )
            }
            .buttonStyle(.plain)
        }
    }
}
