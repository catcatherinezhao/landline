import SwiftUI
import AppIntents

/// A shortcut guide: at most 3 numbered steps and one button.
struct ShortcutGuideView: View {
    let kind: ShortcutKind
    var isReady = false
    var onDone: (() -> Void)? = nil

    @Environment(\.openURL) private var openURL
    @Environment(\.colorScheme) private var scheme
    @State private var tipVisible = true
    @State private var shareReady = UserDefaults.standard.bool(forKey: AppState.shareSetupDoneKey)

    private static let shareSetupURL = URL(string: "https://github.com/darkshadoww/landline")!

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                switch kind {
                case .shareSheet:
                    if isReady || shareReady {
                        HStack(spacing: 6) {
                            Image(systemName: "checkmark").font(.system(size: 12, weight: .bold))
                            Text("Pinned").llFont(.pill)
                        }
                        .foregroundStyle(LLColor.greenText)
                        .padding(.leading, 4)
                    }
                    steps(["Tap Open Share Sheet below.",
                           "Scroll the app row right, tap More, then tap Edit.",
                           "Tap + next to Landline and drag it to the top of Favorites.",
                           "Tap Done twice."])
                    ShareLink(item: Self.shareSetupURL, label: {
                        HStack(spacing: 8) {
                            Image(systemName: "square.and.arrow.up")
                                .font(.system(size: 16, weight: .bold))
                            Text("Open Share Sheet")
                                .llFont(.button)
                        }
                        .foregroundStyle(LLColor.onAmber)
                        .frame(maxWidth: .infinity)
                        .frame(height: 56)
                        .background(AmberSurface(shape: Capsule()))
                        .contentShape(Capsule())
                    })
                    .buttonStyle(PressScaleStyle(scale: 0.97))
                    ActionCapsule(onDone != nil ? "Done" : "Mark Done", style: .ink) {
                        UserDefaults.standard.set(true, forKey: AppState.shareSetupDoneKey)
                        shareReady = true
                        onDone?()
                    }
                case .actionButton:
                    steps(["Open Settings, then Action Button.",
                           "Swipe to Controls, then tap the control picker.",
                           "Select Quick Record to record while locked, or Listen to open the app."])
                    ActionCapsule("Open Settings", style: .ink) {
                        if let url = URL(string: UIApplication.openSettingsURLString) { openURL(url) }
                    }
                case .lockScreen:
                    if DeviceInfo.hasControls {
                        steps(["Touch and hold the Lock Screen, then tap Customize.",
                               "Replace a corner button with Quick Record to record while locked with no unlock.",
                               "Or add the round Quick Record widget below the clock."])
                    } else {
                        steps(["Touch and hold the Lock Screen, then tap Customize.",
                               "Tap the widget area.",
                               "Add the round Landline mic."])
                    }
                case .homeWidget:
                    steps(["Touch and hold an empty area of the Home Screen.",
                           "Tap Edit, then Add Widget.",
                           "Search for Landline, then add Quick Record, Listen, or Type."])
                    widgetPreview
                case .controlCenter:
                    if isReady {
                        HStack(spacing: 6) {
                            Image(systemName: "checkmark").font(.system(size: 12, weight: .bold))
                            Text("Ready").llFont(.pill)
                        }
                        .foregroundStyle(LLColor.greenText)
                        .padding(.leading, 4)
                    }
                    steps(["Open Control Center, then touch and hold an empty area.",
                           "Tap Add a Control.",
                           "Search for Landline, then tap Listen, Type, or Quick Record."])
                case .backTap:
                    steps([DeviceInfo.hasControls
                               ? "Open Shortcuts and add a shortcut with the Landline action Quick Record or Listen."
                               : "Open Shortcuts and add a shortcut with the Landline action Listen.",
                           "Open Settings, then Accessibility, Touch, Back Tap.",
                           "Tap Double Tap or Triple Tap, then select that shortcut."])
                    ShortcutsLink()
                        .shortcutsLinkStyle(scheme == .dark ? .dark : .light)
                        .frame(maxWidth: .infinity)
                case .siri:
                    SiriTipView(intent: ListenIntent(), isVisible: $tipVisible)
                        .siriTipViewStyle(scheme == .dark ? .dark : .light)
                    phrases
                    handsFree
                    ShortcutsLink()
                        .shortcutsLinkStyle(scheme == .dark ? .dark : .light)
                        .frame(maxWidth: .infinity)
                case .appIcon:
                    steps(["Touch and hold the Landline icon on the Home Screen.", "Tap Listen or Type."])
                    quickActionPreview
                }
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
        }
        .llScreen(kind.title)
    }

    private func steps(_ lines: [String]) -> some View {
        VStack(spacing: 0) {
            ForEach(Array(lines.enumerated()), id: \.offset) { index, line in
                if index > 0 { DashedDivider() }
                HStack(alignment: .firstTextBaseline, spacing: 12) {
                    Text("\(index + 1)")
                        .llFont(.ruleIntended)
                        .foregroundStyle(LLColor.brass)
                        .frame(width: 14, alignment: .leading)
                    Text(line)
                        .llFont(.row)
                        .foregroundStyle(LLColor.ink)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 12)
                .accessibilityElement(children: .combine)
            }
        }
        .llGroup()
    }

    /// The three phrases that Siri knows.
    private var phrases: some View {
        VStack(spacing: 0) {
            ForEach(Array(LandlineShortcuts.phrases.enumerated()), id: \.offset) { index, phrase in
                if index > 0 { DashedDivider() }
                HStack(spacing: 10) {
                    Image(systemName: "waveform")
                        .font(.system(size: 13, weight: .medium))
                        .foregroundStyle(LLColor.brass)
                        .accessibilityHidden(true)
                    Text(phrase)
                        .llFont(.row)
                        .foregroundStyle(LLColor.ink)
                    Spacer(minLength: 0)
                }
                .padding(.horizontal, 14)
                .frame(minHeight: 44)
            }
        }
        .llGroup()
    }

    /// Siri needs no hands: the phrases work with "Hey Siri" and with AirPods.
    private var handsFree: some View {
        HStack(spacing: 10) {
            Image(systemName: "airpods")
                .font(.system(size: 13, weight: .medium))
                .foregroundStyle(LLColor.brass)
                .accessibilityHidden(true)
            Text("Hands-free with Hey Siri and AirPods")
                .llFont(.row)
                .foregroundStyle(LLColor.ink)
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 14)
        .frame(minHeight: 44)
        .llGroup()
    }

    /// A picture of the small Home Screen widget.
    private var widgetPreview: some View {
        VStack(spacing: 8) {
            Image(systemName: "mic.fill")
                .font(.system(size: 22, weight: .semibold))
                .foregroundStyle(LLColor.onAmber)
                .frame(width: 52, height: 52)
                .background(Circle().fill(LLColor.amber))
            Text("\(Text("Land").italic())\(Text("line").foregroundStyle(LLColor.amberText))")
                .font(.system(size: 14, weight: .semibold, design: .serif))
                .foregroundStyle(LLColor.ink)
        }
        .frame(width: 120, height: 120)
        .background(RoundedRectangle(cornerRadius: 26, style: .continuous).fill(LLColor.paper))
        .overlay(RoundedRectangle(cornerRadius: 26, style: .continuous).strokeBorder(LLColor.rule2, lineWidth: 1))
        .padding(.leading, 4)
        .accessibilityHidden(true)
    }

    /// A picture of the Home Screen long press menu.
    private var quickActionPreview: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text("Listen")
                    .llFont(.row)
                    .foregroundStyle(LLColor.ink)
                Spacer()
                Image(systemName: "mic.fill")
                    .font(.system(size: 15))
                    .foregroundStyle(LLColor.ink)
            }
            .padding(.horizontal, 14)
            .frame(width: 220, height: 44)
            .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(LLColor.panel))
            .overlay(RoundedRectangle(cornerRadius: 12, style: .continuous).strokeBorder(LLColor.rule, lineWidth: 1))

            Image(systemName: "mic.fill")
                .font(.system(size: 22))
                .foregroundStyle(LLColor.onAmber)
                .frame(width: 34, height: 34)
                .background(Circle().fill(LLColor.amber))
                .frame(width: 60, height: 60)
                .background(RoundedRectangle(cornerRadius: 14, style: .continuous).fill(LLColor.panel))
                .overlay(RoundedRectangle(cornerRadius: 14, style: .continuous).strokeBorder(LLColor.rule2, lineWidth: 1))
        }
        .padding(.leading, 4)
        .accessibilityHidden(true)
    }
}
