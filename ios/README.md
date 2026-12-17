# Landline Voice (iOS)

Native SwiftUI companion app for Landline. Design source: `work/ios-voice-inbox/UI_DESIGN_SPEC.md`.

## Build for the Simulator

```sh
cd ios
xcodegen generate
xcodebuild -project LandlineVoice.xcodeproj -scheme LandlineVoice \
  -destination 'platform=iOS Simulator,name=iPhone 17 Pro,OS=26.5' \
  CODE_SIGNING_ALLOWED=NO build
```

## Install on a device

1. Copy `Config/Local.xcconfig.example` to `Config/Local.xcconfig`.
2. Set `DEVELOPMENT_TEAM` to your Apple Developer team ID. Set `LL_BUNDLE_ID` if the default bundle ID is not available to your team.
3. Run `xcodegen generate`, open `LandlineVoice.xcodeproj`, select your device and run.

## Pair

Open Landline on your Mac, make a pairing code, then scan the QR code or enter the server address and the 6 digits.
The app accepts `https://` addresses. `http://127.0.0.1` and `http://localhost` are accepted for Simulator tests.

## Entry points

- `landline://listen` opens the app with the microphone on.
- `landline://pair?url=<url>&code=<6 digits>` pairs the app.
- Home Screen long press, Siri, the Action Button, the Control Center control and the Lock Screen widget all start `listen`.
