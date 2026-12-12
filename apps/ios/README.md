# Vane for iOS

Native SwiftUI + `NEPacketTunnelProvider` client sharing Vane's monochrome Swiss-editorial design language and declarative config invariants.

## Generate & Build

```bash
cd apps/ios
xcodegen generate
xcodebuild test \
  -project Vane.xcodeproj \
  -scheme Vane \
  -destination 'platform=iOS Simulator,name=SumiSim' \
  -derivedDataPath build/verify \
  CODE_SIGNING_ALLOWED=NO
```

## Linking `Libbox.xcframework` (Device PacketTunnel)

1. Build or download `Libbox.xcframework` from `sing-box` (`make lib_ios`).
2. Place it at `apps/ios/Frameworks/Libbox.xcframework` and add it as a framework dependency on `VaneTunnel` in `project.yml`.
3. Re-run `xcodegen generate` and sign both `com.abcdlsj.vane` and `com.abcdlsj.vane.tunnel` with your Apple Developer Team (NetworkExtension + App Group `group.com.abcdlsj.vane` enabled).
