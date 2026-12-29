import SwiftUI

struct AccountSyncSection: View {
    @Bindable var account: AccountSyncClient

    @State private var authMethod: AuthMethod = .browser
    @State private var email: String = ""
    @State private var recoveryKey: String = ""
    @State private var unlockKey: String = ""
    @State private var isBusy: Bool = false

    private enum AuthMethod: String, CaseIterable, Identifiable {
        case browser
        case device
        case recovery

        var id: String { rawValue }
        var label: String {
            switch self {
            case .browser: return "Browser"
            case .device: return "Device Code"
            case .recovery: return "Recovery Key"
            }
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text("ACCOUNT SYNC")
                    .font(.system(size: 11, weight: .semibold))
                    .tracking(0.8)
                    .foregroundStyle(VanePalette.fg3)

                Spacer()

                Text(account.serverURL.replacingOccurrences(of: "https://", with: "").replacingOccurrences(of: "http://", with: ""))
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundStyle(VanePalette.fg3)
                    .lineLimit(1)

                Button("Disconnect") {
                    Task {
                        isBusy = true
                        await account.disconnect()
                        isBusy = false
                    }
                }
                .font(.system(size: 11, weight: .medium))
                .foregroundStyle(VanePalette.fg2)
                .disabled(isBusy)
            }

            VStack(alignment: .leading, spacing: 12) {
                if !account.signedIn {
                    Picker("Method", selection: $authMethod) {
                        ForEach(AuthMethod.allCases) { m in
                            Text(m.label).tag(m)
                        }
                    }
                    .pickerStyle(.segmented)

                    switch authMethod {
                    case .browser:
                        Button {
                            Task {
                                isBusy = true
                                await account.signInWithBrowser()
                                isBusy = false
                            }
                        } label: {
                            Text(isBusy ? "Opening Browser…" : "Sign in with Browser")
                                .font(.system(size: 13, weight: .semibold))
                                .foregroundStyle(VanePalette.bgCanvas)
                                .frame(maxWidth: .infinity)
                                .padding(.vertical, 9)
                                .background(VanePalette.fg, in: RoundedRectangle(cornerRadius: 9, style: .continuous))
                        }
                        .buttonStyle(.plain)
                        .disabled(isBusy)

                    case .device:
                        if let pending = account.pendingDevice {
                            VStack(alignment: .leading, spacing: 6) {
                                Text("Approve at \(pending.verificationUri)")
                                    .font(.system(size: 11))
                                    .foregroundStyle(VanePalette.fg3)
                                    .textSelection(.enabled)
                                HStack {
                                    Text(pending.userCode)
                                        .font(.system(size: 18, weight: .semibold, design: .monospaced))
                                        .tracking(2)
                                        .foregroundStyle(VanePalette.fg)
                                        .textSelection(.enabled)
                                    Spacer()
                                    Button("Cancel") {
                                        account.cancelAuth()
                                    }
                                    .font(.system(size: 12))
                                    .foregroundStyle(VanePalette.fg2)
                                }
                            }
                            .padding(10)
                            .background(VanePalette.bgCanvas, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                            .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).stroke(VanePalette.line, lineWidth: 1))
                        } else {
                            Button {
                                Task {
                                    isBusy = true
                                    await account.startDeviceFlow()
                                    isBusy = false
                                }
                            } label: {
                                Text(isBusy ? "Starting…" : "Get Device Code")
                                    .font(.system(size: 13, weight: .semibold))
                                    .foregroundStyle(VanePalette.bgCanvas)
                                    .frame(maxWidth: .infinity)
                                    .padding(.vertical, 9)
                                    .background(VanePalette.fg, in: RoundedRectangle(cornerRadius: 9, style: .continuous))
                            }
                            .buttonStyle(.plain)
                            .disabled(isBusy)
                        }

                    case .recovery:
                        TextField("Email address", text: $email)
                            .font(.system(size: 13))
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .keyboardType(.emailAddress)
                            .padding(10)
                            .background(VanePalette.bgCanvas, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                            .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).stroke(VanePalette.line, lineWidth: 1))

                        SecureField("SJ-XXXX-XXXX-…", text: $recoveryKey)
                            .font(.system(size: 13, design: .monospaced))
                            .textInputAutocapitalization(.characters)
                            .autocorrectionDisabled()
                            .padding(10)
                            .background(VanePalette.bgCanvas, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                            .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).stroke(VanePalette.line, lineWidth: 1))

                        Button {
                            let em = email
                            let rk = recoveryKey
                            Task {
                                isBusy = true
                                await account.signInWithRecoveryKey(email: em, recoveryKey: rk)
                                if account.signedIn { recoveryKey = "" }
                                isBusy = false
                            }
                        } label: {
                            Text(isBusy ? "Signing in…" : "Sign in with Recovery Key")
                                .font(.system(size: 13, weight: .semibold))
                                .foregroundStyle(VanePalette.bgCanvas)
                                .frame(maxWidth: .infinity)
                                .padding(.vertical, 9)
                                .background(VanePalette.fg, in: RoundedRectangle(cornerRadius: 9, style: .continuous))
                        }
                        .buttonStyle(.plain)
                        .disabled(isBusy || email.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || recoveryKey.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    }
                } else if !account.vaultUnlocked {
                    HStack {
                        Text(account.user?.email ?? "Signed in")
                            .font(.system(size: 13, weight: .medium))
                            .foregroundStyle(VanePalette.fg)
                        Spacer()
                        Button("Sign Out") {
                            Task { await account.signOut() }
                        }
                        .font(.system(size: 12))
                        .foregroundStyle(VanePalette.fg3)
                    }

                    Text("Vault locked · enter recovery key to decrypt sync")
                        .font(.system(size: 11))
                        .foregroundStyle(VanePalette.fg3)

                    HStack(spacing: 8) {
                        SecureField("SJ-XXXX-XXXX-…", text: $unlockKey)
                            .font(.system(size: 13, design: .monospaced))
                            .textInputAutocapitalization(.characters)
                            .autocorrectionDisabled()
                            .padding(10)
                            .background(VanePalette.bgCanvas, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                            .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).stroke(VanePalette.line, lineWidth: 1))

                        Button {
                            let rk = unlockKey
                            Task {
                                isBusy = true
                                await account.unlockVault(recoveryKey: rk)
                                if account.vaultUnlocked { unlockKey = "" }
                                isBusy = false
                            }
                        } label: {
                            Text("Unlock")
                                .font(.system(size: 13, weight: .semibold))
                                .foregroundStyle(VanePalette.bgCanvas)
                                .padding(.horizontal, 14)
                                .padding(.vertical, 10)
                                .background(VanePalette.fg, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                        }
                        .buttonStyle(.plain)
                        .disabled(isBusy || unlockKey.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    }
                } else {
                    HStack(alignment: .top) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(account.user?.email ?? "Connected")
                                .font(.system(size: 14, weight: .medium))
                                .foregroundStyle(VanePalette.fg)
                            Text(syncSummaryText)
                                .font(.system(size: 11, design: .monospaced))
                                .foregroundStyle(VanePalette.fg3)
                        }
                        Spacer()
                        Button("Sign Out") {
                            Task { await account.signOut() }
                        }
                        .font(.system(size: 12))
                        .foregroundStyle(VanePalette.fg3)
                    }

                    HStack(spacing: 8) {
                        Button {
                            Task { await account.syncNow() }
                        } label: {
                            Text(account.syncing ? "Syncing…" : "Sync Now")
                                .font(.system(size: 12, weight: .semibold))
                                .foregroundStyle(VanePalette.bgCanvas)
                                .padding(.horizontal, 12)
                                .padding(.vertical, 7)
                                .background(VanePalette.fg, in: RoundedRectangle(cornerRadius: 7, style: .continuous))
                        }
                        .buttonStyle(.plain)
                        .disabled(account.syncing)

                        Button {
                            account.setSyncPaused(!account.syncPaused)
                        } label: {
                            Text(account.syncPaused ? "Resume Sync" : "Pause Sync")
                                .font(.system(size: 12, weight: .medium))
                                .foregroundStyle(VanePalette.fg2)
                                .padding(.horizontal, 12)
                                .padding(.vertical, 7)
                                .background(VanePalette.bgCanvas, in: RoundedRectangle(cornerRadius: 7, style: .continuous))
                                .overlay(RoundedRectangle(cornerRadius: 7, style: .continuous).stroke(VanePalette.line, lineWidth: 1))
                        }
                        .buttonStyle(.plain)

                        Spacer()
                    }

                    Divider().overlay(VanePalette.line)

                    Toggle(isOn: Binding(
                        get: { account.includeSecrets },
                        set: { account.setIncludeSecrets($0) }
                    )) {
                        Text("Sync Tailscale auth key")
                            .font(.system(size: 13))
                            .foregroundStyle(VanePalette.fg2)
                    }
                    .tint(VanePalette.fg)
                }

                if let err = account.authError ?? account.lastError {
                    Text(err)
                        .font(.system(size: 11, design: .monospaced))
                        .foregroundStyle(VanePalette.fg2)
                }
            }
            .padding(14)
            .background(VanePalette.bgCard, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: 14, style: .continuous)
                    .stroke(VanePalette.line, lineWidth: 1)
            )
        }
    }

    private var syncSummaryText: String {
        var parts: [String] = []
        if account.lastRevision > 0 {
            parts.append("rev \(account.lastRevision)")
        }
        if let syncedAt = account.lastSyncedAt {
            parts.append(syncedAt.formatted(date: .omitted, time: .shortened))
        } else {
            parts.append("not synced yet")
        }
        if account.syncPaused {
            parts.append("paused")
        }
        return parts.joined(separator: " · ")
    }
}

struct AccountConnectFooter: View {
    @Bindable var account: AccountSyncClient

    @State private var expanded: Bool = false
    @State private var serverInput: String = ""
    @State private var isBusy: Bool = false

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if !expanded {
                Button("Connect server…") {
                    account.authError = nil
                    expanded = true
                }
                .font(.system(size: 12))
                .foregroundStyle(VanePalette.fg3)
                .buttonStyle(.plain)
            } else {
                HStack(spacing: 8) {
                    TextField("https://id.example.com", text: $serverInput)
                        .font(.system(size: 12, design: .monospaced))
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .keyboardType(.URL)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 8)
                        .background(VanePalette.bgCard, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                        .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).stroke(VanePalette.line, lineWidth: 1))

                    Button {
                        let raw = serverInput
                        Task {
                            isBusy = true
                            await account.connect(serverURL: raw)
                            if account.configured {
                                serverInput = ""
                                expanded = false
                            }
                            isBusy = false
                        }
                    } label: {
                        Text(isBusy ? "…" : "Connect")
                            .font(.system(size: 12, weight: .semibold))
                            .foregroundStyle(VanePalette.bgCanvas)
                            .padding(.horizontal, 12)
                            .padding(.vertical, 8)
                            .background(VanePalette.fg, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
                    }
                    .buttonStyle(.plain)
                    .disabled(isBusy || serverInput.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)

                    Button("Cancel") {
                        expanded = false
                        account.authError = nil
                    }
                    .font(.system(size: 12))
                    .foregroundStyle(VanePalette.fg3)
                    .buttonStyle(.plain)
                }

                if let err = account.authError {
                    Text(err)
                        .font(.system(size: 11, design: .monospaced))
                        .foregroundStyle(VanePalette.fg2)
                }
            }
        }
        .padding(.top, 4)
    }
}
