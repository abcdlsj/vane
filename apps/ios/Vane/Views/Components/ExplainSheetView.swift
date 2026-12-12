import SwiftUI

struct ExplainSheetView: View {
    @Environment(\.dismiss) private var dismiss
    let controller: TunnelController
    @State var query: String

    private let quickSamples = [
        "api.anthropic.com",
        "github.com",
        "taobao.com",
        "nas.local"
    ]

    init(controller: TunnelController, initialDomain: String = "api.anthropic.com") {
        self.controller = controller
        self._query = State(initialValue: initialDomain)
    }

    private var explanation: RouteExplanation? {
        let trimmed = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        return controller.explain(domain: trimmed)
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    // Input bar
                    HStack(spacing: 10) {
                        Image(systemName: "magnifyingglass")
                            .font(.system(size: 14, weight: .medium))
                            .foregroundStyle(VanePalette.fg3)
                        TextField("Domain or host (e.g. api.openai.com)", text: $query)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .font(.system(size: 15, design: .monospaced))
                            .foregroundStyle(VanePalette.fg)
                        if !query.isEmpty {
                            Button {
                                query = ""
                            } label: {
                                Image(systemName: "xmark.circle.fill")
                                    .foregroundStyle(VanePalette.fg3)
                            }
                        }
                    }
                    .padding(.horizontal, 14)
                    .padding(.vertical, 12)
                    .background(VanePalette.bgSubtle, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                    .overlay(
                        RoundedRectangle(cornerRadius: 12, style: .continuous)
                            .stroke(VanePalette.line, lineWidth: 1)
                    )

                    // Quick samples
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 8) {
                            ForEach(quickSamples, id: \.self) { sample in
                                Button {
                                    query = sample
                                } label: {
                                    Text(sample)
                                        .font(.system(size: 12, weight: .medium, design: .monospaced))
                                        .foregroundStyle(query == sample ? VanePalette.bgCanvas : VanePalette.fg2)
                                        .padding(.horizontal, 10)
                                        .padding(.vertical, 6)
                                        .background(
                                            query == sample ? VanePalette.fg : VanePalette.bgSubtle,
                                            in: Capsule()
                                        )
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }

                    if let exp = explanation {
                        let badgeStyle = VanePalette.ruleBadgeColor(exp.groupTag)

                        VStack(alignment: .leading, spacing: 0) {
                            HStack {
                                Text("DECISION")
                                    .font(.system(size: 11, weight: .semibold))
                                    .tracking(0.8)
                                    .foregroundStyle(VanePalette.fg3)
                                Spacer()
                                Text(exp.groupTag)
                                    .font(.system(size: 11, weight: .semibold, design: .monospaced))
                                    .foregroundStyle(badgeStyle.fg)
                                    .padding(.horizontal, 8)
                                    .padding(.vertical, 3)
                                    .background(badgeStyle.bg, in: RoundedRectangle(cornerRadius: 6, style: .continuous))
                            }
                            .padding(.bottom, 14)

                            explainRow(label: "Target", value: exp.domain, mono: true)
                            Divider().overlay(VanePalette.line)
                            explainRow(label: "Matched Rule", value: exp.matchedRule, mono: true)
                            Divider().overlay(VanePalette.line)
                            explainRow(label: "Exit Node", value: exp.exitNode, mono: true, highlight: exp.isDirect ? VanePalette.ok : VanePalette.fg)
                            Divider().overlay(VanePalette.line)
                            explainRow(label: "DNS Path", value: exp.dnsPath, mono: true)
                            Divider().overlay(VanePalette.line)
                            explainRow(label: "Reason", value: exp.ruleComment, mono: false)
                        }
                        .padding(16)
                        .background(VanePalette.bgCard, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
                        .overlay(
                            RoundedRectangle(cornerRadius: 16, style: .continuous)
                                .stroke(VanePalette.line, lineWidth: 1)
                        )
                    }
                }
                .padding(20)
            }
            .background(VanePalette.bgCanvas)
            .navigationTitle("Explain Route")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("Done") { dismiss() }
                        .fontWeight(.medium)
                        .foregroundStyle(VanePalette.fg)
                }
            }
        }
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
    }

    private func explainRow(label: String, value: String, mono: Bool, highlight: Color = VanePalette.fg) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 12) {
            Text(label)
                .font(.system(size: 13))
                .foregroundStyle(VanePalette.fg2)
                .frame(width: 96, alignment: .leading)
            Text(value)
                .font(mono ? .system(size: 13, weight: .medium, design: .monospaced) : .system(size: 13))
                .foregroundStyle(highlight)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.vertical, 10)
    }
}
