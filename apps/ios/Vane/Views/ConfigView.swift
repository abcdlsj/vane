import SwiftUI
import UIKit

struct ConfigView: View {
    @Bindable var controller: TunnelController
    @Bindable var account: AccountSyncClient
    @State private var showImportSheet = false
    @State private var showCompiledJSON = false
    @State private var importURL = ""
    @State private var importYAML = ""
    @State private var importProfileName = ""
    @State private var importError: String?
    @State private var isImporting = false
    @State private var newSSID = ""
    @State private var tsHostname = ""
    @State private var tsAuthKey = ""
    @State private var tsExitNode = ""
    @State private var tsControlURL = ""
    @State private var tsAcceptRoutes = true
    @State private var tsExpanded = false

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    // Header
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text("Config")
                                .font(.system(size: 24, weight: .semibold))
                                .tracking(-0.5)
                                .foregroundStyle(VanePalette.fg)
                            Text("Declarative Vane schema → sing-box 1.11+")
                                .font(.system(size: 12))
                                .foregroundStyle(VanePalette.fg3)
                        }
                        Spacer()
                        Button {
                            showImportSheet = true
                        } label: {
                            HStack(spacing: 5) {
                                Image(systemName: "plus")
                                    .font(.system(size: 12, weight: .semibold))
                                Text("Import")
                                    .font(.system(size: 12, weight: .semibold))
                            }
                            .foregroundStyle(VanePalette.bgCanvas)
                            .padding(.horizontal, 12)
                            .padding(.vertical, 7)
                            .background(VanePalette.fg, in: Capsule())
                        }
                        .buttonStyle(.plain)
                    }

                    // Active Profile Card
                    VStack(alignment: .leading, spacing: 12) {
                        HStack {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(controller.config.profileName)
                                    .font(.system(size: 16, weight: .semibold))
                                    .foregroundStyle(VanePalette.fg)
                                Text("\(controller.config.nodes.count) nodes · \(controller.config.groups.count) groups · \(controller.config.rules.count) rules")
                                    .font(.system(size: 12, design: .monospaced))
                                    .foregroundStyle(VanePalette.fg2)
                            }
                            Spacer()
                            Text(controller.compileResult.valid ? "VALID" : "ERROR")
                                .font(.system(size: 10, weight: .bold, design: .monospaced))
                                .foregroundStyle(controller.compileResult.valid ? VanePalette.ok : VanePalette.err)
                                .padding(.horizontal, 8)
                                .padding(.vertical, 4)
                                .background(
                                    controller.compileResult.valid ? VanePalette.okSoft : VanePalette.errSoft,
                                    in: RoundedRectangle(cornerRadius: 6, style: .continuous)
                                )
                        }

                        HStack(spacing: 10) {
                            Button {
                                showCompiledJSON = true
                            } label: {
                                HStack(spacing: 6) {
                                    Image(systemName: "doc.text.magnifyingglass")
                                        .font(.system(size: 12))
                                    Text("Inspect sing-box.json")
                                        .font(.system(size: 12, weight: .medium))
                                }
                                .foregroundStyle(VanePalette.fg)
                                .padding(.horizontal, 12)
                                .padding(.vertical, 8)
                                .background(VanePalette.bgCard, in: RoundedRectangle(cornerRadius: 9, style: .continuous))
                                .overlay(
                                    RoundedRectangle(cornerRadius: 9, style: .continuous)
                                        .stroke(VanePalette.line, lineWidth: 1)
                                )
                            }
                            .buttonStyle(.plain)

                            Button {
                                controller.resetToStarterConfig()
                            } label: {
                                Text("Reset Default")
                                    .font(.system(size: 12, weight: .medium))
                                    .foregroundStyle(VanePalette.fg2)
                                    .padding(.horizontal, 12)
                                    .padding(.vertical, 8)
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    .padding(16)
                    .background(VanePalette.bgSidebar, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
                    .overlay(
                        RoundedRectangle(cornerRadius: 16, style: .continuous)
                            .stroke(VanePalette.line, lineWidth: 1)
                    )

                    // Embedded Tailscale Mesh Section (coexists with single iOS VPN slot)
                    VStack(alignment: .leading, spacing: 10) {
                        HStack {
                            HStack(spacing: 6) {
                                TailscaleDotsGlyph(size: 11)
                                    .foregroundStyle(VanePalette.ts)
                                Text("EMBEDDED TAILSCALE")
                                    .font(.system(size: 11, weight: .semibold))
                                    .tracking(0.8)
                                    .foregroundStyle(VanePalette.ts)
                            }
                            Spacer()
                            if controller.config.tailscale?.enabled == true {
                                Text("TSNET")
                                    .font(.system(size: 10, weight: .bold, design: .monospaced))
                                    .foregroundStyle(VanePalette.ts)
                                    .padding(.horizontal, 7)
                                    .padding(.vertical, 3)
                                    .background(VanePalette.tsSoft, in: Capsule())
                            }
                        }

                        VStack(spacing: 0) {
                            Toggle(isOn: Binding(
                                get: { controller.config.tailscale?.enabled ?? false },
                                set: { enabled in
                                    var next = controller.config.tailscale ?? VaneTailscaleConfig()
                                    next.enabled = enabled
                                    if !tsHostname.isEmpty { next.hostname = tsHostname }
                                    if !tsAuthKey.isEmpty { next.authKey = tsAuthKey }
                                    next.exitNode = tsExitNode
                                    next.controlURL = tsControlURL
                                    next.acceptRoutes = tsAcceptRoutes
                                    controller.updateTailscale(next)
                                    if enabled { tsExpanded = true }
                                }
                            )) {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text("Tailscale Mesh (tsnet)")
                                        .font(.system(size: 14, weight: .medium))
                                        .foregroundStyle(VanePalette.fg)
                                    Text("Use proxy + Tailscale in one iOS VPN tunnel")
                                        .font(.system(size: 11))
                                        .foregroundStyle(VanePalette.fg3)
                                }
                            }
                            .tint(VanePalette.ts)
                            .padding(.horizontal, 14)
                            .padding(.vertical, 12)

                            if tsExpanded || (controller.config.tailscale?.enabled ?? false) {
                                Divider().overlay(VanePalette.line).padding(.leading, 14)

                                VStack(alignment: .leading, spacing: 10) {
                                    TextField("Hostname (e.g. vane-iphone)", text: $tsHostname)
                                        .font(.system(size: 13, design: .monospaced))
                                        .textInputAutocapitalization(.never)
                                        .autocorrectionDisabled()
                                        .padding(10)
                                        .background(VanePalette.bgCanvas, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                                        .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).stroke(VanePalette.line, lineWidth: 1))

                                    SecureField("Auth Key (tskey-auth-…)", text: $tsAuthKey)
                                        .font(.system(size: 13, design: .monospaced))
                                        .textInputAutocapitalization(.never)
                                        .autocorrectionDisabled()
                                        .padding(10)
                                        .background(VanePalette.bgCanvas, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                                        .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).stroke(VanePalette.line, lineWidth: 1))

                                    TextField("Exit Node (optional)", text: $tsExitNode)
                                        .font(.system(size: 13, design: .monospaced))
                                        .textInputAutocapitalization(.never)
                                        .autocorrectionDisabled()
                                        .padding(10)
                                        .background(VanePalette.bgCanvas, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                                        .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).stroke(VanePalette.line, lineWidth: 1))

                                    TextField("Control URL (optional Headscale)", text: $tsControlURL)
                                        .font(.system(size: 13, design: .monospaced))
                                        .textInputAutocapitalization(.never)
                                        .autocorrectionDisabled()
                                        .padding(10)
                                        .background(VanePalette.bgCanvas, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                                        .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).stroke(VanePalette.line, lineWidth: 1))

                                    HStack {
                                        Toggle("Accept subnet routes", isOn: $tsAcceptRoutes)
                                            .font(.system(size: 13))
                                            .tint(VanePalette.ts)
                                    }

                                    Button {
                                        var next = controller.config.tailscale ?? VaneTailscaleConfig()
                                        next.enabled = true
                                        next.hostname = tsHostname.trimmingCharacters(in: .whitespacesAndNewlines)
                                        let ak = tsAuthKey.trimmingCharacters(in: .whitespacesAndNewlines)
                                        if !ak.isEmpty { next.authKey = ak }
                                        next.exitNode = tsExitNode.trimmingCharacters(in: .whitespacesAndNewlines)
                                        next.controlURL = tsControlURL.trimmingCharacters(in: .whitespacesAndNewlines)
                                        next.acceptRoutes = tsAcceptRoutes
                                        controller.updateTailscale(next)
                                    } label: {
                                        Text("Save & Apply Tailscale")
                                            .font(.system(size: 13, weight: .semibold))
                                            .foregroundStyle(.white)
                                            .frame(maxWidth: .infinity)
                                            .padding(.vertical, 9)
                                            .background(VanePalette.ts, in: RoundedRectangle(cornerRadius: 9, style: .continuous))
                                    }
                                    .buttonStyle(.plain)
                                }
                                .padding(14)
                            }
                        }
                        .background(VanePalette.bgSidebar, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
                        .overlay(
                            RoundedRectangle(cornerRadius: 16, style: .continuous)
                                .stroke(
                                    (controller.config.tailscale?.enabled ?? false) ? VanePalette.tsBorder : VanePalette.line,
                                    lineWidth: 1
                                )
                        )
                    }
                    .onAppear {
                        let ts = controller.config.tailscale ?? VaneTailscaleConfig()
                        tsHostname = ts.hostname
                        tsAuthKey = ts.authKey
                        tsExitNode = ts.exitNode
                        tsControlURL = ts.controlURL
                        tsAcceptRoutes = ts.acceptRoutes
                        tsExpanded = ts.enabled
                    }

                    // Battery & Power Section (Promoted above Doctor for quick access)
                    VStack(alignment: .leading, spacing: 10) {
                        HStack {
                            Text("BATTERY & POWER")
                                .font(.system(size: 11, weight: .semibold))
                                .tracking(0.8)
                                .foregroundStyle(VanePalette.fg3)
                            Spacer()
                            if controller.isSystemLowPowerMode {
                                Text("iOS LOW POWER")
                                    .font(.system(size: 10, weight: .semibold, design: .monospaced))
                                    .foregroundStyle(VanePalette.warn)
                            }
                        }

                        VStack(spacing: 0) {
                            HStack {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text("Power Profile")
                                        .font(.system(size: 14))
                                        .foregroundStyle(VanePalette.fg)
                                    Text(controller.powerProfile.summary)
                                        .font(.system(size: 11, design: .monospaced))
                                        .foregroundStyle(VanePalette.fg3)
                                }
                                Spacer()
                                Picker("Power Profile", selection: Binding(
                                    get: { controller.powerProfile },
                                    set: { controller.setPowerProfile($0) }
                                )) {
                                    ForEach(PowerProfile.allCases) { p in
                                        Text(p.label).tag(p)
                                    }
                                }
                                .pickerStyle(.segmented)
                                .frame(width: 172)
                            }
                            .padding(.horizontal, 14)
                            .padding(.vertical, 12)

                            Divider().overlay(VanePalette.line).padding(.leading, 14)

                            Toggle(isOn: $controller.onDemandEnabled) {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text("On-Demand VPN")
                                        .font(.system(size: 14))
                                        .foregroundStyle(VanePalette.fg)
                                    Text("Auto-disconnect on trusted Wi-Fi to save battery")
                                        .font(.system(size: 11))
                                        .foregroundStyle(VanePalette.fg3)
                                }
                            }
                            .tint(VanePalette.ok)
                            .padding(.horizontal, 14)
                            .padding(.vertical, 11)

                            Divider().overlay(VanePalette.line).padding(.leading, 14)

                            VStack(alignment: .leading, spacing: 8) {
                                Text("Trusted Wi-Fi (Bypass Tunnel)")
                                    .font(.system(size: 12, weight: .medium))
                                    .foregroundStyle(VanePalette.fg2)

                                HStack(spacing: 6) {
                                    ForEach(controller.trustedSSIDs, id: \.self) { ssid in
                                        HStack(spacing: 4) {
                                            Text(ssid)
                                                .font(.system(size: 11, weight: .medium, design: .monospaced))
                                                .foregroundStyle(VanePalette.fg)
                                            Button {
                                                controller.removeTrustedSSID(ssid)
                                            } label: {
                                                Image(systemName: "xmark")
                                                    .font(.system(size: 9, weight: .bold))
                                                    .foregroundStyle(VanePalette.fg3)
                                            }
                                            .buttonStyle(.plain)
                                        }
                                        .padding(.horizontal, 9)
                                        .padding(.vertical, 5)
                                        .background(VanePalette.bgSubtle, in: Capsule())
                                    }
                                    Spacer()
                                }
                            }
                            .padding(.horizontal, 14)
                            .padding(.vertical, 11)
                        }
                        .background(VanePalette.bgCard, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                        .overlay(
                            RoundedRectangle(cornerRadius: 14, style: .continuous)
                                .stroke(VanePalette.line, lineWidth: 1)
                        )
                    }

                    // Doctor Invariants
                    VStack(alignment: .leading, spacing: 10) {
                        Text("DOCTOR & INVARIANTS")
                            .font(.system(size: 11, weight: .semibold))
                            .tracking(0.8)
                            .foregroundStyle(VanePalette.fg3)

                        VStack(spacing: 0) {
                            ForEach(Array(controller.compileResult.invariants.enumerated()), id: \.element.id) { idx, check in
                                HStack(alignment: .top, spacing: 10) {
                                    Image(systemName: check.passed ? "checkmark.circle.fill" : "xmark.circle.fill")
                                        .font(.system(size: 14))
                                        .foregroundStyle(check.passed ? VanePalette.ok : VanePalette.err)
                                        .padding(.top, 1)

                                    VStack(alignment: .leading, spacing: 2) {
                                        Text(check.name)
                                            .font(.system(size: 12, weight: .semibold, design: .monospaced))
                                            .foregroundStyle(VanePalette.fg)
                                        Text(check.message)
                                            .font(.system(size: 12))
                                            .foregroundStyle(VanePalette.fg2)
                                    }
                                    Spacer()
                                }
                                .padding(.horizontal, 14)
                                .padding(.vertical, 11)

                                if idx < controller.compileResult.invariants.count - 1 {
                                    Divider().overlay(VanePalette.line).padding(.leading, 38)
                                }
                            }
                        }
                        .background(VanePalette.bgCard, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                        .overlay(
                            RoundedRectangle(cornerRadius: 14, style: .continuous)
                                .stroke(VanePalette.line, lineWidth: 1)
                        )
                    }

                    // Preferences
                    VStack(alignment: .leading, spacing: 10) {
                        Text("PREFERENCES")
                            .font(.system(size: 11, weight: .semibold))
                            .tracking(0.8)
                            .foregroundStyle(VanePalette.fg3)

                        VStack(spacing: 0) {
                            // Theme Picker
                            HStack {
                                Text("Appearance")
                                    .font(.system(size: 14))
                                    .foregroundStyle(VanePalette.fg)
                                Spacer()
                                Picker("Appearance", selection: Binding(
                                    get: { controller.themePreference },
                                    set: { controller.setTheme($0) }
                                )) {
                                    ForEach(VaneThemePreference.allCases) { pref in
                                        Text(pref.label).tag(pref)
                                    }
                                }
                                .pickerStyle(.segmented)
                                .frame(width: 196)
                            }
                            .padding(.horizontal, 14)
                            .padding(.vertical, 12)

                            Divider().overlay(VanePalette.line).padding(.leading, 14)

                            // Runtime Engine Info
                            HStack {
                                Text("PacketTunnel Core")
                                    .font(.system(size: 14))
                                    .foregroundStyle(VanePalette.fg)
                                Spacer()
                                Text(controller.libboxLinked ? "Libbox · 36 MiB cap" : "Standby (No Libbox)")
                                    .font(.system(size: 12, design: .monospaced))
                                    .foregroundStyle(VanePalette.fg2)
                            }
                            .padding(.horizontal, 14)
                            .padding(.vertical, 12)
                        }
                        .background(VanePalette.bgCard, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                        .overlay(
                            RoundedRectangle(cornerRadius: 14, style: .continuous)
                                .stroke(VanePalette.line, lineWidth: 1)
                        )
                    }

                    if account.configured {
                        AccountSyncSection(account: account)
                    } else {
                        AccountConnectFooter(account: account)
                    }
                }
                .padding(.horizontal, 20)
                .padding(.top, 12)
                .padding(.bottom, 40)
            }
            .background(VanePalette.bgCanvas)
            .toolbar(.hidden, for: .navigationBar)
            .sheet(isPresented: $showImportSheet) {
                importSheet
            }
            .sheet(isPresented: $showCompiledJSON) {
                compiledJSONSheet
            }
        }
    }

    // MARK: - Import Sheet

    private var importSheet: some View {
        NavigationStack {
            Form {
                Section("Profile Name") {
                    TextField("e.g. Personal Subscription", text: $importProfileName)
                }

                Section("Clash Subscription URL") {
                    TextField("https://example.com/sub.yaml", text: $importURL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .keyboardType(.URL)
                }

                Section("Or Paste Clash YAML") {
                    TextEditor(text: $importYAML)
                        .font(.system(size: 12, design: .monospaced))
                        .frame(minHeight: 140)
                    Button("Paste from Clipboard") {
                        if let text = UIPasteboard.general.string {
                            if text.hasPrefix("http://") || text.hasPrefix("https://") {
                                importURL = text
                            } else {
                                importYAML = text
                            }
                        }
                    }
                }

                if let importError {
                    Section {
                        Text(importError)
                            .font(.system(size: 13))
                            .foregroundStyle(VanePalette.err)
                    }
                }
            }
            .navigationTitle("Import Clash Profile")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button("Cancel") { showImportSheet = false }
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button(isImporting ? "Importing…" : "Import") {
                        performImport()
                    }
                    .disabled(isImporting || (importURL.isEmpty && importYAML.isEmpty))
                    .fontWeight(.semibold)
                }
            }
        }
    }

    private func performImport() {
        importError = nil
        isImporting = true
        let name = importProfileName.trimmingCharacters(in: .whitespacesAndNewlines)

        Task {
            do {
                if !importURL.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                    try await controller.importFromURL(importURL, name: name)
                } else {
                    try controller.importClashYAML(importYAML, name: name.isEmpty ? "Imported Clash" : name)
                }
                isImporting = false
                showImportSheet = false
            } catch {
                isImporting = false
                importError = error.localizedDescription
            }
        }
    }

    // MARK: - Compiled JSON Sheet

    private var compiledJSONSheet: some View {
        NavigationStack {
            ScrollView {
                Text(controller.compileResult.compiledJSON)
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundStyle(VanePalette.fg)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(16)
                    .textSelection(.enabled)
            }
            .background(VanePalette.bgCanvas)
            .navigationTitle("sing-box.json")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button("Copy") {
                        UIPasteboard.general.string = controller.compileResult.compiledJSON
                    }
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button("Done") { showCompiledJSON = false }
                        .fontWeight(.semibold)
                }
            }
        }
    }
}
