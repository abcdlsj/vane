import SwiftUI
import UIKit

/// Swiss-editorial monochrome palette with 100% parity to Vane Desktop (`frontend/src/styles/app.css`).
enum VanePalette {
    static func adaptive(light: UInt32, dark: UInt32, lightAlpha: CGFloat = 1, darkAlpha: CGFloat = 1) -> Color {
        Color(UIColor { traits in
            let hex = traits.userInterfaceStyle == .dark ? dark : light
            let alpha = traits.userInterfaceStyle == .dark ? darkAlpha : lightAlpha
            let r = CGFloat((hex >> 16) & 0xFF) / 255.0
            let g = CGFloat((hex >> 8) & 0xFF) / 255.0
            let b = CGFloat(hex & 0xFF) / 255.0
            return UIColor(red: r, green: g, blue: b, alpha: alpha)
        })
    }

    static let bgCanvas   = adaptive(light: 0xFFFFFF, dark: 0x141416)
    static let bgSidebar  = adaptive(light: 0xF6F6F4, dark: 0x0F0F11)
    static let bgSubtle   = adaptive(light: 0xF2F2EF, dark: 0x1C1C20)
    static let bgCard     = adaptive(light: 0xFFFFFF, dark: 0x1A1A1E)

    static let line       = adaptive(light: 0x141416, dark: 0xFFFFFF, lightAlpha: 0.085, darkAlpha: 0.085)
    static let lineStrong = adaptive(light: 0x141416, dark: 0xFFFFFF, lightAlpha: 0.16,  darkAlpha: 0.16)

    static let fg         = adaptive(light: 0x141416, dark: 0xEFEFF2)
    static let fg2        = adaptive(light: 0x5F5F66, dark: 0x9B9BA4)
    static let fg3        = adaptive(light: 0x95959D, dark: 0x63636C)

    static let ok         = adaptive(light: 0x15803D, dark: 0x34D399)
    static let okSoft     = adaptive(light: 0x15803D, dark: 0x34D399, lightAlpha: 0.10, darkAlpha: 0.13)

    static let ai         = adaptive(light: 0x2563EB, dark: 0x60A5FA)
    static let aiSoft     = adaptive(light: 0x2563EB, dark: 0x60A5FA, lightAlpha: 0.10, darkAlpha: 0.14)

    static let warn       = adaptive(light: 0xB45309, dark: 0xFBBF24)
    static let warnSoft   = adaptive(light: 0xB45309, dark: 0xFBBF24, lightAlpha: 0.10, darkAlpha: 0.13)

    static let err        = adaptive(light: 0xB91C1C, dark: 0xF87171)
    static let errSoft    = adaptive(light: 0xB91C1C, dark: 0xF87171, lightAlpha: 0.10, darkAlpha: 0.14)

    static let ts         = adaptive(light: 0x4F46E5, dark: 0x818CF8)
    static let tsSoft     = adaptive(light: 0x4F46E5, dark: 0x818CF8, lightAlpha: 0.09, darkAlpha: 0.15)
    static let tsBorder   = adaptive(light: 0x4F46E5, dark: 0x818CF8, lightAlpha: 0.28, darkAlpha: 0.34)

    static func rttColor(_ rttMs: Int?, health: NodeHealth = .unknown) -> Color {
        if health == .error { return err }
        guard let rttMs, rttMs > 0 else { return fg3 }
        if rttMs <= 120 { return ok }
        if rttMs <= 260 { return warn }
        return err
    }

    static func ruleBadgeColor(_ badge: String) -> (fg: Color, bg: Color) {
        switch badge.uppercased() {
        case "AI": return (ai, aiSoft)
        case "TAILSCALE": return (ts, tsSoft)
        case "DIRECT": return (ok, okSoft)
        case "REJECT": return (err, errSoft)
        default: return (fg, bgSubtle)
        }
    }
}

enum VaneFormat {
    static func speed(_ bytesPerSec: Double) -> String {
        if bytesPerSec < 1024 { return String(format: "%.0f B/s", bytesPerSec) }
        let kb = bytesPerSec / 1024
        if kb < 1024 { return String(format: "%.0f KB/s", kb) }
        return String(format: "%.1f MB/s", kb / 1024)
    }

    static func bytes(_ total: Int64) -> String {
        let d = Double(max(0, total))
        if d < 1024 { return "\(total) B" }
        let kb = d / 1024
        if kb < 1024 { return String(format: "%.1f KB", kb) }
        let mb = kb / 1024
        if mb < 1024 { return String(format: "%.1f MB", mb) }
        return String(format: "%.2f GB", mb / 1024)
    }

    static func uptime(_ seconds: Int) -> String {
        let h = seconds / 3600
        let m = (seconds % 3600) / 60
        let s = seconds % 60
        if h > 0 {
            return String(format: "%dh %02dm", h, m)
        }
        return String(format: "%02d:%02d", m, s)
    }
}

/// Signature 3x3 dot-matrix Tailscale mesh glyph.
struct TailscaleDotsGlyph: View {
    var size: CGFloat = 14

    var body: some View {
        let dot = size * 0.22
        let gap = (size - dot * 3) / 2
        VStack(spacing: gap) {
            HStack(spacing: gap) {
                Circle().frame(width: dot, height: dot).opacity(0.32)
                Circle().frame(width: dot, height: dot).opacity(0.32)
                Circle().frame(width: dot, height: dot).opacity(0.32)
            }
            HStack(spacing: gap) {
                Circle().frame(width: dot, height: dot)
                Circle().frame(width: dot, height: dot)
                Circle().frame(width: dot, height: dot)
            }
            HStack(spacing: gap) {
                Circle().frame(width: dot, height: dot).opacity(0.32)
                Circle().frame(width: dot, height: dot)
                Circle().frame(width: dot, height: dot).opacity(0.32)
            }
        }
        .frame(width: size, height: size)
    }
}
