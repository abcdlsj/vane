import SwiftUI

struct ActivityView: View {
    @Bindable var controller: TunnelController
    @State private var searchText: String = ""
    @State private var filterBadge: String = "ALL"
    @State private var selectedDomainForExplain: String?

    private let filters = ["ALL", "AI", "PROXY", "DIRECT"]

    private var filteredConnections: [ConnectionEvent] {
        controller.connections.filter { conn in
            let badgeOK = filterBadge == "ALL" || conn.ruleBadge.uppercased() == filterBadge
            let q = searchText.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            let queryOK = q.isEmpty
                || conn.host.lowercased().contains(q)
                || conn.exitNode.lowercased().contains(q)
                || conn.matchedRule.lowercased().contains(q)
            return badgeOK && queryOK
        }
    }

    var body: some View {
        NavigationStack {
            VStack(spacing: 0) {
                VStack(alignment: .leading, spacing: 14) {
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text("Activity")
                                .font(.system(size: 24, weight: .semibold))
                                .tracking(-0.5)
                                .foregroundStyle(VanePalette.fg)
                            Text("\(filteredConnections.count) recent routes · tap any row to explain")
                                .font(.system(size: 12))
                                .foregroundStyle(VanePalette.fg3)
                        }
                        Spacer()
                    }

                    // Search field
                    HStack(spacing: 8) {
                        Image(systemName: "magnifyingglass")
                            .font(.system(size: 13))
                            .foregroundStyle(VanePalette.fg3)
                        TextField("Filter domain, rule, or exit…", text: $searchText)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .font(.system(size: 14))
                            .foregroundStyle(VanePalette.fg)
                        if !searchText.isEmpty {
                            Button {
                                searchText = ""
                            } label: {
                                Image(systemName: "xmark.circle.fill")
                                    .foregroundStyle(VanePalette.fg3)
                            }
                        }
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 10)
                    .background(VanePalette.bgSubtle, in: RoundedRectangle(cornerRadius: 11, style: .continuous))
                    .overlay(
                        RoundedRectangle(cornerRadius: 11, style: .continuous)
                            .stroke(VanePalette.line, lineWidth: 1)
                    )

                    // Filter chips
                    HStack(spacing: 8) {
                        ForEach(filters, id: \.self) { f in
                            let selected = filterBadge == f
                            Button {
                                filterBadge = f
                            } label: {
                                Text(f)
                                    .font(.system(size: 11, weight: .semibold, design: .monospaced))
                                    .foregroundStyle(selected ? VanePalette.bgCanvas : VanePalette.fg2)
                                    .padding(.horizontal, 11)
                                    .padding(.vertical, 6)
                                    .background(selected ? VanePalette.fg : VanePalette.bgSubtle, in: Capsule())
                            }
                            .buttonStyle(.plain)
                        }
                        Spacer()
                    }
                }
                .padding(.horizontal, 20)
                .padding(.top, 12)
                .padding(.bottom, 12)

                Divider().overlay(VanePalette.line)

                ScrollView {
                    LazyVStack(spacing: 0) {
                        ForEach(filteredConnections) { conn in
                            let badge = VanePalette.ruleBadgeColor(conn.ruleBadge)
                            Button {
                                selectedDomainForExplain = conn.host
                            } label: {
                                HStack(alignment: .center, spacing: 12) {
                                    VStack(alignment: .leading, spacing: 4) {
                                        HStack(spacing: 6) {
                                            Text(conn.host)
                                                .font(.system(size: 14, weight: .medium, design: .monospaced))
                                                .foregroundStyle(VanePalette.fg)
                                                .lineLimit(1)
                                            Text(":\(conn.port)")
                                                .font(.system(size: 11, design: .monospaced))
                                                .foregroundStyle(VanePalette.fg3)
                                        }

                                        HStack(spacing: 6) {
                                            Text(conn.ruleBadge)
                                                .font(.system(size: 10, weight: .semibold, design: .monospaced))
                                                .foregroundStyle(badge.fg)
                                                .padding(.horizontal, 6)
                                                .padding(.vertical, 2)
                                                .background(badge.bg, in: RoundedRectangle(cornerRadius: 5, style: .continuous))

                                            Text("→ \(conn.exitNode)")
                                                .font(.system(size: 11, design: .monospaced))
                                                .foregroundStyle(VanePalette.fg2)
                                                .lineLimit(1)
                                        }
                                    }

                                    Spacer()

                                    VStack(alignment: .trailing, spacing: 4) {
                                        Text(VaneFormat.bytes(conn.downBytes))
                                            .font(.system(size: 12, weight: .medium, design: .monospaced))
                                            .monospacedDigit()
                                            .foregroundStyle(VanePalette.fg)
                                        if let rtt = conn.rttMs {
                                            Text("\(rtt)ms")
                                                .font(.system(size: 11, design: .monospaced))
                                                .monospacedDigit()
                                                .foregroundStyle(VanePalette.fg3)
                                        }
                                    }
                                }
                                .padding(.horizontal, 20)
                                .padding(.vertical, 12)
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)

                            Divider()
                                .overlay(VanePalette.line)
                                .padding(.leading, 20)
                        }
                    }
                    .padding(.bottom, 24)
                }
            }
            .background(VanePalette.bgCanvas)
            .toolbar(.hidden, for: .navigationBar)
            .sheet(item: Binding(
                get: { selectedDomainForExplain.map { ExplainSelection(domain: $0) } },
                set: { selectedDomainForExplain = $0?.domain }
            )) { item in
                ExplainSheetView(controller: controller, initialDomain: item.domain)
            }
        }
    }
}

private struct ExplainSelection: Identifiable {
    let domain: String
    var id: String { domain }
}
