import SwiftUI

struct NodesView: View {
    @Bindable var controller: TunnelController
    @State private var selectedGroupTag: String = "PROXY"

    private var activeGroup: VaneGroup? {
        controller.config.groups.first(where: { $0.tag == selectedGroupTag })
            ?? controller.config.groups.first
    }

    private let columns = [
        GridItem(.flexible(), spacing: 10),
        GridItem(.flexible(), spacing: 10)
    ]

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    // Header
                    HStack(alignment: .center) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text("Nodes")
                                .font(.system(size: 24, weight: .semibold))
                                .tracking(-0.5)
                                .foregroundStyle(VanePalette.fg)
                            if let grp = activeGroup {
                                Text("\(grp.outbounds.count) outbounds · \(grp.type)")
                                    .font(.system(size: 12, design: .monospaced))
                                    .foregroundStyle(VanePalette.fg3)
                            }
                        }

                        Spacer()

                        Button {
                            controller.runBenchmark(forGroup: activeGroup?.tag)
                        } label: {
                            HStack(spacing: 6) {
                                if controller.isProbing {
                                    ProgressView()
                                        .scaleEffect(0.7)
                                        .tint(VanePalette.fg)
                                } else {
                                    Image(systemName: "arrow.clockwise")
                                        .font(.system(size: 12, weight: .semibold))
                                }
                                Text("Probe")
                                    .font(.system(size: 12, weight: .semibold))
                            }
                            .foregroundStyle(VanePalette.fg)
                            .padding(.horizontal, 12)
                            .padding(.vertical, 7)
                            .background(VanePalette.bgSubtle, in: Capsule())
                            .overlay(Capsule().stroke(VanePalette.line, lineWidth: 1))
                        }
                        .buttonStyle(.plain)
                    }

                    // Policy Group Picker
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 8) {
                            ForEach(controller.config.groups) { group in
                                let isCurrent = group.tag == activeGroup?.tag
                                let isAI = group.tag.uppercased() == "AI"
                                Button {
                                    selectedGroupTag = group.tag
                                } label: {
                                    HStack(spacing: 6) {
                                        if isAI {
                                            Circle()
                                                .fill(isCurrent ? VanePalette.bgCanvas : VanePalette.ai)
                                                .frame(width: 6, height: 6)
                                        }
                                        Text(group.tag)
                                            .font(.system(size: 13, weight: .semibold))
                                    }
                                    .foregroundStyle(isCurrent ? VanePalette.bgCanvas : VanePalette.fg2)
                                    .padding(.horizontal, 14)
                                    .padding(.vertical, 8)
                                    .background(
                                        isCurrent ? VanePalette.fg : VanePalette.bgSubtle,
                                        in: Capsule()
                                    )
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }

                    // 2-Column Node Latency Grid
                    if let grp = activeGroup {
                        let currentSelection = controller.selectedNodes[grp.tag] ?? grp.defaultOutbound

                        LazyVGrid(columns: columns, spacing: 10) {
                            ForEach(grp.outbounds, id: \.self) { tag in
                                let node = controller.config.nodes.first(where: { $0.tag == tag })
                                let rtt = tag == "DIRECT" ? 0 : controller.nodeRTTs[tag]
                                let isSelected = currentSelection == tag

                                Button {
                                    controller.selectNode(tag, inGroup: grp.tag)
                                } label: {
                                    VStack(alignment: .leading, spacing: 12) {
                                        HStack(alignment: .top) {
                                            Text(tag)
                                                .font(.system(size: 14, weight: .semibold, design: .monospaced))
                                                .foregroundStyle(VanePalette.fg)
                                                .lineLimit(1)
                                            Spacer(minLength: 4)
                                            if isSelected {
                                                Image(systemName: "checkmark.circle.fill")
                                                    .font(.system(size: 15))
                                                    .foregroundStyle(VanePalette.fg)
                                            }
                                        }

                                        HStack(alignment: .bottom) {
                                            Text(node.map { "\($0.protocolBadge) · \($0.region)" } ?? "LOCAL")
                                                .font(.system(size: 11, weight: .medium, design: .monospaced))
                                                .foregroundStyle(VanePalette.fg3)

                                            Spacer()

                                            if tag == "DIRECT" {
                                                Text("DIRECT")
                                                    .font(.system(size: 11, weight: .semibold, design: .monospaced))
                                                    .foregroundStyle(VanePalette.ok)
                                            } else if let rtt {
                                                HStack(spacing: 4) {
                                                    Circle()
                                                        .fill(VanePalette.rttColor(rtt))
                                                        .frame(width: 6, height: 6)
                                                    Text("\(rtt)ms")
                                                        .font(.system(size: 12, weight: .medium, design: .monospaced))
                                                        .monospacedDigit()
                                                        .foregroundStyle(VanePalette.fg)
                                                }
                                            } else {
                                                Text("—")
                                                    .font(.system(size: 12, design: .monospaced))
                                                    .foregroundStyle(VanePalette.fg3)
                                            }
                                        }
                                    }
                                    .padding(14)
                                    .frame(maxWidth: .infinity, alignment: .leading)
                                    .background(
                                        isSelected ? VanePalette.bgSidebar : VanePalette.bgCard,
                                        in: RoundedRectangle(cornerRadius: 14, style: .continuous)
                                    )
                                    .overlay(
                                        RoundedRectangle(cornerRadius: 14, style: .continuous)
                                            .stroke(isSelected ? VanePalette.fg : VanePalette.line, lineWidth: isSelected ? 1.5 : 1)
                                    )
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }
                }
                .padding(.horizontal, 20)
                .padding(.top, 12)
                .padding(.bottom, 28)
            }
            .background(VanePalette.bgCanvas)
            .toolbar(.hidden, for: .navigationBar)
            .onAppear {
                if let first = controller.config.groups.first?.tag,
                   !controller.config.groups.contains(where: { $0.tag == selectedGroupTag }) {
                    selectedGroupTag = first
                }
            }
        }
    }
}
