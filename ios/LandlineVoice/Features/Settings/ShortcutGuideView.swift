import SwiftUI
import AppIntents

/// A shortcut guide: at most 3 numbered steps and one button.
struct ShortcutGuideView: View {
    let kind: ShortcutKind
    var isReady = false

    @Environment(\.openURL) private var openURL
    @Environment(\.colorScheme) private var scheme
    @State private var tipVisible = true

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                switch kind {
                case .siri:
                    SiriTipView(intent: ListenIntent(), isVisible: $tipVisible)
                        .siriTipViewStyle(scheme == .dark ? .dark : .light)
                    phrases
                    ShortcutsLink()
                        .shortcutsLinkStyle(scheme == .dark ? .dark : .light)
                        .frame(maxWidth: .infinity)
                case .homeScreen:
                    steps(["Touch and hold the Landline icon on the Home Screen.", "Tap Listen."])
                    quickActionPreview
                case .actionButton:
                    steps(["Open Settings, then Action Button.", "Swipe to Controls, then tap the control picker.", "Select Listen from Landline."])
                    ActionCapsule("Open Settings", style: .ink) {
                        if let url = URL(string: UIApplication.openSettingsURLString) { openURL(url) }
                    }
                case .controlCenter:
                    if isReady {
                        HStack(spacing: 6) {
                            Image(systemName: "checkmark").font(.system(size: 12, weight: .bold))
                            Text("Ready").llFont(.pill)
                        }
                        .foregroundStyle(LLColor.greenText)
                        .padding(.leading, 4)
                    }
                    steps(["Open Control Center, then touch and hold an empty area.", "Tap Add a Control.", "Search for Landline, then tap Listen."])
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
